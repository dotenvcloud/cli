package cmd_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/dotenvcloud/cli/cmd"
	"github.com/dotenvcloud/cli/test/helpers"
)

const storedEnv = "env"

const goldenContent = "B=2\nA=hello world\nQ=say \"hi\" $HOME `id` \\n\n"

// levelsDocument serves plaintext levels in the given stored format, deepest
// level last.
func levelsDocument(format string, levels map[string]string) map[string]any {
	lvls := map[string]any{}
	for name, content := range levels {
		lvls[name] = map[string]any{fieldEncrypted: false, fieldContent: content, fieldSource: name}
	}
	hierarchy := map[string]any{levelProject: testProjectSlug}
	if _, ok := levels["target"]; ok {
		hierarchy["target"] = "prod"
	}
	if _, ok := levels["environment"]; ok {
		hierarchy["environment"] = "web"
	}
	doc := jsonAPIDocument("secrets", map[string]any{fieldEncrypted: false, fieldFormat: format, fieldLevels: lvls})
	doc["meta"] = map[string]any{"hierarchy": hierarchy}
	return doc
}

func runPullAgainst(t *testing.T, doc map[string]any, args ...string) (string, error) {
	t.Helper()
	stdout, _, err := runPullCapturing(t, doc, args...)
	return stdout, err
}

func runPullCapturing(t *testing.T, doc map[string]any, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(doc)
	}))
	t.Cleanup(server.Close)
	tc := helpers.NewTestConfig(t)
	writePullTestConfig(t, tc, server.URL)

	rootCmd := cmd.NewRootCommand()
	rootCmd.SetArgs(append(append([]string{pullCommand}, args...), flagConfig, tc.ConfigPath))
	var out, errOut bytes.Buffer
	rootCmd.SetOut(&out)
	rootCmd.SetErr(&errOut)
	err = rootCmd.Execute()
	return out.String(), errOut.String(), err
}

func pullToFile(t *testing.T, doc map[string]any, args ...string) string {
	t.Helper()
	out := filepath.Join(t.TempDir(), "out")
	_, err := runPullAgainst(t, doc, append(args, "--output", out)...)
	require.NoError(t, err)
	data, err := os.ReadFile(out)
	require.NoError(t, err)
	return string(data)
}

func TestPullGoldenFormats(t *testing.T) {
	doc := levelsDocument(storedEnv, map[string]string{levelProject: goldenContent})
	for format, want := range map[string]string{
		storedJSON: "{\n  \"A\": \"hello world\",\n  \"B\": \"2\",\n  \"Q\": \"say \\\"hi\\\" $HOME `id` \\\\n\"\n}",
		"yaml":     "A: hello world\nB: 2\nQ: say \"hi\" $HOME `id` \\n",
		"shell": "export A=\"hello world\"\nexport B=\"2\"\n" +
			"export Q=\"say \\\"hi\\\" \\$HOME \\`id\\` \\\\n\"\n",
		"dockerfile": "ENV A=\"hello world\"\nENV B=\"2\"\nENV Q=\"say \\\"hi\\\" \\$HOME `id` \\\\n\"\n",
	} {
		t.Run(format, func(t *testing.T) {
			require.Equal(t, want, pullToFile(t, doc, testProjectSlug, "--format", format))
		})
	}
}

func TestPullGoldenEnv(t *testing.T) {
	doc := levelsDocument(storedEnv, map[string]string{levelProject: "Q=say \"hi\" $HOME\n"})
	require.Equal(t, "Q=\"say \\\"hi\\\" $HOME\"\n", pullToFile(t, doc, testProjectSlug))

	stdout, stderr, err := runPullCapturing(t, doc, testProjectSlug)
	require.NoError(t, err)
	require.Equal(t, "Q=\"say \\\"hi\\\" $HOME\"\n", stdout)
	require.Equal(t, "ℹ [Account: test | Organization: test-org]\nℹ Pulling secrets from test-project...\n\n", stderr)
}

func TestPullGoldenMergeAndLevelOnly(t *testing.T) {
	doc := levelsDocument(storedEnv, map[string]string{
		levelProject:  "A=1\nB=1\n",
		"target":      "B=2\nC=2\n",
		"environment": "C=3\n",
	})
	path := testProjectSlug + "/prod/web"
	require.Equal(t, "{\n  \"A\": \"1\",\n  \"B\": \"2\",\n  \"C\": \"3\"\n}",
		pullToFile(t, doc, path, "--format", "json"))
	require.Equal(t, "{\n  \"C\": \"3\"\n}",
		pullToFile(t, doc, path, "--format", "json", "--level-only"))
}

func TestPullGoldenJSONLevel(t *testing.T) {
	doc := levelsDocument(storedJSON, map[string]string{levelProject: `{"A":"x","B":"y"}`})
	require.Equal(t, "A: x\nB: \"y\"", pullToFile(t, doc, testProjectSlug, "--format", "yaml"))
}

func TestPullSkipsALevelThatIsNotValidJSON(t *testing.T) {
	doc := levelsDocument(storedJSON, map[string]string{levelProject: `{"broken": json}`})
	stdout, stderr, err := runPullCapturing(t, doc, testProjectSlug)
	require.NoError(t, err)
	require.Empty(t, stdout)
	require.Contains(t, stderr, "! Failed to process project level: invalid JSON format in secrets: ")
	require.Contains(t, stderr, "! No secrets found")
}

func TestPullReadsJSONScalarsExactlyAsWritten(t *testing.T) {
	doc := levelsDocument(storedJSON, map[string]string{
		"project": `{"A":12345678901234567890,"B":1.0,"C":1e21,"D":true,"E":null,"F":{"k":1}}`,
	})
	require.Equal(t, "export A=\"12345678901234567890\"\nexport B=\"1.0\"\nexport C=\"1e21\"\n"+
		"export D=\"true\"\nexport E=\"\"\nexport F=\"{\\\"k\\\":1}\"\n",
		pullToFile(t, doc, testProjectSlug, "--format", "shell"))
}

func TestPullSkipsAJSONLevelWithTrailingData(t *testing.T) {
	doc := levelsDocument(storedJSON, map[string]string{levelProject: `{"A":"x"} trailing`})
	stdout, stderr, err := runPullCapturing(t, doc, testProjectSlug)
	require.NoError(t, err)
	require.Empty(t, stdout)
	require.Contains(t, stderr, "! Failed to process project level: invalid JSON format in secrets: ")
	require.Contains(t, stderr, "! No secrets found")
}
