package cmd

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AlecAivazis/survey/v2"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/require"

	dotenv "github.com/dotenvcloud/sdk-go"
)

func stubExplorePrompts(t *testing.T, answer string) {
	t.Helper()
	origInput, origHelp := exploreInput, exploreInputWithHelp
	t.Cleanup(func() { exploreInput, exploreInputWithHelp = origInput, origHelp })
	exploreInput = func(string, string, survey.Validator) (string, error) { return answer, nil }
	exploreInputWithHelp = func(string, string, string, survey.Validator) (string, error) { return answer, nil }
}

func stubAPIClient(t *testing.T, client *dotenv.Client, err error) {
	t.Helper()
	orig := apiClientFactory
	t.Cleanup(func() { apiClientFactory = orig })
	apiClientFactory = func(bool) (*dotenv.Client, error) { return client, err }
}

func TestExplorePushStoresTheFileAtTheSelectedPath(t *testing.T) {
	file := filepath.Join(t.TempDir(), ".env")
	require.NoError(t, os.WriteFile(file, []byte("A=1\n"), 0o600))
	stubExplorePrompts(t, file)
	_ = captureUI(t)

	var stored map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/secrets/store"):
			require.NoError(t, json.NewDecoder(r.Body).Decode(&stored))
			_, _ = w.Write([]byte(`{}`))
		case strings.HasSuffix(r.URL.Path, "/encryption-key"):
			_ = json.NewEncoder(w).Encode(encryptionKeyDoc(encKeyObject(false, "serverkey")))
		case strings.HasSuffix(r.URL.Path, "/secrets"):
			_ = json.NewEncoder(w).Encode(apiDoc("secret_levels", map[string]any{}))
		default:
			_ = json.NewEncoder(w).Encode(apiDoc(resourceProjects, dotenv.Project{Slug: testProjectSlug}))
		}
	}))
	t.Cleanup(srv.Close)
	stubAPIClient(t, dotenv.NewClient(dotenv.WithBaseURL(srv.URL), dotenv.WithAPIKey("k"), dotenv.WithOrganization("test-org")), nil)

	c := &cobra.Command{}
	c.SetContext(t.Context())
	done, err := handleExplorePush(c, testProjectSlug+"/prod")
	require.NoError(t, err)
	require.True(t, done)
	require.Equal(t, testProjectSlug, stored["project"])
	require.Equal(t, "prod", stored["target"])
}
