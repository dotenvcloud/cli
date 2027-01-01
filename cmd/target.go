package cmd

import (
	"fmt"

	"github.com/spf13/cobra"

	dotenv "github.com/dotenvcloud/sdk-go"

	"github.com/dotenvcloud/cli/internal/ui"
)

type targetUpdateOptions struct {
	name        string
	description string
	slug        string
}

func newTargetCmd() *cobra.Command {
	c := &cobra.Command{
		Use:   resourceTarget,
		Short: "Manage targets within a project",
		Long:  `Create, update and delete targets. Use 'dotenv list targets <project>' to view them.`,
		Example: `  dotenv target create my-app production
  dotenv target update my-app production --name "Prod"
  dotenv target delete my-app production`,
	}

	description := ""
	createCmd := &cobra.Command{
		Use:   "create [project] [name]",
		Short: "Create a target",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runTargetCreate(cmd, description, args)
		},
	}
	createCmd.Flags().StringVar(&description, "description", description, "target description")

	update := &targetUpdateOptions{}
	updateCmd := &cobra.Command{
		Use:   "update [project] [target]",
		Short: "Update a target",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runTargetUpdate(cmd, update, args)
		},
	}
	updateCmd.Flags().StringVar(&update.name, "name", update.name, "new target name")
	updateCmd.Flags().StringVar(&update.description, "description", update.description, "new description")
	updateCmd.Flags().StringVar(&update.slug, "slug", update.slug, "new slug")

	force := false
	deleteCmd := &cobra.Command{
		Use:   "delete [project] [target]",
		Short: "Delete a target and all of its environments and secrets",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runTargetDelete(cmd, force, args)
		},
	}
	deleteCmd.Flags().BoolVarP(&force, "force", "f", force, "skip the confirmation prompt")

	c.AddCommand(createCmd, updateCmd, deleteCmd)
	return c
}

func runTargetCreate(cmd *cobra.Command, description string, args []string) error {
	printActiveIdentity()
	client, err := getAPIClient()
	if err != nil {
		return err
	}

	target, resp, err := client.Targets.Create(cmd.Context(), args[0], &dotenv.Target{
		Name:        args[1],
		Description: description,
	})
	if resp != nil {
		defer resp.Body.Close()
	}
	if err != nil {
		return HandleAPIError(err)
	}

	ui.PrintSuccessf("Created target %s (%s) in project %s", target.Name, target.Slug, args[0])
	return nil
}

func runTargetUpdate(cmd *cobra.Command, opts *targetUpdateOptions, args []string) error {
	printActiveIdentity()
	client, err := getAPIClient()
	if err != nil {
		return err
	}

	target, resp, err := client.Targets.Update(cmd.Context(), args[0], args[1], &dotenv.Target{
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

	ui.PrintSuccessf("Updated target %s (%s)", target.Name, target.Slug)
	return nil
}

func runTargetDelete(cmd *cobra.Command, force bool, args []string) error {
	printActiveIdentity()
	client, err := getAPIClient()
	if err != nil {
		return err
	}

	if !force {
		confirmed, confirmErr := ui.Confirm(
			fmt.Sprintf("Delete target %q in project %q and ALL its environments and secrets? This cannot be undone.", args[1], args[0]),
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

	resp, err := client.Targets.Delete(cmd.Context(), args[0], args[1])
	if resp != nil {
		defer resp.Body.Close()
	}
	if err != nil {
		return HandleAPIError(err)
	}

	ui.PrintSuccessf("Deleted target %s", args[1])
	return nil
}
