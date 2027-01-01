package cmd

import (
	"github.com/spf13/cobra"

	"github.com/dotenvcloud/cli/internal/ui"
)

type exportOptions struct {
	format   string
	output   string
	template string
	quiet    bool
}

func newExportCmd() *cobra.Command {
	opts := &exportOptions{format: "env"}
	c := &cobra.Command{
		Use:   "export [project]/[target]/[environment]",
		Short: "Export secrets in various formats",
		Long: `Export secrets in different formats for use with other tools
and deployment systems.

Supported formats:
  env        - Standard .env format (default)
  json       - JSON object
  yaml       - YAML format
  shell      - Shell export statements
  dockerfile - Dockerfile ARG/ENV format`,

		Example: `  # Export as .env file
  dotenv export myproject/production/api

  # Export as JSON
  dotenv export myproject/staging --format=json

  # Export as shell exports
  dotenv export myproject --format=shell > exports.sh

  # Export to file
  dotenv export myproject --output=secrets.json --format=json`,

		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runExport(cmd, opts, args)
		},
	}

	c.Flags().StringVarP(&opts.format, "format", "f", opts.format,
		"export format")
	c.Flags().StringVarP(&opts.output, "output", "o", opts.output,
		"output file (default: stdout)")
	c.Flags().StringVar(&opts.template, "template", opts.template,
		"custom template file for export (not implemented yet)")
	c.Flags().BoolVarP(&opts.quiet, "quiet", "q", opts.quiet,
		"suppress non-error output")
	return c
}

func runExport(cmd *cobra.Command, opts *exportOptions, args []string) error {
	// This is essentially the same as pull with different defaults
	// Reuse the pull logic
	pull := newPullOptions()
	pull.format = opts.format
	pull.output = opts.output
	pull.quiet = opts.quiet

	if !opts.quiet {
		ui.PrintInfof("Exporting secrets in %s format...", opts.format)
	}

	return runPull(cmd, pull, args)
}
