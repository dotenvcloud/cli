package cmd_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/dotenvcloud/cli/cmd"
	"github.com/dotenvcloud/cli/test/helpers"
)

func TestListOrganizationFlagScopesTheRequest(t *testing.T) {
	const otherOrg = "01OTHERORGANIZATION0000000"
	for name, args := range map[string][]string{
		"projects": {cmdList, argProjects},
		"all":      {cmdList, argAll},
	} {
		t.Run(name, func(t *testing.T) {
			var paths []string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				paths = append(paths, r.URL.Path)
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]any{fieldData: []any{}})
			}))
			t.Cleanup(server.Close)
			tc := helpers.NewTestConfig(t)
			writePullTestConfig(t, tc, server.URL)

			rootCmd := cmd.NewRootCommand()
			rootCmd.SetArgs(append(args, "--organization", otherOrg, flagConfig, tc.ConfigPath))
			var stdout, stderr bytes.Buffer
			rootCmd.SetOut(&stdout)
			rootCmd.SetErr(&stderr)

			require.NoError(t, rootCmd.Execute())
			require.Equal(t, []string{"/api/v1/" + otherOrg + "/" + argProjects}, paths)
			require.Contains(t, stderr.String(), "Organization: "+otherOrg)
		})
	}
}
