package config

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"

	"github.com/dotenvcloud/cli/internal/constants"
)

const storedFixture = "dotenv_dev_fixture"

func saveAPIKeyAccount(t *testing.T) string {
	t.Helper()
	t.Setenv(EnvNoKeychain, "true")
	path := filepath.Join(t.TempDir(), "config.yaml")
	cfg := DefaultConfig()
	require.NoError(t, cfg.AddAccount(devAccount, &Account{
		AuthType:     constants.AuthTypeAPIKey,
		APIURL:       updateTestAPIURL,
		Organization: &OrgInfo{ULID: updateTestOrg},
		Auth:         AuthData{APIKey: storedFixture},
	}))
	require.NoError(t, NewLoader(path).Save(cfg))
	return path
}

func rewriteStoredAccount(t *testing.T, path string, change func(*Account)) {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	var stored Config
	require.NoError(t, yaml.Unmarshal(data, &stored))
	account := stored.Accounts[devAccount]
	change(&account)
	stored.Accounts[devAccount] = account
	data, err = yaml.Marshal(&stored)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, data, 0o600))
}

func TestSaveEncryptsAPIKeyAndLoadDecryptsIt(t *testing.T) {
	path := saveAPIKeyAccount(t)

	data, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.NotContains(t, string(data), storedFixture)

	cfg, err := NewLoader(path).Load()
	require.NoError(t, err)
	assert.Equal(t, storedFixture, cfg.Accounts[devAccount].Auth.APIKey)
}

func TestLoadSkipsAnAccountWhoseStoredAPIKeyCannotBeDecrypted(t *testing.T) {
	freshKeychain(t)
	path := saveAPIKeyAccount(t)
	rewriteStoredAccount(t, path, func(a *Account) { a.Auth.APIKey = base64.StdEncoding.EncodeToString([]byte("not a ciphertext")) })
	stderr := captureStderr(t)

	cfg, err := NewLoader(path).Load()

	require.NoError(t, err)
	account := cfg.Accounts[devAccount]
	assert.True(t, account.CredentialsUnreadable())
	assert.Contains(t, stderr.String(), devAccount)
}

func TestLoadSkipsAnAPIKeyAccountWhenHomeChanges(t *testing.T) {
	freshKeychain(t)
	path := saveAPIKeyAccount(t)
	t.Setenv("HOME", t.TempDir())
	_ = captureStderr(t)

	cfg, err := NewLoader(path).Load()

	require.NoError(t, err)
	account := cfg.Accounts[devAccount]
	assert.True(t, account.CredentialsUnreadable())
}

func TestLoadKeepsOAuthTokensThatCannotBeDecrypted(t *testing.T) {
	t.Setenv(EnvNoKeychain, "true")
	path := filepath.Join(t.TempDir(), "config.yaml")
	cfg := DefaultConfig()
	require.NoError(t, cfg.AddAccount(devAccount, &Account{
		AuthType:      constants.AuthTypeOAuth,
		APIURL:        updateTestAPIURL,
		Organizations: []OrgInfo{{ULID: updateTestOrg}},
		Auth:          AuthData{AccessToken: accessFixture, RefreshToken: refreshFixture},
	}))
	require.NoError(t, NewLoader(path).Save(cfg))
	rewriteStoredAccount(t, path, func(a *Account) {
		a.Auth.AccessToken = "plain-access"
		a.Auth.RefreshToken = "plain-refresh"
	})

	loaded, err := NewLoader(path).Load()

	require.NoError(t, err)
	assert.Equal(t, "plain-access", loaded.Accounts[devAccount].Auth.AccessToken)
	assert.Equal(t, "plain-refresh", loaded.Accounts[devAccount].Auth.RefreshToken)
}
