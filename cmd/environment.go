package cmd

import (
	"fmt"

	"github.com/spf13/cobra"

	dotenv "github.com/dotenvcloud/sdk-go"

	"github.com/dotenvcloud/cli/internal/ui"
)

type environmentCreateOptions struct {
	status      string
	description string
}

type environmentUpdateOptions struct {
	name        string
	status      string
	description string
	slug        string
}

func newEnvironmentCmd() *cobra.Command {
	c := &cobra.Command{
		Use:     resourceEnvironment,
		Aliases: []string{aliasEnv},
		Short:   "Manage environments within a target",
		Long:    `Create, update and delete environments. Use 'dotenv list environments <project>/<target>' to view them.`,
		Example: `  dotenv environment create my-app production api --status production
  dotenv environment update my-app production api --name "API"
  dotenv environment delete my-app production api`,
	}

	create := &environmentCreateOptions{}
	createCmd := &cobra.Command{
		Use:   "create [project] [target] [name]",
		Short: "Create an environment",
		Args:  cobra.ExactArgs(3),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runEnvironmentCreate(cmd, create, args)
		},
	}
	createCmd.Flags().StringVar(&create.status, "status", create.status, "status (production, staging, development, local)")
	createCmd.Flags().StringVar(&create.description, "description", create.description, "environment description")

	update := &environmentUpdateOptions{}
	updateCmd := &cobra.Command{
		Use:   "update [project] [target] [environment]",
		Short: "Update an environment",
		Args:  cobra.ExactArgs(3),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runEnvironmentUpdate(cmd, update, args)
		},
	}
	updateCmd.Flags().StringVar(&update.name, "name", update.name, "new environment name")
	updateCmd.Flags().StringVar(&update.status, "status", update.status, "new status")
	updateCmd.Flags().StringVar(&update.description, "description", update.description, "new description")
	updateCmd.Flags().StringVar(&update.slug, "slug", update.slug, "new slug")

	force := false
	deleteCmd := &cobra.Command{
		Use:   "delete [project] [target] [environment]",
		Short: "Delete an environment and all of its secrets",
		Args:  cobra.ExactArgs(3),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runEnvironmentDelete(cmd, force, args)
		},
	}
	deleteCmd.Flags().BoolVarP(&force, "force", "f", force, "skip the confirmation prompt")

	c.AddCommand(createCmd, updateCmd, deleteCmd)
	return c
}

func runEnvironmentCreate(cmd *cobra.Command, opts *environmentCreateOptions, args []string) error {
	printActiveIdentity()
	client, err := getAPIClient()
	if err != nil {
		return err
	}

	env, resp, err := client.Environments.Create(cmd.Context(), args[0], args[1], &dotenv.Environment{
		Name:        args[2],
		Status:      opts.status,
		Description: opts.description,
	})
	if resp != nil {
		defer resp.Body.Close()
	}
	if err != nil {
		return HandleAPIError(err)
	}

	ui.PrintSuccessf("Created environment %s (%s) in %s/%s", env.Name, env.Slug, args[0], args[1])
	return nil
}

func runEnvironmentUpdate(cmd *cobra.Command, opts *environmentUpdateOptions, args []string) error {
	printActiveIdentity()
	client, err := getAPIClient()
	if err != nil {
		return err
	}

	env, resp, err := client.Environments.Update(cmd.Context(), args[0], args[1], args[2], &dotenv.Environment{
		Name:        opts.name,
		Status:      opts.status,
		Description: opts.description,
		Slug:        opts.slug,
	})
	if resp != nil {
		defer resp.Body.Close()
	}
	if err != nil {
		return HandleAPIError(err)
	}

	ui.PrintSuccessf("Updated environment %s (%s)", env.Name, env.Slug)
	return nil
}

func runEnvironmentDelete(cmd *cobra.Command, force bool, args []string) error {
	printActiveIdentity()
	client, err := getAPIClient()
	if err != nil {
		return err
	}

	if !force {
		confirmed, confirmErr := ui.Confirm(
			fmt.Sprintf("Delete environment %q in %s/%s and ALL its secrets? This cannot be undone.", args[2], args[0], args[1]),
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

	resp, err := client.Environments.Delete(cmd.Context(), args[0], args[1], args[2])
	if resp != nil {
		defer resp.Body.Close()
	}
	if err != nil {
		return HandleAPIError(err)
	}

	ui.PrintSuccessf("Deleted environment %s", args[2])
	return nil
}
