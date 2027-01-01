package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/fatih/color"
	"github.com/google/uuid"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/dotenvcloud/cli/internal/build"
	"github.com/dotenvcloud/cli/internal/client"
	"github.com/dotenvcloud/cli/internal/config"
	"github.com/dotenvcloud/cli/internal/constants"
	"github.com/dotenvcloud/cli/internal/telemetry"
	"github.com/dotenvcloud/cli/internal/ui"
)

var (
	cfgFile         string // read by initConfig through cobra.OnInitialize
	telemetryClient *telemetry.Client
	commandStart    time.Time
)

type rootOptions struct {
	debug   bool
	quiet   bool
	noColor bool
	apiKey  string
}

// rootCmd represents the base command
var rootCmd *cobra.Command

// NewRootCommand creates a new root command instance.
// This is useful for testing as it returns a fresh command tree.
func NewRootCommand() *cobra.Command {
	opts := &rootOptions{}
	cmd := &cobra.Command{
		Use:   "dotenv",
		Short: "DotEnv CLI - Secure environment variable management",
		Long: `DotEnv CLI provides secure management of environment variables
across projects, targets, and environments with client-side encryption support.

For more information, visit: https://dotenv.cloud/documentation/cli/overview`,

		// Runtime errors are rendered once by main.go via ShowErrorWithHelp;
		// don't let cobra also dump the usage block or a duplicate "Error:" line.
		SilenceUsage:  true,
		SilenceErrors: true,

		PersistentPreRunE: func(cmd *cobra.Command, _ []string) error {
			if err := validateKeyFlags(cmd); err != nil {
				return err
			}

			// Disable color if requested
			if opts.noColor {
				color.NoColor = true
			}

			// Set debug mode
			if opts.debug {
				viper.Set(flagDebug, true)
			}

			// Set quiet mode
			if opts.quiet {
				viper.Set(flagQuiet, true)
			}

			// Mirror cobra's bound writers into the ui package so tests that
			// call rootCmd.SetOut / SetErr capture Print* output too.
			ui.Stdout = cmd.OutOrStdout()
			ui.Stderr = cmd.ErrOrStderr()

			// Record command start time
			commandStart = time.Now()

			// Initialize telemetry if enabled
			initTelemetry()
			return nil
		},
		// Telemetry tracking happens in Execute() so the actual RunE error
		// (which PersistentPostRun cannot see — cobra hands us only the cmd
		// + args, not the returned error) drives the success flag.
	}

	// Setup persistent flags
	cmd.PersistentFlags().StringVar(&cfgFile, "config", "",
		"config file (default is $HOME/.dotenv/config.yaml)")
	cmd.PersistentFlags().BoolVar(&opts.debug, flagDebug, opts.debug,
		"enable debug output")
	cmd.PersistentFlags().BoolVar(&opts.quiet, flagQuiet, opts.quiet,
		"suppress non-error output")
	cmd.PersistentFlags().BoolVar(&opts.noColor, "no-color", opts.noColor,
		"disable colored output")
	cmd.PersistentFlags().StringVar(&opts.apiKey, "api-key", opts.apiKey,
		"API key for authentication (overrides account system)")

	// Bind flags to viper
	for binding, flagName := range map[string]string{
		flagDebug: flagDebug,
		flagQuiet: flagQuiet,
		"api_key": "api-key",
	} {
		if err := viper.BindPFlag(binding, cmd.PersistentFlags().Lookup(flagName)); err != nil {
			panic(fmt.Sprintf("failed to bind flag %q: %v", flagName, err))
		}
	}

	// Add all commands
	cmd.AddCommand(
		newInitCmd(),
		newLoginCmd(),
		newPullCmd(),
		newPushCmd(),
		newListCmd(),
		newExportCmd(),
		newAccountCmd(), // New account management
		newLogoutCmd(),  // Log out (revoke token + remove account)
		newOrgCmd(),     // Updated org management
		newStatusCmd(),  // New status command
		newRefreshCmd(),
		newUpdateCmd(),
		newVersionCmd(),
		newTreeCmd(),        // New tree command
		newExploreCmd(),     // New explore command
		newPathCmd(),        // New path command
		newAPIKeysCmd(),     // API key management
		newAuthCmd(),        // Auth info and management
		newProjectCmd(),     // Project create/update/delete
		newTargetCmd(),      // Target create/update/delete
		newEnvironmentCmd(), // Environment create/update/delete
		newSecretCmd(),      // Secret delete-level + version history
		newKeyCmd(),         // Encryption key history/management
		newCompletionCmd(),  // Shell completion support
	)

	mapAPIErrors(cmd)

	return cmd
}

// mapAPIErrors routes every command's error through HandleAPIError, so an API
// failure reads the same whichever command hit it.
func mapAPIErrors(c *cobra.Command) {
	for _, sub := range c.Commands() {
		if run := sub.RunE; run != nil {
			sub.RunE = func(cmd *cobra.Command, args []string) error {
				return HandleAPIError(run(cmd, args))
			}
		}
		mapAPIErrors(sub)
	}
}

// Execute runs the root command
func Execute() error {
	executedCmd, err := rootCmd.ExecuteC()

	if telemetryClient != nil {
		// executedCmd can be nil if cobra fails at root flag parsing before
		// dispatching to a subcommand. commandStart can be zero if
		// PersistentPreRun never fired (same path).
		if telemetryClient.IsEnabled() && executedCmd != nil && !commandStart.IsZero() {
			telemetryClient.TrackCommand(executedCmd.CommandPath(), time.Since(commandStart), err == nil)
		}
		telemetryClient.Close()
	}

	return err
}

//nolint:gochecknoinits // cobra root command registration is idiomatic in init
func init() {
	cobra.OnInitialize(initConfig)

	// Initialize the root command
	rootCmd = NewRootCommand()
}

// initConfig reads in config file and ENV variables
func initConfig() {
	if cfgFile != "" {
		// Use config file from the flag
		viper.SetConfigFile(cfgFile)
	} else {
		// Find home directory
		home, err := os.UserHomeDir()
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}

		// Search config in home directory
		configPath := filepath.Join(home, ".dotenv")
		viper.AddConfigPath(configPath)
		viper.SetConfigType("yaml")
		viper.SetConfigName("config")

		// Create config directory if it doesn't exist
		if err := os.MkdirAll(configPath, 0700); err != nil {
			fmt.Fprintf(os.Stderr, "Error creating config directory: %v\n", err)
		}
	}

	// Set environment variable prefix
	viper.SetEnvPrefix("DOTENV")
	viper.AutomaticEnv()

	// Read config file
	if err := viper.ReadInConfig(); err != nil {
		// Config file not found is not an error for most commands
		if _, ok := err.(viper.ConfigFileNotFoundError); !ok {
			fmt.Fprintf(os.Stderr, "Error reading config: %v\n", err)
		}
	}
}

// initTelemetry initializes the telemetry client based on configuration
func initTelemetry() {
	// Load config to check telemetry settings
	configPath, err := config.ConfigPath()
	if err != nil {
		return
	}

	loader := config.NewLoader(configPath)
	if !loader.Exists() {
		return
	}

	cfg, err := loader.Load()
	if err != nil {
		return
	}

	// Check if telemetry is enabled
	if !cfg.TelemetryEnabled {
		return
	}

	// Get API URL
	apiURL := constants.DefaultAPIURL
	if cfg.CurrentAccount != "" {
		if acct, ok := cfg.Accounts[cfg.CurrentAccount]; ok && acct.APIURL != "" {
			apiURL = acct.APIURL
		}
	}

	// Get analytics ID from preferences. The server requires a UUID
	// anonymous_id, so (re)generate when missing or in the legacy non-UUID
	// format ("cli_<ts>") — otherwise telemetry would fail validation forever.
	analyticsID := cfg.Preferences.AnalyticsID
	if _, err := uuid.Parse(analyticsID); err != nil {
		analyticsID = generateAnalyticsID()
		// Persisting is non-fatal but surfaced, so a misconfigured config dir
		// doesn't silently disable analytics ID persistence across runs.
		if err := loader.Update(func(c *config.Config) error {
			if _, parseErr := uuid.Parse(c.Preferences.AnalyticsID); parseErr == nil {
				analyticsID = c.Preferences.AnalyticsID
				return nil
			}
			c.Preferences.AnalyticsID = analyticsID
			return nil
		}); err != nil {
			ui.PrintWarningf("failed to persist analytics ID: %v", err)
		}
	}

	// Build the telemetry SDK client: HMAC-sign with the build-embedded secret,
	// and attach the current account's token when logged in so the server can
	// mark the row verified. Anonymous installs still report — just unverified.
	opts := client.Options{
		BaseURL:            apiURL,
		InsecureSkipVerify: config.ShouldSkipTLSVerify(),
		TelemetrySecret:    build.TelemetrySecret(),
	}
	if cfg.CurrentAccount != "" {
		if acct, ok := cfg.Accounts[cfg.CurrentAccount]; ok {
			if acct.IsAPIKey() {
				opts.APIKey = acct.GetToken()
			} else {
				opts.BearerToken = acct.GetToken()
			}
		}
	}
	sdkClient := client.NewFactory(apiURL).NewClient(opts)

	// Create telemetry client
	telemetryClient = telemetry.NewClient(sdkClient, analyticsID)
	telemetryClient.SetEnabled(true)
}

// generateAnalyticsID generates a new anonymous analytics ID. A random UUID
// keeps it anonymous (no host/user data) while satisfying the server's UUID
// contract for anonymous_id.
func generateAnalyticsID() string {
	return uuid.NewString()
}
