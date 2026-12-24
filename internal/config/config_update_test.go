package config

import (
	"fmt"
	"path/filepath"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dotenvcloud/cli/internal/constants"
)

const (
	updateTestAPIURL   = "https://api.dotenv.test"
	updateTestOrg      = "01ARZ3NDEKTSV4RRFFQ69G5FAV"
	updateTestOtherOrg = "01BX5ZZKBKACTAV9WEVGEMMVRZ"
)

func TestAccountManagersOpenedTogetherKeepEachOthersChanges(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "config.yaml")
	first, err := NewAccountManager(configPath)
	require.NoError(t, err)
	second, err := NewAccountManager(configPath)
	require.NoError(t, err)

	require.NoError(t, first.CreateWithAPIKey(devAccount, updateTestAPIURL, "dotenv_dev_fixture", &OrgInfo{ULID: updateTestOrg}))
	require.NoError(t, second.CreateWithAPIKey(prodAccount, updateTestAPIURL, "dotenv_prod_fixture", &OrgInfo{ULID: updateTestOtherOrg}))
	require.NoError(t, first.Use(devAccount))

	reloaded, err := NewAccountManager(configPath)
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{devAccount, prodAccount}, reloaded.List())
	current, err := reloaded.GetCurrent()
	require.NoError(t, err)
	assert.Equal(t, devAccount, current.Name)
}

func TestConcurrentUpdatesAreAllKept(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "config.yaml")
	loader := NewLoader(configPath)
	const writers = 20

	var wg sync.WaitGroup
	errs := make(chan error, writers)
	for i := range writers {
		wg.Go(func() {
			errs <- loader.Update(func(cfg *Config) error {
				name := fmt.Sprintf("account-%d", i)
				return cfg.AddAccount(name, &Account{
					AuthType:      constants.AuthTypeOAuth,
					APIURL:        updateTestAPIURL,
					Organizations: []OrgInfo{{ULID: updateTestOrg}},
				})
			})
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		require.NoError(t, err)
	}

	cfg, err := loader.Load()
	require.NoError(t, err)
	assert.Len(t, cfg.Accounts, writers)
}

func TestUpdateLeavesTheFileUntouchedWhenTheChangeFails(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "config.yaml")
	loader := NewLoader(configPath)
	require.NoError(t, loader.Save(DefaultConfig()))

	err := loader.Update(func(cfg *Config) error {
		cfg.TelemetryEnabled = !cfg.TelemetryEnabled
		return fmt.Errorf("refused")
	})

	require.EqualError(t, err, "refused")
	cfg, loadErr := loader.Load()
	require.NoError(t, loadErr)
	assert.Equal(t, DefaultConfig().TelemetryEnabled, cfg.TelemetryEnabled)
}
