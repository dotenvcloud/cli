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

type pullOptions struct {
	output    string
	resolve   bool
	format    string
	clientKey string
	decrypt   bool
	quiet     bool
	merge     bool
	levelOnly bool
}

func newPullOptions() *pullOptions {
	return &pullOptions{format: formatENV, decrypt: true, merge: true}
}

func newPullCmd() *cobra.Command {
	opts := newPullOptions()
	c := &cobra.Command{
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
		RunE: func(cmd *cobra.Command, args []string) error {
			return runPull(cmd, opts, args)
		},
		ValidArgsFunction: resourcePathCompletion,
	}

	c.Flags().StringVarP(&opts.output, "output", "o", opts.output,
		"output to file instead of stdout")
	c.Flags().BoolVarP(&opts.resolve, "resolve", "r", opts.resolve,
		"resolve variable interpolation")
	c.Flags().StringVarP(&opts.format, "format", "f", opts.format,
		"output format (env, json, yaml, shell, dockerfile)")
	c.Flags().StringVar(&opts.clientKey, "client-key", opts.clientKey,
		"path to a client encryption key file")
	c.Flags().BoolVar(&opts.decrypt, "decrypt", opts.decrypt,
		"decrypt secrets (disable for raw encrypted values)")
	c.Flags().BoolVarP(&opts.quiet, "quiet", "q", opts.quiet,
		"suppress output (exit code only)")
	c.Flags().BoolVarP(&opts.merge, "merge", "m", opts.merge,
		"merge secrets from all hierarchy levels (default: true)")
	c.Flags().BoolVar(&opts.levelOnly, "level-only", opts.levelOnly,
		"only show secrets from the specified level, not merged with parent levels")
	return c
}

func runPull(cmd *cobra.Command, opts *pullOptions, args []string) error {
	if opts.levelOnly {
		opts.merge = false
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

	if !opts.quiet {
		ui.PrintInfof("Pulling secrets from %s...", args[0])
	}

	values, err := fetchAndProcessSecrets(cmd.Context(), client, opts, projectSlug, targetSlug, environmentSlug)
	if err != nil {
		return err
	}
	if len(values) == 0 {
		if !opts.quiet {
			ui.PrintWarningf("No secrets found")
		}
		return nil
	}

	if opts.resolve {
		values = resolveInterpolation(values, opts.quiet)
	}

	output, err := formatSecrets(values, opts.format)
	if err != nil {
		return fmt.Errorf("failed to format secrets as %s: %w", opts.format, err)
	}

	return writePullOutput(cmd, opts, output)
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
	ctx context.Context, client *dotenv.Client, opts *pullOptions,
	projectSlug, targetSlug, environmentSlug string,
) (map[string]string, error) {
	path := secrets.Path{Project: projectSlug, Target: targetSlug, Environment: environmentSlug}
	values, err := secrets.Pull(ctx, client, path, secrets.PullOptions{
		Merge:   opts.merge,
		Decrypt: opts.decrypt,
		Key: func() (secrets.Decrypter, error) {
			rk, err := resolveEncryptionKey(ctx, client, projectSlug, opts.clientKey, promptForClientKey)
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

func resolveInterpolation(values map[string]string, quiet bool) map[string]string {
	interpolator := interpolation.NewInterpolator(values, nil)
	resolved, interpErr := interpolator.InterpolateMap(values)
	if interpErr != nil {
		if !quiet {
			ui.PrintWarningf("Failed to resolve some variables: %v", interpErr)
		}
		return values
	}
	return resolved
}

func writePullOutput(cmd *cobra.Command, opts *pullOptions, output string) error {
	if opts.output == "" {
		if !opts.quiet {
			fmt.Fprintln(cmd.ErrOrStderr())
			fmt.Fprint(cmd.OutOrStdout(), output)
		}
		return nil
	}

	path := filepath.Clean(opts.output)
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return fmt.Errorf("failed to create directory '%s': %w", dir, err)
	}

	if err := backupExistingFile(path, opts.quiet); err != nil {
		return err
	}

	if err := os.Chmod(path, 0o600); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("failed to restrict permissions on '%s': %w", path, err)
	}
	if err := os.WriteFile(path, []byte(output), 0o600); err != nil {
		return fmt.Errorf("failed to write secrets to file '%s': %w", path, err)
	}
	if !opts.quiet {
		ui.PrintSuccessf("Secrets written to %s", path)
	}
	return nil
}

func backupExistingFile(path string, quiet bool) error {
	if _, err := os.Stat(path); err != nil {
		return nil
	}
	if !quiet {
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
	if !quiet {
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
