package cmd

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/spf13/cobra"

	dotenv "github.com/dotenvcloud/sdk-go"

	"github.com/dotenvcloud/cli/internal/ui"
)

type pathOptions struct {
	exact  bool
	regex  bool
	kind   string
	output string
}

func newPathCmd() *cobra.Command {
	opts := &pathOptions{kind: "all", output: "list"}
	c := &cobra.Command{
		Use:   "path <search-term>",
		Short: "Find resources by name and get their paths",
		Long: `Search for projects, targets, or environments by name and get their full paths.
    
This command provides a quick way to find resource paths for use with other commands.
Supports exact matching, fuzzy matching, and regular expression patterns.`,

		Example: `  # Find all resources containing "prod"
  dotenv path prod
  
  # Find exact match for "production"
  dotenv path production --exact
  
  # Find using regex pattern
  dotenv path "prod.*api" --regex
  
  # Find only environments
  dotenv path staging --type=environment
  
  # Get first match only
  dotenv path myapp --output=first`,

		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runPath(cmd, opts, args)
		},
	}

	c.Flags().BoolVar(&opts.exact, "exact", opts.exact,
		"match exact names only")
	c.Flags().BoolVar(&opts.regex, "regex", opts.regex,
		"treat search term as regex pattern")
	c.Flags().StringVar(&opts.kind, "type", opts.kind,
		"resource type to search (all, project, target, environment)")
	c.Flags().StringVar(&opts.output, "output", opts.output,
		"output format (list, first, count)")
	return c
}

func runPath(cmd *cobra.Command, opts *pathOptions, args []string) error {
	printActiveIdentity()

	searchTerm := args[0]
	if opts.exact && opts.regex {
		return fmt.Errorf("cannot use both --exact and --regex")
	}

	var searchRegex *regexp.Regexp
	if opts.regex {
		var err error
		searchRegex, err = regexp.Compile(searchTerm)
		if err != nil {
			return fmt.Errorf("invalid regex pattern: %w", err)
		}
	}

	client, err := getAPIClient()
	if err != nil {
		return err
	}

	matches, err := searchResources(cmd.Context(), client, pathQuery{term: searchTerm, regex: searchRegex, exact: opts.exact})
	if err != nil {
		return err
	}

	if opts.kind != resourceAll {
		filtered := []resourceMatch{}
		for _, match := range matches {
			if strings.EqualFold(match.Type, opts.kind) {
				filtered = append(filtered, match)
			}
		}
		matches = filtered
	}

	return printPathMatches(matches, searchTerm, opts.output)
}

func printPathMatches(matches []resourceMatch, searchTerm, output string) error {
	switch output {
	case "first":
		if len(matches) == 0 {
			return fmt.Errorf("no matches found")
		}
		fmt.Println(matches[0].Path)
	case "count":
		fmt.Println(len(matches))
	default: // "list"
		if len(matches) == 0 {
			ui.PrintWarningf("No matches found for '%s'", searchTerm)
			return nil
		}
		for _, match := range matches {
			fmt.Printf("%s\t# %s: %s\n", match.Path, match.Type, match.Name)
		}
	}
	return nil
}

type resourceMatch struct {
	Type string
	Path string
	Name string
}

func searchResources(ctx context.Context, client *dotenv.Client, query pathQuery) ([]resourceMatch, error) {
	projects, projResp, err := client.Projects.List(ctx, nil)
	if projResp != nil {
		defer projResp.Body.Close()
	}
	if err != nil {
		return nil, fmt.Errorf("failed to list projects: %w", err)
	}

	matches := []resourceMatch{}
	for _, project := range projects {
		if query.matches(project.Name, project.Slug) {
			matches = append(matches, resourceMatch{
				Type: levelLabelProject,
				Path: project.Slug,
				Name: project.Name,
			})
		}
		matches = append(matches, searchProjectTargets(ctx, client, project, query)...)
	}
	return matches, nil
}

func searchProjectTargets(
	ctx context.Context, client *dotenv.Client, project *dotenv.Project,
	query pathQuery,
) []resourceMatch {
	targets, tgtResp, err := client.Targets.List(ctx, project.Slug, nil)
	if tgtResp != nil {
		defer tgtResp.Body.Close()
	}
	if err != nil {
		ui.PrintDebugf("Failed to fetch targets for %s: %v", project.Slug, err)
		return nil
	}
	var matches []resourceMatch
	for _, target := range targets {
		if query.matches(target.Name, target.Slug) {
			matches = append(matches, resourceMatch{
				Type: levelLabelTarget,
				Path: fmt.Sprintf("%s/%s", project.Slug, target.Slug),
				Name: target.Name,
			})
		}
		matches = append(matches, searchTargetEnvs(ctx, client, project.Slug, target.Slug, query)...)
	}
	return matches
}

func searchTargetEnvs(
	ctx context.Context, client *dotenv.Client,
	projectSlug, targetSlug string, query pathQuery,
) []resourceMatch {
	envs, envResp, err := client.Environments.List(ctx, projectSlug, targetSlug, nil)
	if envResp != nil {
		defer envResp.Body.Close()
	}
	if err != nil {
		ui.PrintDebugf("Failed to fetch environments for %s/%s: %v", projectSlug, targetSlug, err)
		return nil
	}
	var matches []resourceMatch
	for _, env := range envs {
		if query.matches(env.Name, env.Slug) {
			matches = append(matches, resourceMatch{
				Type: levelLabelEnvironment,
				Path: fmt.Sprintf("%s/%s/%s", projectSlug, targetSlug, env.Slug),
				Name: env.Name,
			})
		}
	}
	return matches
}

// pathQuery is what path searches for: a regex, an exact name or slug, or a
// case-insensitive substring.
type pathQuery struct {
	term  string
	regex *regexp.Regexp
	exact bool
}

func (q pathQuery) matches(name, slug string) bool {
	// Handle regex search
	if q.regex != nil {
		return q.regex.MatchString(name) || q.regex.MatchString(slug)
	}

	// Handle exact match
	if q.exact {
		searchLower := strings.ToLower(q.term)
		return strings.EqualFold(name, searchLower) || strings.EqualFold(slug, searchLower)
	}

	// Handle fuzzy match (case-insensitive contains)
	searchLower := strings.ToLower(q.term)
	return strings.Contains(strings.ToLower(name), searchLower) ||
		strings.Contains(strings.ToLower(slug), searchLower)
}
