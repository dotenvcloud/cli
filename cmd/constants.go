package cmd

// Output format constants shared across list / org / pull / push commands.
const (
	formatJSON  = "json"
	formatYAML  = "yaml"
	formatENV   = "env"
	formatTable = "table"
)

// Resource type constants used in error handling and CLI argument switches.
const (
	resourceOrganization  = "organization"
	resourceOrganizations = "organizations"
	resourceSecret        = "secret"
	resourceProject       = "project"
	resourceTarget        = "target"
	resourceEnvironment   = "environment"
	resourceProjects      = "projects"
	resourceTargets       = "targets"
	resourceEnvironments  = "environments"
	resourceAccounts      = "accounts"
	resourceAll           = "all"
)

// Display labels for hierarchy levels in tables and detail views.
const (
	levelLabelProject     = "Project"
	levelLabelTarget      = "Target"
	levelLabelEnvironment = "Environment"
)

// Subcommand names and texts shared by several commands.
const (
	subcommandList    = "list"
	subcommandCreate  = "create [name]"
	subcommandRefresh = "refresh"
	refreshShort      = "Refresh OAuth tokens for the current account"
	optionManualEntry = "Enter API key manually"
	aliasEnv          = "env"
)

// Persistent flag names bound to viper keys of the same name.
const (
	flagDebug = "debug"
	flagQuiet = "quiet"
)

// Shells supported by the completion command.
const (
	shellBash       = "bash"
	shellZsh        = "zsh"
	shellFish       = "fish"
	shellPowerShell = "powershell"
)

// Key custody modes: who holds the encryption key. Both modes encrypt with the
// same unified PBKDF2 data key; the difference is only where the key lives.
const (
	managedServer = "server"
	managedClient = "client"
)

// Key-rotation history policies (mirror the API's history_policy values):
// what happens to backup versions still under the old key when a key rotates.
const (
	policyKeep      = "keep"
	policyReencrypt = "re_encrypt"
)

// Platform identifiers used by update / explore commands.
const platformWindows = "windows"
