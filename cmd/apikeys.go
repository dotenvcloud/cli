package cmd

import (
	"fmt"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	dotenv "github.com/dotenvcloud/sdk-go"

	"github.com/dotenvcloud/cli/internal/ui"
)

var apikeysCmd = &cobra.Command{
	Use:   "apikeys",
	Short: "Manage organization API keys",
	Long: `Manage API keys for your organization. API keys provide programmatic
access to the DotEnv API and are used for CI/CD integrations.

API keys have abilities (permissions) that control what operations they can perform.`,

	Example: `  # List all API keys
  dotenv apikeys list

  # Create a new API key
  dotenv apikeys create "CI/CD Key" --abilities="secret:read,project:read"

  # Update an API key name
  dotenv apikeys update key-id --name="New Name"

  # Delete an API key
  dotenv apikeys delete key-id

  # Rotate an API key
  dotenv apikeys rotate key-id`,
}

// Subcommands
var (
	apikeysListCmd   *cobra.Command
	apikeysCreateCmd *cobra.Command
	apikeysUpdateCmd *cobra.Command
	apikeysDeleteCmd *cobra.Command
	apikeysRotateCmd *cobra.Command
)

// Flags
var (
	apiKeyName      string
	apiKeyAbilities []string
	apiKeyExpires   string
	apiKeyForce     bool
)

var availableAbilities = []struct{ name, description string }{
	{"*", "Full access"},
	{"secret:read", "Read secrets"},
	{"secret:write", "Write secrets"},
	{"secret:decrypt", "Decrypt secrets (server-side only)"},
	{"secret:history", "List and read secret version history"},
	{"secret:restore", "Restore a secret version"},
	{"secret:purge", "Delete versions / purge history"},
	{"key:retrieve", "Retrieve encryption keys"},
	{"key:rotate", "Rotate encryption keys"},
	{"project:create", "Create projects"},
	{"project:read", "Read projects"},
	{"project:update", "Update projects"},
	{"project:delete", "Delete projects"},
	{"target:create", "Create targets"},
	{"target:read", "Read targets"},
	{"target:update", "Update targets"},
	{"target:delete", "Delete targets"},
	{"environment:create", "Create environments"},
	{"environment:read", "Read environments"},
	{"environment:update", "Update environments"},
	{"environment:delete", "Delete environments"},
	{"team:create", "Create teams"},
	{"team:read", "Read teams"},
	{"team:update", "Update teams"},
	{"team:delete", "Delete teams"},
	{"organization:create", "Create organizations"},
	{"organization:read", "Read organizations"},
	{"organization:update", "Update organizations"},
	{"organization:delete", "Delete organizations"},
	{"api-token:create", "Create API tokens"},
	{"api-token:read", "Read API tokens"},
	{"api-token:update", "Update API tokens"},
	{"api-token:delete", "Delete API tokens"},
	{"member:create", "Create members"},
	{"member:read", "Read members"},
	{"member:update", "Update members"},
	{"member:delete", "Delete members"},
	{"billing:read", "Read billing information"},
	{"billing:write", "Manage billing and subscriptions"},
}

func abilitiesHelp() string {
	var b strings.Builder
	for _, a := range availableAbilities {
		fmt.Fprintf(&b, "  %-21s %s\n", a.name, a.description)
	}
	return strings.TrimSuffix(b.String(), "\n")
}

//nolint:gochecknoinits // cobra subcommand registration is idiomatic in init
func init() {
	// List command
	apikeysListCmd = &cobra.Command{
		Use:   subcommandList,
		Short: "List all API keys",
		Long:  `List all API keys for the current organization.`,
		RunE:  runAPIKeysList,
	}

	// Create command
	apikeysCreateCmd = &cobra.Command{
		Use:   subcommandCreate,
		Short: "Create a new API key",
		Long: "Create a new API key with specified abilities (permissions).\n\n" +
			"Available abilities:\n" + abilitiesHelp(),
		Args: cobra.ExactArgs(1),
		RunE: runAPIKeysCreate,
	}
	apikeysCreateCmd.Flags().StringSliceVar(&apiKeyAbilities, "abilities", []string{},
		"comma-separated list of abilities (required)")
	apikeysCreateCmd.Flags().StringVar(&apiKeyExpires, "expires", "",
		"expiration date (RFC3339 format, e.g. 2024-12-31T23:59:59Z)")
	if err := apikeysCreateCmd.MarkFlagRequired("abilities"); err != nil {
		panic(fmt.Sprintf("failed to mark abilities required: %v", err))
	}

	// Update command
	apikeysUpdateCmd = &cobra.Command{
		Use:   "update [key-id]",
		Short: "Update an API key",
		Long:  `Update an API key's name.`,
		Args:  cobra.ExactArgs(1),
		RunE:  runAPIKeysUpdate,
	}
	apikeysUpdateCmd.Flags().StringVar(&apiKeyName, "name", "",
		"new name for the API key (required)")
	if err := apikeysUpdateCmd.MarkFlagRequired("name"); err != nil {
		panic(fmt.Sprintf("failed to mark name required: %v", err))
	}

	// Delete command
	apikeysDeleteCmd = &cobra.Command{
		Use:   "delete [key-id]",
		Short: "Delete an API key",
		Long:  `Delete an API key. This action is irreversible.`,
		Args:  cobra.ExactArgs(1),
		RunE:  runAPIKeysDelete,
	}

	// Rotate command
	apikeysRotateCmd = &cobra.Command{
		Use:   "rotate [key-id]",
		Short: "Rotate an API key",
		Long: `Rotate an API key to generate a new token while keeping the same
permissions and configuration. The old token will be immediately invalidated.`,
		Args: cobra.ExactArgs(1),
		RunE: runAPIKeysRotate,
	}

	apikeysDeleteCmd.Flags().BoolVarP(&apiKeyForce, "force", "f", false, "skip the confirmation prompt")
	apikeysRotateCmd.Flags().BoolVarP(&apiKeyForce, "force", "f", false, "skip the confirmation prompt")

	// Add subcommands
	apikeysCmd.AddCommand(apikeysListCmd)
	apikeysCmd.AddCommand(apikeysCreateCmd)
	apikeysCmd.AddCommand(apikeysUpdateCmd)
	apikeysCmd.AddCommand(apikeysDeleteCmd)
	apikeysCmd.AddCommand(apikeysRotateCmd)
}

func runAPIKeysList(cmd *cobra.Command, _ []string) error {
	// Get API client
	client, err := getAPIClient()
	if err != nil {
		return err
	}

	// Get organization from config
	org := viper.GetString("organization")
	if org == "" {
		return fmt.Errorf("organization not set in configuration")
	}

	ui.PrintInfof("Listing API keys for organization %s...", org)

	// List API keys
	keys, listResp, err := client.APIKeys.List(cmd.Context(), org)
	if listResp != nil {
		defer listResp.Body.Close()
	}
	if err != nil {
		return HandleAPIError(err, accountForErrorContext())
	}

	if len(keys) == 0 {
		ui.PrintWarningf("No API keys found")
		return nil
	}

	// Display in table format
	w := tabwriter.NewWriter(ui.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "ID\tNAME\tTOKEN PREFIX\tABILITIES\tLAST USED\tCREATED")
	fmt.Fprintln(w, "──\t────\t────────────\t─────────\t─────────\t───────")

	for _, key := range keys {
		lastUsed := "Never"
		if key.LastUsedAt != nil {
			lastUsed = key.LastUsedAt.Format("2006-01-02")
		}

		abilities := strings.Join(key.Abilities, ", ")
		if len(abilities) > 40 {
			abilities = abilities[:37] + "..."
		}

		fmt.Fprintf(w, "%s\t%s\t%s...\t%s\t%s\t%s\n",
			key.ID,
			key.Name,
			key.TokenPrefix,
			abilities,
			lastUsed,
			key.CreatedAt.Format("2006-01-02"),
		)
	}
	w.Flush()

	return nil
}

func runAPIKeysCreate(cmd *cobra.Command, args []string) error {
	name := args[0]

	// Get API client
	client, err := getAPIClient()
	if err != nil {
		return err
	}

	// Get organization from config
	org := viper.GetString("organization")
	if org == "" {
		return fmt.Errorf("organization not set in configuration")
	}

	// Parse expiration if provided
	var expiresAt *time.Time
	if apiKeyExpires != "" {
		t, parseErr := time.Parse(time.RFC3339, apiKeyExpires)
		if parseErr != nil {
			return fmt.Errorf("invalid expiration date format: %w", parseErr)
		}
		expiresAt = &t
	}

	ui.PrintInfof("Creating API key '%s' with abilities: %s", name, strings.Join(apiKeyAbilities, ", "))

	// Create request
	createReq := dotenv.APIKeyCreateRequest{
		Name:      name,
		Abilities: apiKeyAbilities,
		ExpiresAt: expiresAt,
	}

	// Create API key
	resp, createResp, err := client.APIKeys.Create(cmd.Context(), org, createReq)
	if createResp != nil {
		defer createResp.Body.Close()
	}
	if err != nil {
		return HandleAPIError(err, accountForErrorContext())
	}

	ui.PrintSuccessf("API key created successfully!")
	fmt.Println()
	ui.PrintWarningf("IMPORTANT: Save this token - it will not be shown again!")
	fmt.Println()
	// Note: the create endpoint does not return the key's id; run
	// `dotenv apikeys list` to see it (and the ULID used for delete/rotate).
	fmt.Printf("Name:  %s\n", resp.Name)
	fmt.Printf("Token: %s\n", resp.Token)
	fmt.Println()
	ui.PrintInfof("To use this API key:")
	fmt.Println("  export DOTENV_API_KEY=" + resp.Token)
	fmt.Println("  # or")
	fmt.Println("  dotenv --api-key=" + resp.Token + " pull myproject")

	return nil
}

func runAPIKeysUpdate(cmd *cobra.Command, args []string) error {
	keyID := args[0]

	// Get API client
	client, err := getAPIClient()
	if err != nil {
		return err
	}

	// Get organization from config
	org := viper.GetString("organization")
	if org == "" {
		return fmt.Errorf("organization not set in configuration")
	}

	ui.PrintInfof("Updating API key %s...", keyID)

	// Update request
	updateReq := dotenv.APIKeyUpdateRequest{
		Name: apiKeyName,
	}

	// Update API key
	key, updateResp, err := client.APIKeys.Update(cmd.Context(), org, keyID, updateReq)
	if updateResp != nil {
		defer updateResp.Body.Close()
	}
	if err != nil {
		return HandleAPIError(err, accountForErrorContext())
	}

	ui.PrintSuccessf("API key updated successfully!")
	fmt.Printf("ID:   %s\n", key.ID)
	fmt.Printf("Name: %s\n", key.Name)

	return nil
}

func runAPIKeysDelete(cmd *cobra.Command, args []string) error {
	keyID := args[0]

	// Get API client
	client, err := getAPIClient()
	if err != nil {
		return err
	}

	// Get organization from config
	org := viper.GetString("organization")
	if org == "" {
		return fmt.Errorf("organization not set in configuration")
	}

	// Confirm deletion
	if !apiKeyForce {
		msg := fmt.Sprintf("Are you sure you want to delete API key %s? This action cannot be undone.", keyID)
		confirmed, confirmErr := ui.Confirm(msg, false)
		if confirmErr != nil {
			return confirmErr
		}
		if !confirmed {
			ui.PrintInfof("Deletion canceled")
			return nil
		}
	}

	ui.PrintInfof("Deleting API key %s...", keyID)

	// Delete API key
	delResp, err := client.APIKeys.Delete(cmd.Context(), org, keyID)
	if delResp != nil {
		defer delResp.Body.Close()
	}
	if err != nil {
		return HandleAPIError(err, accountForErrorContext())
	}

	ui.PrintSuccessf("API key deleted successfully!")

	return nil
}

func runAPIKeysRotate(cmd *cobra.Command, args []string) error {
	keyID := args[0]

	// Get API client
	client, err := getAPIClient()
	if err != nil {
		return err
	}

	// Get organization from config
	org := viper.GetString("organization")
	if org == "" {
		return fmt.Errorf("organization not set in configuration")
	}

	// Confirm rotation
	if !apiKeyForce {
		confirmed, confirmErr := ui.Confirm(
			fmt.Sprintf("Are you sure you want to rotate API key %s? The old token will be immediately invalidated.", keyID),
			false,
		)
		if confirmErr != nil {
			return confirmErr
		}
		if !confirmed {
			ui.PrintInfof("Rotation canceled")
			return nil
		}
	}

	ui.PrintInfof("Rotating API key %s...", keyID)

	// Rotate API key
	resp, rotateResp, err := client.APIKeys.Rotate(cmd.Context(), org, keyID)
	if rotateResp != nil {
		defer rotateResp.Body.Close()
	}
	if err != nil {
		return HandleAPIError(err, accountForErrorContext())
	}

	ui.PrintSuccessf("API key rotated successfully!")
	fmt.Println()
	ui.PrintWarningf("IMPORTANT: Save this new token - it will not be shown again!")
	ui.PrintWarningf("The old token has been invalidated.")
	fmt.Println()
	fmt.Printf("ID:    %s\n", resp.ID)
	fmt.Printf("Name:  %s\n", resp.Name)
	fmt.Printf("Token: %s\n", resp.Token)
	fmt.Println()
	ui.PrintInfof("To use this API key:")
	fmt.Println("  export DOTENV_API_KEY=" + resp.Token)
	fmt.Println("  # or")
	fmt.Println("  dotenv --api-key=" + resp.Token + " pull myproject")

	return nil
}
