package cmd_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	dotenv "github.com/dotenvcloud/sdk-go"

	"github.com/dotenvcloud/cli/cmd"
	"github.com/dotenvcloud/cli/internal/config"
	"github.com/dotenvcloud/cli/test/helpers"
)

func TestSecretDiffResolvesTheCurrentKeyOnce(t *testing.T) {
	const keyStr = "diffclientkey"
	dataKey, err := dotenv.DeriveDataKey(keyStr, testKeyCheckSalt, testKeyCheckIterations)
	require.NoError(t, err)
	encrypt := func(plaintext string) string {
		ciphertext, encErr := dotenv.EncryptWithDataKey(plaintext, dataKey)
		require.NoError(t, encErr)
		return ciphertext
	}
	const fromVersion, toVersion = "v1", "v2"
	versions := map[string]string{fromVersion: encrypt("A=1\n"), toVersion: encrypt("A=2\n")}

	var keyReads atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if id, ok := strings.CutPrefix(r.URL.Path, "/api/v1/test-org/secrets/versions/"); ok {
			doc := jsonAPIDocument("secret_versions", map[string]any{"action": "update"})
			data, _ := doc[fieldData].(map[string]any)
			data["id"] = id
			data[fieldContent] = versions[id]
			data[fieldKey] = map[string]any{fieldVersion: "1", fieldManaged: managedClient, "is_active": true}
			_ = json.NewEncoder(w).Encode(doc)
			return
		}
		if r.URL.Path == testEncKeyPath {
			keyReads.Add(1)
			_ = json.NewEncoder(w).Encode(clientManagedKeyDocument())
			return
		}
		_ = json.NewEncoder(w).Encode(secretsDocument(true, encrypt("A=3\n")))
	}))
	t.Cleanup(server.Close)

	for name, args := range map[string][]string{
		"version against version": {fromVersion, toVersion},
		"version against current": {fromVersion},
	} {
		t.Run(name, func(t *testing.T) {
			keyReads.Store(0)
			tc := helpers.NewTestConfig(t)
			writePullTestConfig(t, tc, server.URL)
			t.Setenv(config.EnvClientKey, keyStr)

			rootCmd := cmd.NewRootCommand()
			rootCmd.SetArgs(append([]string{"secret", "diff", testProjectSlug}, append(args, "--show-values", flagConfig, tc.ConfigPath)...))
			var stdout, stderr bytes.Buffer
			rootCmd.SetOut(&stdout)
			rootCmd.SetErr(&stderr)

			require.NoError(t, rootCmd.Execute())
			require.Equal(t, 1, strings.Count(stderr.String(), "client key read from "+config.EnvClientKey), stderr.String())
			require.Contains(t, stdout.String(), "~ A: 1 -> ")
			require.Equal(t, int32(1), keyReads.Load())
		})
	}
}
