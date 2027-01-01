package cmd

import (
	"context"
	"fmt"
	"os"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/dotenvcloud/cli/internal/auth"
	"github.com/dotenvcloud/cli/internal/config"
	"github.com/dotenvcloud/cli/internal/ui"
	"github.com/dotenvcloud/cli/internal/utils"
)

type loginOptions struct {
	noBrowser    bool
	callbackPort string
	apiKey       bool
	status       bool
}

func newLoginCmd() *cobra.Command {
	opts := &loginOptions{}
	c := &cobra.Command{
		Use:   "login",
		Short: "Authenticate with DotEnv",
		Long: `Authenticate with DotEnv using either OAuth2 or Organization API keys.

OAuth2 (default for interactive sessions):
- Opens your browser for authentication
- Provides access to all organizations you're a member of
- Supports automatic token refresh
- Ideal for local development

Organization API Key (for CI/CD):
- Manual entry of organization-specific API key
- Access limited to one organization
- No browser required
- Perfect for automation and CI/CD

Credentials are saved in the OS keychain (macOS Keychain, Windows Credential
Manager, Linux Secret Service). Without one, or with DOTENV_NO_KEYCHAIN=true,
they are saved encrypted in the config file, readable only by you.`,

		Example: `  # OAuth2 login (default)
  dotenv login

  # OAuth2 without opening browser
  dotenv login --no-browser
  
  # Organization API key login
  dotenv login --api-key
  
  # Check authentication status
  dotenv login --status`,

		RunE: func(cmd *cobra.Command, args []string) error {
			return runLogin(cmd, opts, args)
		},
	}

	// Add flags specific to login command
	c.Flags().BoolVar(&opts.noBrowser, "no-browser", opts.noBrowser,
		"print URL instead of opening browser (OAuth2 only)")
	c.Flags().StringVar(&opts.callbackPort, "callback-port", opts.callbackPort,
		"specify callback port for OAuth2 (default: auto)")
	c.Flags().BoolVar(&opts.apiKey, "api-key", opts.apiKey,
		"use organization API key authentication instead of OAuth2")
	c.Flags().BoolVar(&opts.status, "status", opts.status,
		"show current authentication status")
	return c
}

func runLogin(cmd *cobra.Command, opts *loginOptions, args []string) error {
	// Show status if requested
	if opts.status {
		return runStatus(cmd, args)
	}

	// Load account manager
	configPath, err := config.ConfigPath()
	if err != nil {
		return fmt.Errorf("failed to get config path: %w", err)
	}
	am, err := config.NewAccountManager(configPath)
	if err != nil {
		return fmt.Errorf("failed to load config: %w", err)
	}

	// Get API URL
	apiURL := viper.GetString("api_url")
	if apiURL == "" {
		// Check if there's a current account and use its API URL
		if currentAccount, err := am.GetCurrent(); err == nil && currentAccount.APIURL != "" {
			apiURL = currentAccount.APIURL
			ui.PrintInfof("Using API URL from current account: %s", apiURL)
		} else {
			// Fall back to default
			apiURL = getAPIURL()
		}
	}

	// Determine authentication method
	// Use API key if explicitly requested or in non-interactive environment
	if opts.apiKey || os.Getenv("CI") != "" || !isInteractive() {
		return runAPIKeyLogin(cmd.Context(), am, apiURL)
	}

	// Default to OAuth2 for interactive sessions
	browser := auth.BrowserLoginOptions{
		APIUrl:        apiURL,
		CallbackPort:  opts.callbackPort,
		NoBrowser:     opts.noBrowser,
		IsInteractive: true,
	}

	return auth.DoBrowserLogin(cmd.Context(), am, browser)
}

func runAPIKeyLogin(ctx context.Context, am *config.AccountManager, apiURL string) error {
	ui.PrintInfof("Organization API Key Authentication")
	ui.PrintInfof("Use this method for CI/CD and automated workflows")

	// Get API key
	apiKey, err := ui.Password("Enter your organization API key")
	if err != nil {
		return err
	}

	// Validate API key format
	validator := config.NewValidator()
	if validateErr := validator.ValidateAPIKey(apiKey); validateErr != nil {
		return fmt.Errorf("invalid API key: %w", validateErr)
	}

	org, err := verifyAPIKeyOrg(ctx, apiURL, apiKey)
	if err != nil {
		return err
	}
	orgInfo := organizationInfo(org)

	// Get account name
	defaultAccountName := fmt.Sprintf("%s-api", utils.Slugify(orgInfo.Name))
	accountName, err := ui.Input("Account name", defaultAccountName, nil)
	if err != nil {
		return err
	}

	// Create API key account
	if err := am.CreateWithAPIKey(accountName, apiURL, apiKey, &orgInfo); err != nil {
		return fmt.Errorf("failed to create account: %w", err)
	}

	// Set as current
	if err := am.Use(accountName); err != nil {
		return fmt.Errorf("failed to set current account: %w", err)
	}

	ui.PrintSuccessf("API key authentication successful!")
	ui.PrintInfof("Current account: %s", accountName)
	ui.PrintInfof("Organization: %s", orgInfo.Name)

	return nil
}

// showAuthStatus is now handled by the status command

func isInteractive() bool {
	// Check if stdin is a terminal
	stat, _ := os.Stdin.Stat()
	return (stat.Mode() & os.ModeCharDevice) != 0
}
