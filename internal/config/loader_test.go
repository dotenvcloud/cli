package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

const legacyConfigWithPermissions = `current_context: production
contexts:
  production:
    name: production
    api_url: https://api.dotenv.cloud
    organization: acme-corp
    metadata:
      user_email: user@example.com
      organization_id: org_123
      permissions:
        - secrets:read
        - projects:read
`

func TestConfigWithPermissionsMetadataStillParses(t *testing.T) {
	var cfg Config
	require.NoError(t, yaml.Unmarshal([]byte(legacyConfigWithPermissions), &cfg))
	assert.True(t, cfg.HasLegacyConfig())
	assert.Equal(t, "org_123", cfg.Contexts["production"].Metadata.OrganizationID)
}

func TestLoadConfigWithPermissionsMetadataReportsLegacyFormat(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	require.NoError(t, os.WriteFile(path, []byte(legacyConfigWithPermissions), 0o600))

	_, err := NewLoader(path).Load()
	require.ErrorContains(t, err, "old configuration format detected")
	assert.NotContains(t, err.Error(), "failed to parse config")
}
