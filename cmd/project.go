package cmd

import (
	"fmt"

	"github.com/spf13/cobra"

	dotenv "github.com/dotenvcloud/sdk-go"

	"github.com/dotenvcloud/cli/internal/ui"
)

type projectCreateOptions struct {
	description string
	format      string
	storage     string
	clientKey   string
}

type projectUpdateOptions struct {
	name        string
	description string
	slug        string
}

func newProjectCmd() *cobra.Command {
	c := &cobra.Command{
		Use:   resourceProject,
		Short: "Manage projects",
		Long:  `Create, update and delete projects. Use 'dotenv list projects' to view them.`,
		Example: `  dotenv project create my-app --description "Main application"
  dotenv project update my-app --name "My App"
  dotenv project delete my-app`,
	}

	create := &projectCreateOptions{}
	createCmd := &cobra.Command{
		Use:   subcommandCreate,
		Short: "Create a project",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runProjectCreate(cmd, create, args)
		},
	}
	createCmd.Flags().StringVar(&create.description, "description", create.description, "project description")
	createCmd.Flags().StringVar(&create.format, "format", create.format, "secret format (env, json, yaml, text)")
	createCmd.Flags().StringVar(&create.storage, "storage", create.storage, "encryption storage mode: client (default) or server")
	createCmd.Flags().StringVar(&create.clientKey, "client-key", create.clientKey,
		"client encryption key file (client-managed); prompted if omitted")

	update := &projectUpdateOptions{}
	updateCmd := &cobra.Command{
		Use:   "update [project]",
		Short: "Update a project",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runProjectUpdate(cmd, update, args)
		},
	}
	updateCmd.Flags().StringVar(&update.name, "name", update.name, "new project name")
	updateCmd.Flags().StringVar(&update.description, "description", update.description, "new description")
	updateCmd.Flags().StringVar(&update.slug, "slug", update.slug, "new slug")

	force := false
	deleteCmd := &cobra.Command{
		Use:   "delete [project]",
		Short: "Delete a project and all of its targets, environments and secrets",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runProjectDelete(cmd, force, args)
		},
	}
	deleteCmd.Flags().BoolVarP(&force, "force", "f", force, "skip the confirmation prompt")

	c.AddCommand(createCmd, updateCmd, deleteCmd)
	return c
}

func runProjectCreate(cmd *cobra.Command, opts *projectCreateOptions, args []string) error {
	printActiveIdentity()
	client, err := getAPIClient()
	if err != nil {
		return err
	}

	createOpts, err := buildProjectCreateOptions(opts)
	if err != nil {
		return err
	}

	project, resp, err := client.Projects.Create(cmd.Context(), &dotenv.Project{
		Name:         args[0],
		Description:  opts.description,
		SecretFormat: opts.format,
	}, createOpts)
	if resp != nil {
		defer resp.Body.Close()
	}
	if err != nil {
		return HandleAPIError(err)
	}

	ui.PrintSuccessf("Created project %s (%s)", project.Name, project.Slug)
	if createOpts.StorageMode == managedClient {
		ui.PrintInfof(
			"Client-managed encryption established. Keep your key safe — it is " +
				"required to push and pull and is never stored on the server.",
		)
	}
	return nil
}

// buildProjectCreateOptions resolves the encryption setup for project creation.
// The default is client-managed (the server holds no key): the CLI resolves a
// key (flag/env/prompt), derives a PBKDF2 proof, and registers only the proof —
// never the key. --storage server defers to a server-generated key (no proof).
func buildProjectCreateOptions(create *projectCreateOptions) (*dotenv.ProjectCreateOptions, error) {
	storage := create.storage
	if storage == "" {
		storage = managedClient
	}
	if storage != managedClient && storage != managedServer {
		return nil, fmt.Errorf("invalid --storage %q: use 'client' or 'server'", storage)
	}

	opts := &dotenv.ProjectCreateOptions{StorageMode: storage}
	if storage != managedClient {
		return opts, nil
	}

	key, err := resolveClientKeyValue(
		create.clientKey, promptForClientKey,
		"This project will use client-managed encryption. Choose an encryption key to use for it.",
	)
	if err != nil {
		return nil, err
	}

	salt, proof, iters, err := dotenv.GenerateKeyProof(key)
	if err != nil {
		return nil, fmt.Errorf("failed to derive key proof: %w", err)
	}
	opts.KeyCheck = proof
	opts.KeyCheckSalt = salt
	opts.KeyCheckIterations = iters
	return opts, nil
}

func runProjectUpdate(cmd *cobra.Command, opts *projectUpdateOptions, args []string) error {
	printActiveIdentity()
	client, err := getAPIClient()
	if err != nil {
		return err
	}

	project, resp, err := client.Projects.Update(cmd.Context(), args[0], &dotenv.Project{
		Name:        opts.name,
		Description: opts.description,
		Slug:        opts.slug,
	})
	if resp != nil {
		defer resp.Body.Close()
	}
	if err != nil {
		return HandleAPIError(err)
	}

	ui.PrintSuccessf("Updated project %s (%s)", project.Name, project.Slug)
	return nil
}

func runProjectDelete(cmd *cobra.Command, force bool, args []string) error {
	printActiveIdentity()
	client, err := getAPIClient()
	if err != nil {
		return err
	}

	if !force {
		confirmed, confirmErr := ui.Confirm(
			fmt.Sprintf("Delete project %q and ALL its targets, environments and secrets? This cannot be undone.", args[0]),
			false,
		)
		if confirmErr != nil {
			return confirmErr
		}
		if !confirmed {
			ui.PrintInfof("Deletion canceled")
			return nil
		}
	}

	resp, err := client.Projects.Delete(cmd.Context(), args[0])
	if resp != nil {
		defer resp.Body.Close()
	}
	if err != nil {
		return HandleAPIError(err)
	}

	ui.PrintSuccessf("Deleted project %s", args[0])
	return nil
}
