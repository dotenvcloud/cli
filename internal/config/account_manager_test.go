package config

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	devAccount  = "dev"
	prodAccount = "prod"
)

func TestAccountManagerWorkflowPersistsAcrossReloads(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "config.yaml")
	devOrg := &OrgInfo{ULID: "01ARZ3NDEKTSV4RRFFQ69G5FAV", Name: "Dev Org"}
	prodOrg := &OrgInfo{ULID: "01BX5ZZKBKACTAV9WEVGEMMVRZ", Name: "Prod Org"}

	am, err := NewAccountManager(configPath)
	require.NoError(t, err)
	require.NoError(t, am.CreateWithAPIKey(devAccount, "https://api.dotenv.test", "dotenv_dev_fixture", devOrg))
	require.NoError(t, am.CreateWithAPIKey(prodAccount, "https://api.dotenv.cloud", "dotenv_prod_fixture", prodOrg))
	require.NoError(t, am.Use(prodAccount))

	reloaded, err := NewAccountManager(configPath)
	require.NoError(t, err)
	current, err := reloaded.GetCurrent()
	require.NoError(t, err)
	assert.Equal(t, prodAccount, current.Name)
	assert.Equal(t, "https://api.dotenv.cloud", current.APIURL)
	require.NotNil(t, current.Organization)
	assert.Equal(t, prodOrg.ULID, current.Organization.ULID)
	assert.ElementsMatch(t, []string{devAccount, prodAccount}, reloaded.List())

	require.NoError(t, reloaded.Rename(devAccount, "development"))
	require.NoError(t, reloaded.Remove("development"))

	final, err := NewAccountManager(configPath)
	require.NoError(t, err)
	assert.Equal(t, []string{prodAccount}, final.List())
}
