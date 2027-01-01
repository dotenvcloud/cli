package cmd

import (
	"context"
	"fmt"
	"os"

	"github.com/spf13/viper"

	dotenv "github.com/dotenvcloud/sdk-go"

	"github.com/dotenvcloud/cli/internal/auth"
	"github.com/dotenvcloud/cli/internal/client"
	"github.com/dotenvcloud/cli/internal/config"
	"github.com/dotenvcloud/cli/internal/hierarchy"
	"github.com/dotenvcloud/cli/internal/ui"
)

// apiClientFactory is the indirection seam tests use to swap in a fake
// client. Default is buildAPIClient; tests override via t.Cleanup.
var apiClientFactory = buildAPIClient

// getAPIClient returns a configured API client. Behavior is identical to
// the (now-deleted) getAPIClientWithoutOrgContext when withOrg is false.
func getAPIClient() (*dotenv.Client, error) {
	return apiClientFactory(true)
}

// getAPIClientWithoutOrgContext returns a client without enforcing that an
// organization is selected — used by commands like "org list" that pre-date
// org selection.
func getAPIClientWithoutOrgContext() (*dotenv.Client, error) {
	return apiClientFactory(false)
}

// getAPIClientFor returns a client scoped to organization (a ULID), or to the
// current one when organization is empty.
func getAPIClientFor(organization string) (*dotenv.Client, error) {
	if organization == "" {
		return getAPIClient()
	}
	c, err := getAPIClientWithoutOrgContext()
	if err != nil {
		return nil, err
	}
	c.SetOrganization(organization)
	return c, nil
}

func buildAPIClient(withOrg bool) (*dotenv.Client, error) {
	env := config.LoadEnvConfig()
	flagAPIKey := viper.GetString("api_key")

	// Environment / --api-key credentials take precedence and bypass the
	// account store entirely (CI/CD).
	if config.UsingEnvCredential(flagAPIKey) {
		resolved := config.ResolveAuth(flagAPIKey, env, nil)
		factory := client.NewFactory(resolved.APIURL)
		org := ""
		if withOrg {
			org = resolved.Organization
		}
		return factory.NewClientFromAPIKey(resolved.APIKey, resolved.APIURL, org), nil
	}

	// Otherwise use the current stored account.
	account, err := getCurrentAccount()
	if err != nil {
		return nil, err
	}
	resolved := config.ResolveAuth(flagAPIKey, env, account)
	factory := client.NewFactory(resolved.APIURL)

	if withOrg {
		if account.GetCurrentOrganizationULID() == "" {
			return nil, fmt.Errorf("no organization selected. Run 'dotenv org list' to see available organizations")
		}
	}

	if account.IsOAuth() {
		configPath, err := config.ConfigPath()
		if err != nil {
			return nil, fmt.Errorf("failed to locate config directory: %w", err)
		}
		am, err := config.NewAccountManager(configPath)
		if err != nil {
			return nil, fmt.Errorf("failed to initialize account manager: %w", err)
		}

		ctx := context.Background()
		return factory.RefreshTokenAndCreateClient(ctx, account, am, withOrg)
	}

	return factory.NewClientFromAccount(account, withOrg)
}

// RefreshOrganizationsIfNeeded checks if organizations need refresh and refreshes them
// This should be called explicitly when needed, not in a background goroutine
func RefreshOrganizationsIfNeeded(ctx context.Context) error {
	// Environment / --api-key credentials bypass the account store; there is no
	// stored account to refresh, and consulting one would surface stale-account
	// warnings during CI/CD runs.
	if config.UsingEnvCredential(viper.GetString("api_key")) {
		return nil
	}

	account, err := getCurrentAccount()
	if err != nil {
		return err
	}

	if !account.NeedsOrganizationRefresh() {
		return nil
	}

	configPath, err := config.ConfigPath()
	if err != nil {
		return fmt.Errorf("failed to locate config directory: %w", err)
	}

	am, err := config.NewAccountManager(configPath)
	if err != nil {
		return fmt.Errorf("failed to initialize account manager: %w", err)
	}

	tokenManager := auth.NewTokenManager(am)
	orgRemoved, err := tokenManager.RefreshOrganizationsIfNeeded(ctx, account)
	if err != nil {
		return fmt.Errorf("failed to refresh organizations: %w", err)
	}

	if orgRemoved {
		ui.PrintWarningf("Current organization no longer exists. Please select a new one with 'dotenv org use'")
	}

	return nil
}

// accountForErrorContext returns the current account if available, surfacing a
// warning when it cannot be loaded. Use in error-handling paths where the
// account is needed only to enrich a subsequent error message.
func accountForErrorContext() *config.Account {
	if config.UsingEnvCredential(viper.GetString("api_key")) {
		return nil
	}
	account, err := getCurrentAccount()
	if err != nil {
		ui.PrintWarningf("account context unavailable: %v", err)
	}
	return account
}

// getCurrentAccount returns the current account
func getCurrentAccount() (*config.Account, error) {
	configPath, err := config.ConfigPath()
	if err != nil {
		return nil, fmt.Errorf("failed to get config path: %w", err)
	}
	am, err := config.NewAccountManager(configPath)
	if err != nil {
		return nil, fmt.Errorf("failed to load config: %w", err)
	}

	account, err := am.GetCurrent()
	if err != nil {
		return nil, fmt.Errorf("no accounts configured. Run 'dotenv login' to add an account")
	}
	if account.CredentialsUnreadable() {
		return nil, config.UnreadableCredentialsError(account.Name)
	}

	// TODO: Apply any environment overrides if needed

	return account, nil
}

// displayAccountInfo displays the current account and organization info
func displayAccountInfo(organization string) error {
	account, err := getCurrentAccount()
	if err != nil {
		return err
	}

	orgName := ""
	switch {
	case organization != "":
		orgName = accountOrganizationName(account, organization)
	case account.IsOAuth():
		org, err := account.GetCurrentOrganization()
		if err == nil {
			orgName = org.Name
		}
	case account.Organization != nil:
		orgName = account.Organization.Name
	}

	if orgName != "" {
		ui.PrintInfof("[Account: %s | Organization: %s]", account.Name, orgName)
	} else {
		ui.PrintInfof("[Account: %s]", account.Name)
	}

	return nil
}

// accountOrganizationName names the account's organization with that ULID, or
// returns the ULID when the account does not list it.
func accountOrganizationName(account *config.Account, ulid string) string {
	for _, org := range account.Organizations {
		if org.ULID == ulid {
			return org.Name
		}
	}
	if account.Organization != nil && account.Organization.ULID == ulid {
		return account.Organization.Name
	}
	return ulid
}

// printActiveIdentity shows which credentials a command is using so it is always
// clear who you are and which organization you are acting on. Environment /
// --api-key credentials are announced explicitly (CI/CD); otherwise the current
// stored account is shown. This is the single place commands report identity.
func printActiveIdentity() {
	printActiveIdentityIn("")
}

// printActiveIdentityIn is printActiveIdentity for a command whose
// --organization flag names the organization it acts on.
func printActiveIdentityIn(organization string) {
	if config.UsingEnvCredential(viper.GetString("api_key")) {
		org := organization
		if org == "" {
			org = os.Getenv(config.EnvOrganization)
		}
		if org != "" {
			ui.PrintInfof("[Using environment credentials | Organization: %s]", org)
		} else {
			ui.PrintInfof("[Using environment credentials]")
		}
		return
	}

	if err := displayAccountInfo(organization); err != nil {
		ui.PrintWarningf("Could not display account info: %v", err)
	}
}

// warnUnloadedChildren warns when n's targets or environments failed to load.
func warnUnloadedChildren(n *hierarchy.Node) {
	if n.ChildrenErr == nil {
		return
	}
	children := resourceTargets
	if n.Type == hierarchy.NodeTypeTarget {
		children = resourceEnvironments
	}
	ui.PrintWarningf("Failed to fetch %s for %s: %v", children, n.Path, n.ChildrenErr)
}

func warnAllUnloadedChildren(root *hierarchy.Node) {
	_ = root.Walk(func(n *hierarchy.Node) error {
		warnUnloadedChildren(n)
		return nil
	})
}
