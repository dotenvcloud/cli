package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	dotenv "github.com/dotenvcloud/sdk-go"

	"github.com/dotenvcloud/cli/internal/formats"
	_ "github.com/dotenvcloud/cli/internal/formats/env" // registers the env handler
	"github.com/dotenvcloud/cli/internal/formats/interpolation"
	_ "github.com/dotenvcloud/cli/internal/formats/json" // registers the json handler
	_ "github.com/dotenvcloud/cli/internal/formats/yaml" // registers the yaml handler
	"github.com/dotenvcloud/cli/internal/secrets"
	"github.com/dotenvcloud/cli/internal/ui"
)

var (
	pullOutput    string
	pullResolve   bool
	pullFormat    string
	pullClientKey string
	pullDecrypt   bool
	pullQuiet     bool
	pullMerge     bool
	pullLevelOnly bool
)

var pullCmd = &cobra.Command{
	Use:   "pull [project]/[target]/[environment]",
	Short: "Pull secrets from DotEnv",
	Long: `Pull secrets from DotEnv with support for hierarchical inheritance
and client-side encryption.

The hierarchy follows the pattern:
  project -> target -> environment

Variables are inherited from parent levels and can be overridden
at more specific levels.`,

	Example: `  # Pull all secrets for a project
  dotenv pull myproject

  # Pull secrets for specific environment
  dotenv pull myproject/production/api

  # Output to file
  dotenv pull myproject/staging --output=.env

  # Pull with client-side decryption
  dotenv pull myproject --client-key=./encryption.key

  # Resolve variable interpolation
  dotenv pull myproject --resolve

  # Export as JSON
  dotenv pull myproject --format=json`,

	Args: cobra.ExactArgs(1),
	PreRunE: func(cmd *cobra.Command, _ []string) error {
		// Try to refresh organizations if needed
		if err := RefreshOrganizationsIfNeeded(cmd.Context()); err != nil {
			// Don't fail the command, just warn
			ui.PrintWarningf("Could not refresh organizations: %v", err)
		}
		return nil
	},
	RunE: runPull,
}

//nolint:gochecknoinits // cobra subcommand flag registration is idiomatic in init
func init() {
	pullCmd.Flags().StringVarP(&pullOutput, "output", "o", "",
		"output to file instead of stdout")
	pullCmd.Flags().BoolVarP(&pullResolve, "resolve", "r", false,
		"resolve variable interpolation")
	pullCmd.Flags().StringVarP(&pullFormat, "format", "f", "env",
		"output format (env, json, yaml, shell, dockerfile)")
	pullCmd.Flags().StringVar(&pullClientKey, "client-key", "",
		"path to a client encryption key file")
	pullCmd.Flags().BoolVar(&pullDecrypt, "decrypt", true,
		"decrypt secrets (disable for raw encrypted values)")
	pullCmd.Flags().BoolVarP(&pullQuiet, "quiet", "q", false,
		"suppress output (exit code only)")
	pullCmd.Flags().BoolVarP(&pullMerge, "merge", "m", true,
		"merge secrets from all hierarchy levels (default: true)")
	pullCmd.Flags().BoolVar(&pullLevelOnly, "level-only", false,
		"only show secrets from the specified level, not merged with parent levels")
}

func runPull(cmd *cobra.Command, args []string) error {
	if pullLevelOnly {
		pullMerge = false
	}

	printActiveIdentity()

	projectSlug, targetSlug, environmentSlug, err := parsePullPath(args[0])
	if err != nil {
		return err
	}

	client, err := getAPIClient()
	if err != nil {
		return err
	}

	if !pullQuiet {
		ui.PrintInfof("Pulling secrets from %s...", args[0])
	}

	values, err := fetchAndProcessSecrets(cmd.Context(), client, projectSlug, targetSlug, environmentSlug)
	if err != nil {
		return err
	}
	if len(values) == 0 {
		if !pullQuiet {
			ui.PrintWarningf("No secrets found")
		}
		return nil
	}

	if pullResolve {
		values = resolveInterpolation(values)
	}

	output, err := formatSecrets(values, pullFormat)
	if err != nil {
		return fmt.Errorf("failed to format secrets as %s: %w", pullFormat, err)
	}

	return writePullOutput(cmd, output)
}

func parsePullPath(path string) (projectSlug, targetSlug, environmentSlug string, err error) {
	parts := strings.Split(path, "/")
	switch len(parts) {
	case 1:
		projectSlug = parts[0]
	case 2:
		projectSlug, targetSlug = parts[0], parts[1]
	case 3:
		projectSlug, targetSlug, environmentSlug = parts[0], parts[1], parts[2]
	default:
		err = fmt.Errorf("invalid path format: use project[/target[/environment]]")
	}
	return
}

func fetchAndProcessSecrets(
	ctx context.Context, client *dotenv.Client,
	projectSlug, targetSlug, environmentSlug string,
) (map[string]string, error) {
	path := secrets.Path{Project: projectSlug, Target: targetSlug, Environment: environmentSlug}
	values, err := secrets.Pull(ctx, client, path, secrets.PullOptions{
		Merge:   pullMerge,
		Decrypt: pullDecrypt,
		Key: func() (secrets.Decrypter, error) {
			rk, err := resolveEncryptionKey(ctx, client, projectSlug, pullClientKey, promptForClientKey)
			if err != nil {
				return nil, err
			}
			return rk.cipher()
		},
	})
	if err != nil {
		return nil, HandleAPIError(err)
	}
	return values, nil
}

func resolveInterpolation(values map[string]string) map[string]string {
	interpolator := interpolation.NewInterpolator(values, nil)
	resolved, interpErr := interpolator.InterpolateMap(values)
	if interpErr != nil {
		if !pullQuiet {
			ui.PrintWarningf("Failed to resolve some variables: %v", interpErr)
		}
		return values
	}
	return resolved
}

func writePullOutput(cmd *cobra.Command, output string) error {
	if pullOutput == "" {
		if !pullQuiet {
			out := cmd.OutOrStdout()
			fmt.Fprintln(out)
			fmt.Fprint(out, output)
		}
		return nil
	}

	path := filepath.Clean(pullOutput)
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return fmt.Errorf("failed to create directory '%s': %w", dir, err)
	}

	if err := backupExistingFile(path); err != nil {
		return err
	}

	if err := os.Chmod(path, 0o600); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("failed to restrict permissions on '%s': %w", path, err)
	}
	if err := os.WriteFile(path, []byte(output), 0o600); err != nil {
		return fmt.Errorf("failed to write secrets to file '%s': %w", path, err)
	}
	if !pullQuiet {
		ui.PrintSuccessf("Secrets written to %s", path)
	}
	return nil
}

func backupExistingFile(path string) error {
	if _, err := os.Stat(path); err != nil {
		return nil
	}
	if !pullQuiet {
		confirm, err := ui.Confirm(fmt.Sprintf("File %s exists. Create a backup first?", path), true)
		if err != nil {
			return fmt.Errorf("failed to get user confirmation for backup: %w", err)
		}
		if !confirm {
			return fmt.Errorf("operation canceled by user")
		}
	}
	backupPath, err := writeNewBackup(path)
	if err != nil {
		return fmt.Errorf("failed to create backup of '%s': %w", path, err)
	}
	if !pullQuiet {
		ui.PrintInfof("Created backup at %s", backupPath)
	}
	return nil
}

// writeNewBackup copies path to the first free name of path.backup,
// path.backup.1, path.backup.2, ..., so an earlier backup is never replaced.
func writeNewBackup(path string) (string, error) {
	src, err := os.Open(path) // #nosec G304 -- the user's own --output file
	if err != nil {
		return "", err
	}
	defer src.Close()

	for i := 0; ; i++ {
		backupPath := path + ".backup"
		if i > 0 {
			backupPath += "." + strconv.Itoa(i)
		}
		dst, err := os.OpenFile(backupPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) // #nosec G304 -- derived from the user's own --output file
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		_, copyErr := io.Copy(dst, src)
		closeErr := dst.Close()
		return backupPath, errors.Join(copyErr, closeErr)
	}
}

func formatSecrets(values map[string]string, format string) (string, error) {
	switch strings.ToLower(format) {
	case formatENV:
		return formats.DefaultRegistry.Generate(formats.FormatENV, values)
	case formatJSON:
		return formats.DefaultRegistry.Generate(formats.FormatJSON, values)
	case formatYAML, "yml":
		return formats.DefaultRegistry.Generate(formats.FormatYAML, values)
	case string(formats.FormatShell):
		return formats.GenerateShell(values), nil
	case string(formats.FormatDocker):
		return formats.GenerateDockerfile(values)
	default:
		return "", fmt.Errorf("unsupported output format '%s': valid formats are env, json, yaml, shell, dockerfile", format)
	}
}
