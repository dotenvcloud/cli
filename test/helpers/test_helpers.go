package helpers

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/dotenvcloud/cli/internal/config"
	"github.com/dotenvcloud/cli/internal/ui"
)

// TestConfig holds test configuration
type TestConfig struct {
	TempDir    string
	ConfigPath string
	Server     *httptest.Server
	APIKey     string
}

// RedirectUI swaps ui.Stdout / ui.Stderr to the supplied buffers for the
// lifetime of the test. Tests that assert on Print*-produced text need this
// because cobra's SetOut/SetErr only captures cobra's own writes.
func (tc *TestConfig) RedirectUI(t *testing.T, stdout, stderr *bytes.Buffer) {
	if stdout != nil {
		oldOut := ui.Stdout
		ui.Stdout = stdout
		t.Cleanup(func() { ui.Stdout = oldOut })
	}
	if stderr != nil {
		oldErr := ui.Stderr
		ui.Stderr = stderr
		t.Cleanup(func() { ui.Stderr = oldErr })
	}
}

// NewTestConfig creates a new test configuration.
//
// Sets DOTENV_CONFIG_DIR + HOME to fresh temp paths so the CLI under test
// cannot leak into the developer's real ~/.dotenv account store (which would
// otherwise trigger OAuth refresh against a real API and hit rate limits).
//
// Layout: tempDir/ (HOME) -> .dotenv/ (DOTENV_CONFIG_DIR via UserHomeDir) ->
// config.yaml. This matches the production layout config.ConfigPath() returns.
func NewTestConfig(t testing.TB) *TestConfig {
	tempDir := t.TempDir()
	dotenvDir := filepath.Join(tempDir, ".dotenv")
	if err := os.MkdirAll(dotenvDir, 0700); err != nil {
		t.Fatalf("create .dotenv dir: %v", err)
	}

	t.Setenv("DOTENV_CONFIG_DIR", dotenvDir)
	t.Setenv("HOME", tempDir)
	t.Setenv("USERPROFILE", tempDir) // Windows fallback.
	t.Setenv("DOTENV_API_KEY", "")   // Don't leak real env API keys.
	t.Setenv(config.EnvNoKeychain, "true")

	return &TestConfig{
		TempDir:    tempDir,
		ConfigPath: filepath.Join(dotenvDir, "config.yaml"),
		APIKey:     "dotenv_01ARZ3NDEKTSV4RRFFQ69G5FAV_test123456", // #nosec G101 -- fake test key
	}
}

// AccountManager opens the test account store.
func (tc *TestConfig) AccountManager(t testing.TB) *config.AccountManager {
	am, err := config.NewAccountManager(tc.ConfigPath)
	require.NoError(t, err)
	return am
}

// LoginWithAPIKey stores an API key account and makes it the current account,
// as `dotenv login --api-key` does.
func (tc *TestConfig) LoginWithAPIKey(t testing.TB, name, apiURL, apiKey string, org *config.OrgInfo) {
	am := tc.AccountManager(t)
	require.NoError(t, am.CreateWithAPIKey(name, apiURL, apiKey, org))
	require.NoError(t, am.Use(name))
}

// WriteFixture writes a fixture file
func WriteFixture(t *testing.T, path, content string) {
	dir := filepath.Dir(path)
	err := os.MkdirAll(dir, 0o750)
	require.NoError(t, err)

	err = os.WriteFile(path, []byte(content), 0o600)
	require.NoError(t, err)
}

// LoadFixture loads a fixture file
func LoadFixture(t *testing.T, name string) []byte {
	path := filepath.Join("fixtures", name)
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	return data
}

// CompareJSON compares two JSON strings
func CompareJSON(t *testing.T, expected, actual string) {
	var expectedObj, actualObj any

	err := json.Unmarshal([]byte(expected), &expectedObj)
	require.NoError(t, err)

	err = json.Unmarshal([]byte(actual), &actualObj)
	require.NoError(t, err)

	require.Equal(t, expectedObj, actualObj)
}

// CaptureOutput captures stdout and stderr
func CaptureOutput(_ *testing.T, fn func()) (stdout, stderr string) {
	oldStdout := os.Stdout
	oldStderr := os.Stderr

	rOut, wOut, _ := os.Pipe()
	rErr, wErr, _ := os.Pipe()

	os.Stdout = wOut
	os.Stderr = wErr

	fn()

	wOut.Close()
	wErr.Close()

	outBytes, _ := io.ReadAll(rOut)
	errBytes, _ := io.ReadAll(rErr)

	os.Stdout = oldStdout
	os.Stderr = oldStderr

	return string(outBytes), string(errBytes)
}

// MockResponse creates a mock HTTP response
type MockResponse struct {
	Status  int
	Body    any
	Headers map[string]string
}

// ServeHTTP implements http.Handler
func (m MockResponse) ServeHTTP(w http.ResponseWriter, _ *http.Request) {
	for k, v := range m.Headers {
		w.Header().Set(k, v)
	}

	w.WriteHeader(m.Status)

	if m.Body != nil {
		switch v := m.Body.(type) {
		case string:
			_, _ = w.Write([]byte(v))
		case []byte:
			_, _ = w.Write(v)
		default:
			_ = json.NewEncoder(w).Encode(v)
		}
	}
}

// CreateTestServer creates a test HTTP server with predefined routes
func CreateTestServer(_ *testing.T, routes map[string]http.Handler) *httptest.Server {
	mux := http.NewServeMux()
	for path, handler := range routes {
		mux.Handle(path, handler)
	}
	return httptest.NewServer(mux)
}

// AssertFileContains checks if a file contains a specific string
func AssertFileContains(t *testing.T, path, content string) {
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Contains(t, string(data), content)
}

// CreateTestEnvFile creates a test .env file
func CreateTestEnvFile(t *testing.T, path string, vars map[string]string) {
	var content strings.Builder
	for k, v := range vars {
		content.WriteString(k)
		content.WriteByte('=')
		content.WriteString(v)
		content.WriteByte('\n')
	}
	WriteFixture(t, path, content.String())
}
