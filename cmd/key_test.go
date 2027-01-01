package cmd_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/dotenvcloud/cli/cmd"
	"github.com/dotenvcloud/cli/internal/config"
	"github.com/dotenvcloud/cli/test/helpers"
)

func TestKeyReencryptHistoryReadsTheKeyOnce(t *testing.T) {
	var keyReads atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case testEncKeyPath:
			keyReads.Add(1)
			_ = json.NewEncoder(w).Encode(clientManagedKeyDocument())
		case testEncKeyPath + "/history":
			_ = json.NewEncoder(w).Encode(map[string]any{fieldData: []any{}})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{fieldData: []any{}, "meta": map[string]any{"remaining": 0}})
		}
	}))
	t.Cleanup(server.Close)
	tc := helpers.NewTestConfig(t)
	writePullTestConfig(t, tc, server.URL)
	t.Setenv(config.EnvClientKey, "reencryptkey")

	rootCmd := cmd.NewRootCommand()
	rootCmd.SetArgs([]string{"key", "re-encrypt-history", testProjectSlug, flagConfig, tc.ConfigPath})
	var stderr bytes.Buffer
	rootCmd.SetErr(&stderr)

	require.NoError(t, rootCmd.Execute())
	require.Contains(t, stderr.String(), "History re-encryption complete (0 version(s) updated)")
	require.Equal(t, int32(1), keyReads.Load())
}
