package cmd

import (
	"context"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	dotenv "github.com/dotenvcloud/sdk-go"

	"github.com/dotenvcloud/cli/internal/secrets"
	"github.com/dotenvcloud/cli/internal/ui"
)

type pushOptions struct {
	project     string
	target      string
	environment string
	force       bool
	clientKey   string
	encrypt     bool
	noBackup    bool
}

func newPushOptions() *pushOptions {
	return &pushOptions{encrypt: true}
}

func newPushCmd() *cobra.Command {
	opts := newPushOptions()
	c := &cobra.Command{
		Use:   "push [project]/[target]/[environment] [file]",
		Short: "Push secrets to DotEnv",
		Long: `Push secrets to DotEnv from local files with support for
client-side encryption.

The hierarchy follows the pattern:
  project -> target -> environment

Secrets are stored as one encrypted .env blob per level (the inverse of pull).
You can push to any level of the hierarchy.`,

		Example: `  # Push .env file to specific environment
  dotenv push myproject/production/api .env

  # Push to project level (applies to all targets/environments)
  dotenv push myproject .env.defaults

  # Push multiple files with hierarchy
  dotenv push myproject --project=.env.project --target=.env.target --env=.env.env

  # Push with client-side encryption
  dotenv push myproject/staging .env --client-key=./encryption.key

  # Force overwrite existing secrets
  dotenv push myproject/staging .env --force`,

		Args: cobra.RangeArgs(1, 2),
		PreRunE: func(cmd *cobra.Command, _ []string) error {
			// Try to refresh organizations if needed
			if err := RefreshOrganizationsIfNeeded(cmd.Context()); err != nil {
				// Don't fail the command, just warn
				ui.PrintWarningf("Could not refresh organizations: %v", err)
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			return runPush(cmd, opts, args)
		},
		ValidArgsFunction: pushArgsCompletion,
	}

	c.Flags().StringVar(&opts.project, "project", opts.project,
		"file containing project-level secrets")
	c.Flags().StringVar(&opts.target, "target", opts.target,
		"file containing target-level secrets")
	c.Flags().StringVar(&opts.environment, "env", opts.environment,
		"file containing environment-level secrets")
	c.Flags().BoolVarP(&opts.force, "force", "f", opts.force,
		"overwrite existing secrets")
	c.Flags().StringVar(&opts.clientKey, "client-key", opts.clientKey,
		"path to a client encryption key file")
	c.Flags().BoolVar(&opts.encrypt, "encrypt", opts.encrypt,
		"encrypt secrets before pushing")
	c.Flags().BoolVar(&opts.noBackup, "no-backup", opts.noBackup,
		"do not record a backup version for this push")
	return c
}

func runPush(cmd *cobra.Command, opts *pushOptions, args []string) error {
	printActiveIdentity()

	projectSlug, targetSlug, environmentSlug, singleFile, err := parsePushArgs(opts, args)
	if err != nil {
		return err
	}

	client, err := getAPIClient()
	if err != nil {
		return err
	}

	project, resp, err := client.Projects.Get(cmd.Context(), projectSlug)
	if resp != nil {
		defer resp.Body.Close()
	}
	if err != nil {
		if resp != nil && resp.StatusCode == 404 {
			return fmt.Errorf("project '%s' not found in organization", projectSlug)
		}
		return fmt.Errorf("failed to verify project '%s' exists: %w", projectSlug, err)
	}

	c, keyProof, err := resolvePushEncryptionKey(cmd.Context(), client, opts, projectSlug)
	if err != nil {
		return err
	}
	store := secrets.StoreOptions{KeyProof: keyProof, Force: opts.force, NoBackup: opts.noBackup}
	if c != nil {
		store.Encrypter = c
	}

	if singleFile != "" {
		path := secrets.Path{Project: project.Slug, Target: targetSlug, Environment: environmentSlug}
		return secrets.StoreLevel(cmd.Context(), client, path, singleFile, store)
	}
	return pushMultipleFiles(cmd.Context(), client, project, opts.project, opts.target, opts.environment, store)
}

func parsePushArgs(opts *pushOptions, args []string) (projectSlug, targetSlug, environmentSlug, singleFile string, err error) {
	path := args[0]
	parts := strings.Split(path, "/")

	if len(args) == 2 {
		singleFile = args[1]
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

	if len(parts) != 1 {
		err = fmt.Errorf("in multi-file mode, specify only the project name (got: %s)", path)
		return
	}
	projectSlug = parts[0]
	if opts.project == "" && opts.target == "" && opts.environment == "" {
		err = fmt.Errorf("no files specified: use --project, --target, or --env flags to specify .env files")
	}
	return
}

// resolvePushEncryptionKey returns the project cipher and, for client-managed
// projects, the v2 key proof to send with the write. A nil cipher means "do not
// encrypt". Key resolution (file/value/env/prompt) is shared with pull via
// resolveEncryptionKey; this wrapper adds push's --encrypt=false handling, the
// proof derivation, and a guard against silently uploading plaintext to a
// client-managed project.
func resolvePushEncryptionKey(
	ctx context.Context, client *dotenv.Client, opts *pushOptions, projectSlug string,
) (c *projectCipher, keyProof string, err error) {
	if !opts.encrypt {
		clientManaged, cmErr := projectIsClientManaged(ctx, client, projectSlug)
		if cmErr != nil {
			return nil, "", cmErr
		}
		if clientManaged {
			ui.PrintWarningf("--encrypt=false on a client-managed project would upload PLAINTEXT secrets, defeating client-side encryption.")
			ok, confirmErr := ui.Confirm("Push plaintext anyway?", false)
			if confirmErr != nil {
				return nil, "", fmt.Errorf(
					"refusing to push plaintext to a client-managed project; " +
						"remove --encrypt=false (or run interactively to confirm)",
				)
			}
			if !ok {
				return nil, "", fmt.Errorf("push canceled")
			}
		}
		return nil, "", nil
	}

	rk, rerr := resolveEncryptionKey(ctx, client, projectSlug, opts.clientKey, promptForClientKey)
	if rerr != nil {
		return nil, "", rerr
	}

	keyProof, err = rk.writeProof()
	if err != nil {
		return nil, "", err
	}

	c, err = rk.cipher()
	if err != nil {
		return nil, "", err
	}

	return c, keyProof, nil
}

// slugForLabel looks up the slug for the label the user picked. Exact-match
// avoids the substring bug where one slug was a prefix of another.
func slugForLabel(selected string, labels []string, slugAt func(int) string) (string, error) {
	for i, label := range labels {
		if label == selected {
			return slugAt(i), nil
		}
	}
	return "", fmt.Errorf("internal: selected label %q not found in options", selected)
}

type secretSet struct {
	level  string
	file   string
	slug   string
	target string
	env    string
}

func pushMultipleFiles(ctx context.Context, client *dotenv.Client, project *dotenv.Project,
	projectFile, targetFile, envFile string, opts secrets.StoreOptions,
) error {
	sets, err := buildSecretSets(ctx, client, project, projectFile, targetFile, envFile)
	if err != nil {
		return err
	}

	for i := range sets {
		set := &sets[i]
		path := secrets.Path{Project: set.slug, Target: set.target, Environment: set.env}
		if err := secrets.StoreLevel(ctx, client, path, set.file, opts); err != nil {
			return err
		}
	}

	ui.PrintSuccessf("Successfully pushed %d level(s)", len(sets))
	return nil
}

func buildSecretSets(ctx context.Context, client *dotenv.Client, project *dotenv.Project,
	projectFile, targetFile, envFile string,
) ([]secretSet, error) {
	var sets []secretSet

	if projectFile != "" {
		sets = append(sets, secretSet{level: resourceProject, file: projectFile, slug: project.Slug})
	}

	if targetFile != "" {
		targetSlug, err := promptForTarget(ctx, client, project.Slug, "Select target for "+targetFile)
		if err != nil {
			return nil, err
		}
		sets = append(sets, secretSet{
			level: resourceTarget, file: targetFile, slug: project.Slug, target: targetSlug,
		})
	}

	if envFile != "" {
		targetSlug, err := promptForTarget(ctx, client, project.Slug, "Select target for "+envFile)
		if err != nil {
			return nil, err
		}
		envSlug, err := promptForEnvironment(ctx, client, project.Slug, targetSlug, "Select environment for "+envFile)
		if err != nil {
			return nil, err
		}
		sets = append(sets, secretSet{
			level: resourceEnvironment, file: envFile, slug: project.Slug,
			target: targetSlug, env: envSlug,
		})
	}

	return sets, nil
}

func promptForTarget(ctx context.Context, client *dotenv.Client, projectSlug, prompt string) (string, error) {
	targets, resp, err := client.Targets.List(ctx, projectSlug, nil)
	if resp != nil {
		defer resp.Body.Close()
	}
	if err != nil {
		return "", fmt.Errorf("failed to list targets: %w", err)
	}
	if len(targets) == 0 {
		return "", fmt.Errorf("no targets found in project")
	}

	names := make([]string, len(targets))
	for i, t := range targets {
		names[i] = fmt.Sprintf("%s - %s", t.Name, t.Slug)
	}
	selected, err := ui.Select(prompt, names)
	if err != nil {
		return "", err
	}
	return slugForLabel(selected, names, func(i int) string { return targets[i].Slug })
}

func promptForEnvironment(ctx context.Context, client *dotenv.Client, projectSlug, targetSlug, prompt string) (string, error) {
	envs, resp, err := client.Environments.List(ctx, projectSlug, targetSlug, nil)
	if resp != nil {
		defer resp.Body.Close()
	}
	if err != nil {
		return "", fmt.Errorf("failed to list environments: %w", err)
	}
	if len(envs) == 0 {
		return "", fmt.Errorf("no environments found in target")
	}

	names := make([]string, len(envs))
	for i, e := range envs {
		names[i] = fmt.Sprintf("%s - %s", e.Name, e.Slug)
	}
	selected, err := ui.Select(prompt, names)
	if err != nil {
		return "", err
	}
	return slugForLabel(selected, names, func(i int) string { return envs[i].Slug })
}
