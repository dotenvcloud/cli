package cmd_test

import (
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"

	"github.com/dotenvcloud/cli/cmd"
	"github.com/dotenvcloud/cli/internal/config"
	"github.com/dotenvcloud/cli/test/helpers"
)

func loginWithUnreadableKey(t *testing.T) *helpers.TestConfig {
	t.Helper()
	tc := helpers.NewTestConfig(t)
	tc.LoginWithAPIKey(t, testContextName, "https://api.dotenv.test", tc.APIKey, &config.OrgInfo{ULID: testOrgSlug, Name: testOrgSlug})

	data, err := os.ReadFile(tc.ConfigPath)
	require.NoError(t, err)
	var stored map[string]any
	require.NoError(t, yaml.Unmarshal(data, &stored))
	auth := stored["accounts"].(map[string]any)[testContextName].(map[string]any)["auth"].(map[string]any)
	auth["api_key"] = "bm90IGEgY2lwaGVydGV4dCBhdCBhbGw="
	data, err = yaml.Marshal(stored)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(tc.ConfigPath, data, 0o600))
	return tc
}

func TestCommandOnAnAccountWithUnreadableCredentialsAsksToLogInAgain(t *testing.T) {
	tc := loginWithUnreadableKey(t)

	rootCmd := cmd.NewRootCommand()
	rootCmd.SetArgs([]string{pullCommand, testProjectSlug, flagConfig, tc.ConfigPath})
	err := rootCmd.Execute()

	require.Error(t, err)
	assert.Contains(t, err.Error(), "log in again for that account")
}

func TestStatusShowsAnAccountWithUnreadableCredentials(t *testing.T) {
	tc := loginWithUnreadableKey(t)

	rootCmd := cmd.NewRootCommand()
	rootCmd.SetArgs([]string{"status", flagConfig, tc.ConfigPath})

	require.NoError(t, rootCmd.Execute())
}
