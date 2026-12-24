package cmd

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	dotenv "github.com/dotenvcloud/sdk-go"

	"github.com/dotenvcloud/cli/internal/config"
	"github.com/dotenvcloud/cli/internal/ui"
)

// ErrClientManagedKey indicates that the project uses client-managed encryption
var ErrClientManagedKey = errors.New("project uses client-managed encryption")

var errOrgListNeedsOAuth = errors.New(
	"API key authentication only shows the organization tied to the key. Use OAuth for listing all organizations",
)

// HandleAPIError provides user-friendly error messages with suggested actions.
// It recognizes SDK errors anywhere in err's chain.
func HandleAPIError(err error) error {
	if err == nil {
		return nil
	}

	// Check for client-managed key error — either CLI's sentinel or the SDK
	// typed sentinel exposed by F-19.
	if errors.Is(err, ErrClientManagedKey) || errors.Is(err, dotenv.ErrClientManagedEncryption) {
		return fmt.Errorf("this project uses client-managed encryption. " +
			"Provide your key via --client-key=<key file>, the DOTENV_CLIENT_KEY env var, or you will be prompted for it")
	}

	var (
		notFound     *dotenv.ErrNotFound
		unauthorized *dotenv.ErrUnauthorized
		forbidden    *dotenv.ErrForbidden
		rateLimited  *dotenv.ErrRateLimited
		validation   *dotenv.ErrValidation
		planLimit    *dotenv.ErrPlanLimitExceeded
		overdue      *dotenv.ErrPaymentOverdue
	)
	switch {
	case errors.As(err, &notFound):
		return handleNotFoundError(notFound)
	case errors.As(err, &unauthorized):
		return handleUnauthorizedError(accountForErrorContext())
	case errors.As(err, &forbidden):
		return handleForbiddenError(forbidden, accountForErrorContext())
	case errors.As(err, &rateLimited):
		return fmt.Errorf("rate limit exceeded. Please wait %d seconds before trying again", rateLimited.RetryAfter)
	case errors.As(err, &validation):
		return handleValidationError(validation)
	case errors.As(err, &planLimit):
		return handlePlanLimitError(planLimit)
	case errors.As(err, &overdue):
		return handlePaymentOverdueError(overdue)
	}

	return err
}

func handleNotFoundError(err *dotenv.ErrNotFound) error {
	switch err.Resource {
	case resourceOrganization:
		return fmt.Errorf("organization '%s' not found. Run 'dotenv org list' to see available organizations", err.ID)
	case resourceProject:
		return fmt.Errorf("project '%s' not found. Run 'dotenv list projects' to see available projects", err.ID)
	case resourceTarget:
		return fmt.Errorf("target '%s' not found. Run 'dotenv list targets <project>' to see available targets", err.ID)
	case resourceEnvironment:
		return fmt.Errorf(
			"environment '%s' not found. Run 'dotenv list environments <project>/<target>' to see available environments",
			err.ID,
		)
	case resourceSecret:
		return fmt.Errorf("secret '%s' not found", err.ID)
	default:
		if err.ID != "" {
			return fmt.Errorf("%s '%s' not found", err.Resource, err.ID)
		}
		return fmt.Errorf("%s not found", err.Resource)
	}
}

func handleValidationError(err *dotenv.ErrValidation) error {
	fields := make([]string, 0, len(err.Errors))
	for _, field := range slices.Sorted(maps.Keys(err.Errors)) {
		fields = append(fields, field+": "+err.Errors[field])
	}
	return fmt.Errorf("validation failed: %s", strings.Join(fields, "; "))
}

func handleUnauthorizedError(account *config.Account) error {
	if account != nil && account.IsOAuth() {
		if account.IsTokenExpired() {
			return fmt.Errorf("your session has expired. Please run 'dotenv login' to authenticate again")
		}
		return fmt.Errorf("authentication failed: your login is no longer valid. Run 'dotenv login' to sign in again")
	}
	return fmt.Errorf("authentication failed: the API key is invalid or expired")
}

func handleForbiddenError(err *dotenv.ErrForbidden, account *config.Account) error {
	who := "this API key"
	if account != nil && account.IsOAuth() {
		who = "your account"
	}

	permission := "permission"
	if err.RequiredPermission != "" {
		permission = fmt.Sprintf("the '%s' permission", err.RequiredPermission)
	}

	switch {
	case err.Resource != "" && err.ID != "":
		return fmt.Errorf("access denied: %s lacks %s to access %s '%s'", who, permission, err.Resource, err.ID)
	case err.Resource != "":
		return fmt.Errorf("access denied: %s lacks %s to access %s", who, permission, err.Resource)
	default:
		return fmt.Errorf("access denied: %s lacks %s for this request", who, permission)
	}
}

func handleOrgListError(err error) error {
	if forbidden, ok := errors.AsType[*dotenv.ErrForbidden](err); ok {
		return orgListForbiddenError(forbidden, accountForErrorContext())
	}
	return HandleAPIError(err)
}

func orgListForbiddenError(err *dotenv.ErrForbidden, account *config.Account) error {
	if err.RequiredPermission == "" && (account == nil || !account.IsOAuth()) {
		return errOrgListNeedsOAuth
	}
	return handleForbiddenError(err, account)
}

func handlePaymentOverdueError(err *dotenv.ErrPaymentOverdue) error {
	msg := "payment overdue: " + err.Error()
	if err.PayURL != "" {
		msg += "\nPay the overdue invoice: " + err.PayURL
	}
	return errors.New(msg)
}

func handlePlanLimitError(err *dotenv.ErrPlanLimitExceeded) error {
	msg := "plan limit exceeded: " + err.Error()
	if err.UpgradeURL != "" && !strings.Contains(msg, err.UpgradeURL) {
		msg += "\nUpgrade: " + err.UpgradeURL
	}
	return errors.New(msg)
}

// ShowErrorWithHelp displays an error with helpful suggestions
func ShowErrorWithHelp(err error) {
	if err == nil {
		return
	}

	ui.PrintErrorf("%v", err)

	// Add contextual help based on error message
	msg := err.Error()
	switch {
	case strings.Contains(msg, "no organization selected"):
		ui.PrintInfof("\nTo fix this:")
		ui.PrintInfof("1. Run 'dotenv org list' to see available organizations")
		ui.PrintInfof("2. Run 'dotenv org use <organization>' to select one")

	case strings.Contains(msg, "not found"):
		ui.PrintInfof("\nTo troubleshoot:")
		ui.PrintInfof("1. Check your spelling and try again")
		ui.PrintInfof("2. Run 'dotenv list' commands to see available resources")
		ui.PrintInfof("3. Ensure you have the correct organization selected")

	case strings.Contains(msg, "API key is invalid or expired"):
		ui.PrintInfof("\nTo fix this:")
		ui.PrintInfof("1. Check the key in DOTENV_API_KEY or --api-key")
		ui.PrintInfof("2. Create a new key with 'dotenv apikeys create' or in the dashboard")

	case strings.Contains(msg, "access denied"):
		ui.PrintInfof("\nTo resolve:")
		ui.PrintInfof("1. Contact your organization administrator for access")
		ui.PrintInfof("2. Check that you're using the correct organization")
		ui.PrintInfof("3. Verify your account has the necessary permissions")

	case strings.Contains(msg, "session has expired"):
		ui.PrintInfof("\nYour authentication has expired. Please run:")
		ui.PrintInfof("  dotenv login")

	case strings.Contains(msg, "client-managed encryption"):
		ui.PrintInfof("\nThis project uses client-managed encryption keys.")
		ui.PrintInfof("Provide your key in any of these ways:")
		ui.PrintInfof("1. --client-key=<file> (recommended): dotenv pull <project> --client-key=path/to/key")
		ui.PrintInfof("2. DOTENV_CLIENT_KEY=<value> environment variable (less safe)")
		ui.PrintInfof("3. Or wait to be prompted for the key")
	}
}
