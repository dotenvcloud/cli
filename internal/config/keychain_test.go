package config

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/zalando/go-keyring"
	"gopkg.in/yaml.v3"

	"github.com/dotenvcloud/cli/internal/ui"
)

const (
	devKey         = "dotenv_dev_fixture"
	prodKey        = "dotenv_prod_fixture"
	accessFixture  = "access-fixture"
	refreshFixture = "refresh-fixture"

	newAccessFixture  = "new-access"
	newRefreshFixture = "new-refresh"
)

func TestMain(m *testing.M) {
	keyring.MockInit()
	os.Exit(m.Run())
}

func freshKeychain(t *testing.T) {
	t.Helper()
	keyring.MockInit()
	keychain = newKeychainStore(osKeychain{})
	warnedUnreadable = sync.Map{}
}

func unavailableKeychain(t *testing.T) {
	t.Helper()
	keyring.MockInitWithError(errors.New("no keychain available"))
	keychain = newKeychainStore(osKeychain{})
	t.Cleanup(func() { freshKeychain(t) })
}

func newTestManager(t *testing.T) (am *AccountManager, path string) {
	t.Helper()
	path = filepath.Join(t.TempDir(), "config.yaml")
	am, err := NewAccountManager(path)
	require.NoError(t, err)
	return am, path
}

func storedAccount(t *testing.T, path, name string) Account {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	var stored Config
	require.NoError(t, yaml.Unmarshal(data, &stored))
	account, ok := stored.Accounts[name]
	require.True(t, ok, "account %s not in the file", name)
	return account
}

func keychainValue(t *testing.T, id, field string) (string, error) {
	t.Helper()
	return keyring.Get(keychainService, keychainEntry(id, field))
}

func reload(t *testing.T, path string) *AccountManager {
	t.Helper()
	keychain = newKeychainStore(osKeychain{})
	am, err := NewAccountManager(path)
	require.NoError(t, err)
	return am
}

func captureStderr(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	old := ui.Stderr
	ui.Stderr = &buf
	t.Cleanup(func() { ui.Stderr = old })
	return &buf
}

func TestSaveStoresAPIKeyInTheKeychain(t *testing.T) {
	freshKeychain(t)
	am, path := newTestManager(t)

	require.NoError(t, am.CreateWithAPIKey(devAccount, updateTestAPIURL, devKey, &OrgInfo{ULID: updateTestOrg}))

	stored := storedAccount(t, path, devAccount)
	assert.Empty(t, stored.Auth.APIKey)
	require.NotEmpty(t, stored.Auth.KeychainID)
	value, err := keychainValue(t, stored.Auth.KeychainID, "api_key")
	require.NoError(t, err)
	assert.Equal(t, devKey, value)
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.NotContains(t, string(data), devKey)

	account, err := reload(t, path).Get(devAccount)
	require.NoError(t, err)
	assert.Equal(t, devKey, account.Auth.APIKey)
}

func TestSaveStoresOAuthTokensInTheKeychain(t *testing.T) {
	freshKeychain(t)
	am, path := newTestManager(t)

	require.NoError(t, am.CreateWithOAuth(devAccount, updateTestAPIURL,
		TokenResponse{AccessToken: accessFixture, RefreshToken: refreshFixture, TokenType: "Bearer", ExpiresIn: 3600},
		[]OrgInfo{{ULID: updateTestOrg}}, updateTestOrg))

	stored := storedAccount(t, path, devAccount)
	assert.Empty(t, stored.Auth.AccessToken)
	assert.Empty(t, stored.Auth.RefreshToken)
	assert.Equal(t, "Bearer", stored.Auth.TokenType)
	access, err := keychainValue(t, stored.Auth.KeychainID, "access_token")
	require.NoError(t, err)
	assert.Equal(t, accessFixture, access)

	account, err := reload(t, path).Get(devAccount)
	require.NoError(t, err)
	assert.Equal(t, accessFixture, account.Auth.AccessToken)
	assert.Equal(t, refreshFixture, account.Auth.RefreshToken)
}

func TestSaveFallsBackToAnOwnerOnlyFileWithoutAKeychain(t *testing.T) {
	unavailableKeychain(t)
	am, path := newTestManager(t)

	require.NoError(t, am.CreateWithAPIKey(devAccount, updateTestAPIURL, devKey, &OrgInfo{ULID: updateTestOrg}))

	stored := storedAccount(t, path, devAccount)
	assert.Empty(t, stored.Auth.KeychainID)
	assert.NotEmpty(t, stored.Auth.APIKey)
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.NotContains(t, string(data), devKey)
	if runtime.GOOS != "windows" {
		info, statErr := os.Stat(path)
		require.NoError(t, statErr)
		assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
	}

	account, err := reload(t, path).Get(devAccount)
	require.NoError(t, err)
	assert.Equal(t, devKey, account.Auth.APIKey)
}

func TestNoKeychainSettingKeepsCredentialsInTheFile(t *testing.T) {
	freshKeychain(t)
	t.Setenv(EnvNoKeychain, "true")
	am, path := newTestManager(t)

	require.NoError(t, am.CreateWithAPIKey(devAccount, updateTestAPIURL, devKey, &OrgInfo{ULID: updateTestOrg}))

	assert.Empty(t, storedAccount(t, path, devAccount).Auth.KeychainID)
	users, err := keyring.ListUsers(keychainService)
	require.NoError(t, err)
	assert.Empty(t, users)
}

func TestTokenInTheFileMovesToTheKeychainOnTheNextSave(t *testing.T) {
	unavailableKeychain(t)
	am, path := newTestManager(t)
	require.NoError(t, am.CreateWithAPIKey(devAccount, updateTestAPIURL, devKey, &OrgInfo{ULID: updateTestOrg}))
	require.NotEmpty(t, storedAccount(t, path, devAccount).Auth.APIKey)

	freshKeychain(t)
	am = reload(t, path)
	account, err := am.Get(devAccount)
	require.NoError(t, err)
	assert.Equal(t, devKey, account.Auth.APIKey)

	require.NoError(t, am.Use(devAccount))

	stored := storedAccount(t, path, devAccount)
	assert.Empty(t, stored.Auth.APIKey)
	value, err := keychainValue(t, stored.Auth.KeychainID, "api_key")
	require.NoError(t, err)
	assert.Equal(t, devKey, value)
}

func TestRemoveDeletesTheKeychainEntries(t *testing.T) {
	freshKeychain(t)
	am, path := newTestManager(t)
	require.NoError(t, am.CreateWithAPIKey(devAccount, updateTestAPIURL, devKey, &OrgInfo{ULID: updateTestOrg}))
	require.NoError(t, am.CreateWithAPIKey(prodAccount, updateTestAPIURL, prodKey, &OrgInfo{ULID: updateTestOtherOrg}))
	devID := storedAccount(t, path, devAccount).Auth.KeychainID
	prodID := storedAccount(t, path, prodAccount).Auth.KeychainID

	require.NoError(t, am.Remove(devAccount))

	_, err := keychainValue(t, devID, "api_key")
	require.ErrorIs(t, err, keyring.ErrNotFound)
	value, err := keychainValue(t, prodID, "api_key")
	require.NoError(t, err)
	assert.Equal(t, prodKey, value)
}

func TestReplacingTheConfigDeletesTheKeychainEntries(t *testing.T) {
	freshKeychain(t)
	am, path := newTestManager(t)
	require.NoError(t, am.CreateWithAPIKey(devAccount, updateTestAPIURL, devKey, &OrgInfo{ULID: updateTestOrg}))
	id := storedAccount(t, path, devAccount).Auth.KeychainID

	require.NoError(t, NewLoader(path).Save(DefaultConfig()))

	_, err := keychainValue(t, id, "api_key")
	require.ErrorIs(t, err, keyring.ErrNotFound)
}

func TestRenameKeepsTheCredentials(t *testing.T) {
	freshKeychain(t)
	am, path := newTestManager(t)
	require.NoError(t, am.CreateWithAPIKey(devAccount, updateTestAPIURL, devKey, &OrgInfo{ULID: updateTestOrg}))

	require.NoError(t, am.Rename(devAccount, "development"))

	account, err := reload(t, path).Get("development")
	require.NoError(t, err)
	assert.Equal(t, devKey, account.Auth.APIKey)
}

func TestAccountWithUnreadableCredentialsIsSkipped(t *testing.T) {
	freshKeychain(t)
	am, path := newTestManager(t)
	require.NoError(t, am.CreateWithAPIKey(devAccount, updateTestAPIURL, devKey, &OrgInfo{ULID: updateTestOrg}))
	require.NoError(t, am.CreateWithAPIKey(prodAccount, updateTestAPIURL, prodKey, &OrgInfo{ULID: updateTestOtherOrg}))
	require.NoError(t, am.Use(devAccount))
	devStored := storedAccount(t, path, devAccount)
	require.NoError(t, keyring.Delete(keychainService, keychainEntry(devStored.Auth.KeychainID, "api_key")))
	stderr := captureStderr(t)

	am = reload(t, path)
	reload(t, path)

	prod, err := am.Get(prodAccount)
	require.NoError(t, err)
	assert.Equal(t, prodKey, prod.Auth.APIKey)
	assert.False(t, prod.CredentialsUnreadable())
	dev, err := am.Get(devAccount)
	require.NoError(t, err)
	assert.True(t, dev.CredentialsUnreadable())
	assert.Empty(t, dev.GetToken())
	assert.Equal(t, 1, bytes.Count(stderr.Bytes(), []byte(devAccount)))
	assert.Contains(t, stderr.String(), "log in again")

	require.NoError(t, am.Use(prodAccount))
	assert.Equal(t, devStored.Auth, storedAccount(t, path, devAccount).Auth)
}

func TestLoginAgainReplacesAnAPIKeyAccountWithUnreadableCredentials(t *testing.T) {
	freshKeychain(t)
	am, path := newTestManager(t)
	require.NoError(t, am.CreateWithAPIKey(devAccount, updateTestAPIURL, devKey, &OrgInfo{ULID: updateTestOrg}))
	require.NoError(t, keyring.Delete(keychainService, keychainEntry(storedAccount(t, path, devAccount).Auth.KeychainID, "api_key")))
	_ = captureStderr(t)
	am = reload(t, path)

	require.NoError(t, am.CreateWithAPIKey(devAccount, updateTestAPIURL, "dotenv_new_fixture", &OrgInfo{ULID: updateTestOrg}))

	account, err := reload(t, path).Get(devAccount)
	require.NoError(t, err)
	assert.False(t, account.CredentialsUnreadable())
	assert.Equal(t, "dotenv_new_fixture", account.Auth.APIKey)
	assert.Error(t, am.CreateWithAPIKey(devAccount, updateTestAPIURL, devKey, &OrgInfo{ULID: updateTestOrg}))
}

func TestOAuthLoginAgainReplacesUnreadableTokens(t *testing.T) {
	freshKeychain(t)
	am, path := newTestManager(t)
	require.NoError(t, am.CreateWithOAuth(devAccount, updateTestAPIURL,
		TokenResponse{AccessToken: accessFixture, RefreshToken: refreshFixture, ExpiresIn: 3600},
		[]OrgInfo{{ULID: updateTestOrg}}, updateTestOrg))
	require.NoError(t, keyring.DeleteAll(keychainService))
	_ = captureStderr(t)
	am = reload(t, path)
	account, err := am.Get(devAccount)
	require.NoError(t, err)
	require.True(t, account.CredentialsUnreadable())

	refreshed := TokenResponse{AccessToken: newAccessFixture, RefreshToken: newRefreshFixture, ExpiresIn: 3600}
	require.NoError(t, am.RefreshToken(devAccount, refreshed))

	account, err = reload(t, path).Get(devAccount)
	require.NoError(t, err)
	assert.False(t, account.CredentialsUnreadable())
	assert.Equal(t, newAccessFixture, account.Auth.AccessToken)
}

type countingKeychain struct {
	mu    sync.Mutex
	calls []string
	store map[string]string
}

func (c *countingKeychain) record(call string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls = append(c.calls, call)
}

func (c *countingKeychain) Get(_, user string) (string, error) {
	c.record("get " + user)
	if v, ok := c.store[user]; ok {
		return v, nil
	}
	return "", keyring.ErrNotFound
}

func (c *countingKeychain) Set(_, user, password string) error {
	c.record("set " + user)
	c.store[user] = password
	return nil
}

func (c *countingKeychain) Delete(_, user string) error {
	c.record("delete " + user)
	if _, ok := c.store[user]; !ok {
		return keyring.ErrNotFound
	}
	delete(c.store, user)
	return nil
}

func (c *countingKeychain) take() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	calls := c.calls
	c.calls = nil
	return calls
}

func useBackend(t *testing.T, backend keychainBackend) {
	t.Helper()
	keychain = newKeychainStore(backend)
	warnedUnreadable = sync.Map{}
	t.Cleanup(func() { freshKeychain(t) })
}

func TestKeychainIsCalledOnlyForTheAccountsCredentialsAndOncePerProcess(t *testing.T) {
	backend := &countingKeychain{store: map[string]string{}}
	useBackend(t, backend)
	am, path := newTestManager(t)
	require.NoError(t, am.CreateWithAPIKey(devAccount, updateTestAPIURL, devKey, &OrgInfo{ULID: updateTestOrg}))
	id := storedAccount(t, path, devAccount).Auth.KeychainID
	assert.Equal(t, []string{"set " + keychainEntry(id, "api_key")}, backend.take())

	keychain = newKeychainStore(backend)
	am, err := NewAccountManager(path)
	require.NoError(t, err)
	_, err = NewAccountManager(path)
	require.NoError(t, err)
	require.NoError(t, am.Use(devAccount))

	assert.Equal(t, []string{"get " + keychainEntry(id, "api_key")}, backend.take())
}

func TestTokenRefreshKeepsTheKeychainEntries(t *testing.T) {
	backend := &countingKeychain{store: map[string]string{}}
	useBackend(t, backend)
	am, path := newTestManager(t)
	require.NoError(t, am.CreateWithOAuth(devAccount, updateTestAPIURL,
		TokenResponse{AccessToken: accessFixture, RefreshToken: refreshFixture, ExpiresIn: 3600},
		[]OrgInfo{{ULID: updateTestOrg}}, updateTestOrg))
	id := storedAccount(t, path, devAccount).Auth.KeychainID
	backend.take()

	refreshed := TokenResponse{AccessToken: newAccessFixture, RefreshToken: newRefreshFixture, ExpiresIn: 3600}
	require.NoError(t, am.RefreshToken(devAccount, refreshed))

	assert.Equal(t, id, storedAccount(t, path, devAccount).Auth.KeychainID)
	assert.ElementsMatch(t, []string{"set " + keychainEntry(id, "access_token"), "set " + keychainEntry(id, "refresh_token")}, backend.take())
	assert.Equal(t, newAccessFixture, backend.store[keychainEntry(id, "access_token")])
}

type blockingKeychain struct{ release chan struct{} }

func (b blockingKeychain) Get(_, _ string) (string, error) {
	<-b.release
	return "", keyring.ErrNotFound
}
func (b blockingKeychain) Set(_, _, _ string) error { <-b.release; return nil }
func (b blockingKeychain) Delete(_, _ string) error { <-b.release; return nil }

func TestKeychainThatDoesNotRespondIsTreatedAsUnavailable(t *testing.T) {
	backend := blockingKeychain{release: make(chan struct{})}
	t.Cleanup(func() { close(backend.release) })
	useBackend(t, backend)
	oldTimeout := keychainTimeout
	keychainTimeout = 50 * time.Millisecond
	t.Cleanup(func() { keychainTimeout = oldTimeout })
	am, path := newTestManager(t)

	require.NoError(t, am.CreateWithAPIKey(devAccount, updateTestAPIURL, devKey, &OrgInfo{ULID: updateTestOrg}))

	stored := storedAccount(t, path, devAccount)
	assert.Empty(t, stored.Auth.KeychainID)
	assert.NotEmpty(t, stored.Auth.APIKey)
	account, err := am.Get(devAccount)
	require.NoError(t, err)
	assert.Equal(t, devKey, account.Auth.APIKey)
}

func TestNoKeychainSettingMovesKeychainCredentialsBackToTheFile(t *testing.T) {
	freshKeychain(t)
	am, path := newTestManager(t)
	require.NoError(t, am.CreateWithAPIKey(devAccount, updateTestAPIURL, devKey, &OrgInfo{ULID: updateTestOrg}))
	id := storedAccount(t, path, devAccount).Auth.KeychainID
	t.Setenv(EnvNoKeychain, "true")

	am = reload(t, path)
	account, err := am.Get(devAccount)
	require.NoError(t, err)
	assert.Equal(t, devKey, account.Auth.APIKey)
	require.NoError(t, am.Use(devAccount))

	stored := storedAccount(t, path, devAccount)
	assert.Empty(t, stored.Auth.KeychainID)
	assert.NotEmpty(t, stored.Auth.APIKey)
	_, err = keychainValue(t, id, "api_key")
	require.ErrorIs(t, err, keyring.ErrNotFound)
	account, err = reload(t, path).Get(devAccount)
	require.NoError(t, err)
	assert.Equal(t, devKey, account.Auth.APIKey)
}
