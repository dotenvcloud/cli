package cmd_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	dotenv "github.com/dotenvcloud/sdk-go"

	"github.com/dotenvcloud/cli/cmd"
	"github.com/dotenvcloud/cli/internal/config"
	"github.com/dotenvcloud/cli/test/helpers"
)

const (
	testEncKeyPath         = "/api/v1/test-org/test-project/encryption-key"
	testProjectSlug        = "test-project"
	testKeyCheckSalt       = "AAAAAAAAAAAAAAAAAAAAAA=="
	testKeyCheckIterations = 600000
	flagConfig             = "--config"
	flagDecrypt            = "--decrypt"
	pullCommand            = "pull"
	testContextName        = "test"
	testOrgSlug            = "test-org"
	fieldEncrypted         = "encrypted"
	fieldFormat            = "format"
	fieldContent           = "content"
	fieldVersion           = "version"
	fieldKey               = "key"
	managedClient          = "client"
	fieldManaged           = "managed"
	fieldData              = "data"
	fieldType              = "type"
	fieldAttributes        = "attributes"
	fieldSlug              = "slug"
	fieldName              = "name"
	fieldStatus            = "status"
	fieldDescription       = "description"
	fieldLevels            = "levels"
	fieldSource            = "source"
	levelProject           = "project"
	storedJSON             = "json"
)

func TestPullCommand(t *testing.T) {
	t.Skip("legacy — mock response shape predates hierarchy refactor; Wave 5 F-09 backfill")
}

func TestPullCommand_Formats(t *testing.T) {
	t.Skip("legacy — Wave 5 F-09 backfill")
}

func TestPullCommand_OutputFile(t *testing.T) {
	tc := helpers.NewTestConfig(t)
	outputFile := filepath.Join(tc.TempDir, ".env")

	// Create mock server — SecretsHierarchyResponse shape with one level.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(secretsDocument(false, "TEST_VAR=test-value\n"))
	}))
	defer server.Close()

	// Set up config
	writePullTestConfig(t, tc, server.URL)

	// Create command
	rootCmd := cmd.NewRootCommand()
	rootCmd.SetArgs([]string{pullCommand, testProjectSlug, "--output", outputFile, flagConfig, tc.ConfigPath})

	// Execute
	err := rootCmd.Execute()
	require.NoError(t, err)

	// Check file was created
	assert.FileExists(t, outputFile)

	// Check content
	content, err := os.ReadFile(outputFile)
	require.NoError(t, err)
	assert.Contains(t, string(content), "TEST_VAR=test-value")
}

func TestPullCommand_Encryption(t *testing.T) {
	tc := helpers.NewTestConfig(t)

	// The server returns the project key as a RAW STRING, and the level blob is
	// encrypted with that key string per the platform contract
	// (never hex/base64-decoded). A key without a salt is '0'-padded or
	// truncated to 32 bytes. Use a 64-char hex key like the real server generates.
	keyStr := "52c7e8f043e61267076c35827d6c4be454c70ecac00bf10e79a56d703e32e123"

	// Encrypt the full env content (server stores the level as one encrypted
	// blob, not per-key).
	encrypted, err := dotenv.EncryptWithStrictKey("ENCRYPTED_VAR=decrypted-value", []byte(keyStr))
	require.NoError(t, err)

	// Create mock server
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == testEncKeyPath {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(encryptionKeyDocument(map[string]any{
				fieldKey:     keyStr,
				fieldVersion: 1,
			}))
		} else {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(secretsDocument(true, encrypted))
		}
	}))
	defer server.Close()

	// Set up config
	writePullTestConfig(t, tc, server.URL)

	// Create command
	rootCmd := cmd.NewRootCommand()
	rootCmd.SetArgs([]string{pullCommand, testProjectSlug, flagDecrypt, flagConfig, tc.ConfigPath})

	// Capture output
	var stdout bytes.Buffer
	rootCmd.SetOut(&stdout)

	// Execute
	err = rootCmd.Execute()
	require.NoError(t, err)

	// Check decrypted value appears
	assert.Contains(t, stdout.String(), "ENCRYPTED_VAR=decrypted-value")
}

func TestPullCommand_ClientKeyFile(t *testing.T) {
	tc := helpers.NewTestConfig(t)

	// The --client-key file holds the passphrase. Client-managed secrets are
	// encrypted under the PBKDF2-derived AES key (salt + iterations from the
	// descriptor served below), which is exactly what pull derives to decrypt.
	keyStr := "myliteralclientkey"
	derivedKey, err := dotenv.DeriveDataKey(keyStr, testKeyCheckSalt, testKeyCheckIterations)
	require.NoError(t, err)
	encrypted, err := dotenv.EncryptWithDataKey("LITERAL_VAR=ok", derivedKey)
	require.NoError(t, err)

	server := clientManagedProjectServer(t, encrypted)
	writePullTestConfig(t, tc, server.URL)

	rootCmd := cmd.NewRootCommand()
	keyFile := filepath.Join(t.TempDir(), "project.key")
	require.NoError(t, os.WriteFile(keyFile, []byte(keyStr+"\n"), 0o600))
	rootCmd.SetArgs([]string{pullCommand, testProjectSlug, flagDecrypt, flagClientKey, keyFile, flagConfig, tc.ConfigPath})

	var stdout bytes.Buffer
	rootCmd.SetOut(&stdout)

	err = rootCmd.Execute()
	require.NoError(t, err)

	assert.Contains(t, stdout.String(), "LITERAL_VAR=ok")
}

func TestPullCommand_ClientKeyLiteralValueIsRejected(t *testing.T) {
	tc := helpers.NewTestConfig(t)
	const literalKey = "myliteralclientkey"
	server := clientManagedProjectServer(t, "unused")
	writePullTestConfig(t, tc, server.URL)

	rootCmd := cmd.NewRootCommand()
	rootCmd.SetArgs([]string{pullCommand, testProjectSlug, flagDecrypt, flagClientKey, literalKey, flagConfig, tc.ConfigPath})
	var stdout bytes.Buffer
	rootCmd.SetOut(&stdout)

	err := rootCmd.Execute()

	require.Error(t, err)
	assert.Contains(t, err.Error(), "--client-key takes a path to a key file")
	assert.NotContains(t, err.Error()+stdout.String(), literalKey)
}

const flagClientKey = "--client-key"

// clientManagedProjectServer serves a client-managed project: the key
// descriptor carries only the proof params, never a key, and the secrets
// response carries content.
func clientManagedProjectServer(t *testing.T, content string) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == testEncKeyPath {
			_ = json.NewEncoder(w).Encode(clientManagedKeyDocument())
			return
		}
		_ = json.NewEncoder(w).Encode(secretsDocument(true, content))
	}))
	t.Cleanup(server.Close)
	return server
}

func clientManagedKeyDocument() map[string]any {
	return encryptionKeyDocument(map[string]any{
		fieldManaged:           managedClient,
		fieldVersion:           1,
		"key_check_salt":       testKeyCheckSalt,
		"key_check_iterations": testKeyCheckIterations,
	})
}

func writePullTestConfig(t *testing.T, tc *helpers.TestConfig, apiURL string) {
	t.Helper()
	tc.LoginWithAPIKey(t, testContextName, apiURL, tc.APIKey, &config.OrgInfo{ULID: testOrgSlug, Name: testOrgSlug})
}

func jsonAPIDocument(resourceType string, attributes map[string]any) map[string]any {
	return map[string]any{
		fieldData: map[string]any{
			fieldType:       resourceType,
			fieldAttributes: attributes,
		},
	}
}

func secretsDocument(encrypted bool, content string) map[string]any {
	return jsonAPIDocument("secrets", map[string]any{
		fieldEncrypted: encrypted,
		fieldFormat:    "env",
		fieldLevels: map[string]any{
			levelProject: map[string]any{
				fieldEncrypted: encrypted,
				fieldContent:   content,
				fieldSource:    testProjectSlug,
			},
		},
	})
}

func encryptionKeyDocument(key map[string]any) map[string]any {
	content, _ := json.Marshal(map[string]any{fieldKey: key})
	return jsonAPIDocument("encryption_keys", map[string]any{
		fieldContent: string(content),
		fieldFormat:  storedJSON,
	})
}
