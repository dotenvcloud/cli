package secrets

import (
	"context"
	"errors"
	"fmt"
	"os"

	dotenv "github.com/dotenvcloud/sdk-go"

	"github.com/dotenvcloud/cli/internal/formats"
	_ "github.com/dotenvcloud/cli/internal/formats/yaml" // registers the yaml handler
	"github.com/dotenvcloud/cli/internal/ui"
)

// Encrypter encrypts a level blob.
type Encrypter interface {
	Encrypt(plaintext string) (string, error)
}

// StoreOptions controls StoreLevel. A nil Encrypter stores the file as is;
// KeyProof is sent with writes to a client-managed project.
type StoreOptions struct {
	Encrypter Encrypter
	KeyProof  string
	Force     bool
	NoBackup  bool
}

// StoreLevel pushes one file as the blob for the path's level. The whole file
// content is encrypted as one blob, mirroring how the web stores secrets and
// how Pull reads them back. Without Force it asks before overwriting a level
// that already has content.
func StoreLevel(ctx context.Context, client *dotenv.Client, path Path, filename string, opts StoreOptions) error {
	level := path.Level()
	ui.PrintInfof("Reading %s-level secrets from %s...", level, filename)

	content, count, err := readFileBlob(filename)
	if err != nil {
		return err
	}
	ui.PrintInfof("Found %d secrets", count)

	if !opts.Force {
		exists, existErr := hasContent(ctx, client, path)
		if existErr == nil && exists {
			ui.PrintWarningf("%s level already has secrets", level)
			overwrite, confirmErr := ui.Confirm("Overwrite existing secrets?", false)
			if confirmErr != nil {
				return confirmErr
			}
			if !overwrite {
				ui.PrintInfof("Push canceled")
				return nil
			}
		}
	}

	blob := content
	if opts.Encrypter != nil {
		blob, err = opts.Encrypter.Encrypt(content)
		if err != nil {
			return fmt.Errorf("failed to encrypt secrets: %w", err)
		}
	}

	ui.PrintInfof("Pushing secrets...")
	resp, err := client.Secrets.StoreSecretsWithOptions(ctx, path.Project, path.Target, path.Environment, blob, opts.KeyProof, opts.NoBackup)
	if resp != nil {
		defer resp.Body.Close()
	}
	if err != nil {
		if errors.Is(err, dotenv.ErrKeyProofMismatch) {
			return fmt.Errorf(
				"the encryption key does not match project '%s' — refusing to push "+
					"secrets encrypted with a different key (a mistyped or wrong key "+
					"would orphan this level). Use the project's established key",
				path.Project,
			)
		}
		if errors.Is(err, dotenv.ErrKeyProofRequired) {
			return fmt.Errorf("project '%s' has no client-key verification configured; re-establish its encryption key before pushing", path.Project)
		}
		return fmt.Errorf("failed to push secrets: %w", err)
	}

	ui.PrintSuccessf("Successfully pushed %d secrets to %s level", count, level)
	return nil
}

func hasContent(ctx context.Context, client *dotenv.Client, path Path) (bool, error) {
	resp, hResp, err := client.Secrets.GetProjectSecrets(ctx, path.Project, path.Target, path.Environment)
	if hResp != nil {
		defer hResp.Body.Close()
	}
	if err != nil || resp == nil {
		return false, err
	}
	lvl, ok := resp.Data.Attributes.Levels[path.Level()]
	return ok && lvl.Content != "", nil
}

// readFileBlob reads the raw file content (the blob to store) and best-effort
// counts the keys for the progress message.
func readFileBlob(filename string) (content string, keyCount int, err error) {
	data, readErr := os.ReadFile(filename)
	if readErr != nil {
		return "", 0, fmt.Errorf("failed to read file %s: %w", filename, readErr)
	}
	if parsed, parseErr := ParseFile(filename); parseErr == nil {
		keyCount = len(parsed)
	}
	return string(data), keyCount, nil
}

// ParseFile parses a local secrets file, picking the format from its name,
// then its content, then env.
func ParseFile(filename string) (map[string]string, error) {
	if _, err := os.Stat(filename); err != nil {
		return nil, fmt.Errorf("file not found: %s", filename)
	}

	detector := formats.NewDetector()
	format, err := detector.DetectFormatFromFile(filename)
	if err != nil {
		content, readErr := os.ReadFile(filename)
		if readErr != nil {
			return nil, readErr
		}
		format, err = detector.DetectFormat(content)
		if err != nil {
			format = formats.FormatENV
		}
	}

	handler, err := formats.DefaultRegistry.Get(format)
	if err != nil {
		return nil, err
	}
	return handler.ParseFile(filename)
}
