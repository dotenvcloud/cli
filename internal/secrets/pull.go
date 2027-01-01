// Package secrets reads and writes the secret blob stored at each level of a
// project's hierarchy.
package secrets

import (
	"context"
	"fmt"
	"maps"

	dotenv "github.com/dotenvcloud/sdk-go"

	"github.com/dotenvcloud/cli/internal/formats"
	_ "github.com/dotenvcloud/cli/internal/formats/env"  // registers the env handler
	_ "github.com/dotenvcloud/cli/internal/formats/json" // registers the json handler
	"github.com/dotenvcloud/cli/internal/ui"
)

// Level names, in merge order.
const (
	LevelProject     = "project"
	LevelTarget      = "target"
	LevelEnvironment = "environment"
)

// Path names a level: the deepest non-empty slug.
type Path struct {
	Project, Target, Environment string
}

// Level returns the name of the level the path points at.
func (p Path) Level() string {
	if p.Environment != "" {
		return LevelEnvironment
	}
	if p.Target != "" {
		return LevelTarget
	}
	return LevelProject
}

// Decrypter decrypts a level blob.
type Decrypter interface {
	Decrypt(ciphertext string) (string, error)
}

// PullOptions controls Pull. Key is called only when decryption is on and a
// level is encrypted.
type PullOptions struct {
	Merge   bool
	Decrypt bool
	Key     func() (Decrypter, error)
}

// Pull fetches the path's levels, decrypts and parses each, and merges them
// project, then target, then environment. Without Merge only the deepest
// level is returned. A level that cannot be read is skipped with a warning.
func Pull(ctx context.Context, client *dotenv.Client, path Path, opts PullOptions) (map[string]string, error) {
	resp, hResp, err := client.Secrets.GetProjectSecrets(ctx, path.Project, path.Target, path.Environment)
	if hResp != nil {
		defer hResp.Body.Close()
	}
	if err != nil {
		return nil, err
	}
	if resp == nil || len(resp.Data.Attributes.Levels) == 0 {
		return nil, nil
	}
	levels := resp.Data.Attributes.Levels

	var dec Decrypter
	if opts.Decrypt && anyEncrypted(levels) {
		if dec, err = opts.Key(); err != nil {
			return nil, err
		}
	}

	only := ""
	if !opts.Merge {
		h := resp.Meta.Hierarchy
		only = Path{Target: deref(h.Target), Environment: deref(h.Environment)}.Level()
	}
	return mergeLevels(levels, only, dec, resp.Data.Attributes.Format), nil
}

// mergeLevels merges the readable levels in order, or returns only the named
// level when only is set.
func mergeLevels(levels map[string]dotenv.SecretLevel, only string, dec Decrypter, format string) map[string]string {
	merged := make(map[string]string)
	for _, name := range []string{LevelProject, LevelTarget, LevelEnvironment} {
		level, ok := levels[name]
		if !ok || level.Content == "" || (only != "" && name != only) {
			continue
		}
		values, err := readLevel(name, level, dec, format)
		if err != nil {
			ui.PrintWarningf("Failed to process %s level: %v", name, err)
			continue
		}
		if only == "" {
			maps.Copy(merged, values)
		} else {
			merged = values
		}
	}
	return merged
}

func anyEncrypted(levels map[string]dotenv.SecretLevel) bool {
	for _, level := range levels {
		if level.Encrypted {
			return true
		}
	}
	return false
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func readLevel(name string, level dotenv.SecretLevel, dec Decrypter, format string) (map[string]string, error) {
	content := level.Content
	if dec != nil && level.Encrypted {
		plaintext, err := dec.Decrypt(content)
		if err != nil {
			return nil, fmt.Errorf("failed to decrypt %s level secrets: %w", name, err)
		}
		content = plaintext
	}
	return Parse(content, format)
}

// Parse parses a level's plaintext in its stored format: env (the default) or
// json.
func Parse(content, format string) (map[string]string, error) {
	switch format {
	case string(formats.FormatENV), "":
		return formats.DefaultRegistry.Parse(formats.FormatENV, content)
	case string(formats.FormatJSON):
		values, err := formats.DefaultRegistry.Parse(formats.FormatJSON, content)
		if err != nil {
			return nil, fmt.Errorf("invalid JSON format in secrets: %w", err)
		}
		return values, nil
	default:
		return nil, fmt.Errorf("unsupported secret format '%s': expected 'env' or 'json'", format)
	}
}
