package cmd_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/dotenvcloud/cli/cmd"
	"github.com/dotenvcloud/cli/test/helpers"
)

// hierarchyServer serves p1/t1/e1, p2 whose targets fail to load, p3/t3 whose
// environments fail to load, and p4 with no targets, with the counts the API
// sends.
func hierarchyServer(t *testing.T) *httptest.Server {
	t.Helper()
	list := func(typ string, items ...map[string]any) map[string]any {
		data := []any{}
		for _, attrs := range items {
			data = append(data, map[string]any{fieldType: typ, "id": attrs[fieldSlug], fieldAttributes: attrs})
		}
		return map[string]any{fieldData: data}
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		var doc map[string]any
		switch strings.TrimPrefix(r.URL.Path, "/api/v1/test-org/") {
		case argProjects:
			doc = list(argProjects,
				map[string]any{fieldSlug: slugP1, fieldName: "Project One", fieldTargetCount: 1, "secret_count": 3},
				map[string]any{fieldSlug: slugP2, fieldName: "Project Two", fieldTargetCount: 1},
				map[string]any{fieldSlug: slugP3, fieldName: "Project Three", fieldTargetCount: 1},
				map[string]any{fieldSlug: slugP4, fieldName: nameP4, fieldTargetCount: 0})
		case "p1/targets":
			doc = list("targets", map[string]any{fieldSlug: "t1", fieldName: "Target One", fieldDescription: descT1, fieldEnvCount: 1})
		case "p1/t1/environments":
			doc = list("environments", map[string]any{fieldSlug: "e1", fieldName: nameE1, fieldStatus: "active", fieldDescription: "frontend"})
		case "p3/targets":
			doc = list("targets", map[string]any{fieldSlug: "t3", fieldName: "Target Three", fieldEnvCount: 2})
		case "p4/targets":
			doc = list("targets")
		default:
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"error":"insufficient_permissions","message":"boom"}`))
			return
		}
		_ = json.NewEncoder(w).Encode(doc)
	}))
	t.Cleanup(server.Close)
	return server
}

// runCapturing runs the CLI against hierarchyServer and returns what it wrote
// to os.Stdout and os.Stderr, with the server's address replaced by SERVER.
func runCapturing(t *testing.T, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	server := hierarchyServer(t)
	tc := helpers.NewTestConfig(t)
	writePullTestConfig(t, tc, server.URL)

	capture := func(f **os.File) (restore func() string) {
		r, w, pipeErr := os.Pipe()
		require.NoError(t, pipeErr)
		orig := *f
		*f = w
		done := make(chan string)
		go func() {
			out, _ := io.ReadAll(r)
			done <- strings.ReplaceAll(string(out), server.URL, "SERVER")
		}()
		return func() string {
			*f = orig
			require.NoError(t, w.Close())
			return <-done
		}
	}
	restoreOut, restoreErr := capture(&os.Stdout), capture(&os.Stderr)

	rootCmd := cmd.NewRootCommand()
	rootCmd.SetArgs(append(args, flagConfig, tc.ConfigPath))
	err = rootCmd.Execute()
	return restoreOut(), restoreErr(), err
}

const (
	cmdList          = "list"
	argAll           = "all"
	argProjects      = "projects"
	slugP1           = "p1"
	slugP2           = "p2"
	slugP4           = "p4"
	fieldEnvCount    = "environment_count"
	fieldTargetCount = "target_count"
	descT1           = "first"
	slugP3           = "p3"
	nameP4           = "Project Four"
	nameE1           = "Env One"
	pathE1           = "p1/t1/e1"
	targetsFailure   = "access denied to target"
	envsFailure      = "access denied to environment"
)

func TestListAllGolden(t *testing.T) {
	status := "ℹ [Account: test | Organization: test-org]\nℹ Fetching all resources from test-org...\n" +
		"! Failed to fetch targets for p2: " + targetsFailure + "\n" +
		"! Failed to fetch environments for p3/t3: " + envsFailure + "\n"

	t.Run("paths", func(t *testing.T) {
		stdout, stderr, err := runCapturing(t, cmdList, argAll, "--paths")
		require.NoError(t, err)
		require.Equal(t, "p1\np1/t1\np1/t1/e1\np2\np3\np3/t3\np4\n", stdout)
		require.Equal(t, "ℹ [Account: test | Organization: test-org]\nℹ Fetching all resources from test-org...\n"+
			"! failed to fetch targets for p2: "+targetsFailure+"\n"+
			"! Failed to fetch environments for p3/t3: "+envsFailure+"\n", stderr)
	})

	t.Run("yaml", func(t *testing.T) {
		stdout, stderr, err := runCapturing(t, cmdList, argAll, "--format", "yaml")
		require.NoError(t, err)
		require.Equal(t, "- type: Project\n  path: p1\n  name: Project One\n  secrets: 3\n\n"+
			"- type: Target\n  path: p1/t1\n  name: Target One\n  description: first\n\n"+
			"- type: Environment\n  path: p1/t1/e1\n  name: Env One\n  description: frontend\n  status: active\n\n"+
			"- type: Project\n  path: p2\n  name: Project Two\n\n"+
			"- type: Project\n  path: p3\n  name: Project Three\n\n"+
			"- type: Target\n  path: p3/t3\n  name: Target Three\n\n"+
			"- type: Project\n  path: p4\n  name: Project Four\n\n", stdout)
		require.Equal(t, status, stderr)
	})

	t.Run("json", func(t *testing.T) {
		stdout, stderr, err := runCapturing(t, cmdList, argAll, "--format", "json")
		require.NoError(t, err)
		require.Equal(t, status, stderr)
		var rows []map[string]any
		require.NoError(t, json.Unmarshal([]byte(stdout), &rows))
		paths := make([]string, 0, len(rows))
		for _, row := range rows {
			paths = append(paths, row["Path"].(string))
		}
		require.Equal(t, []string{"p1", "p1/t1", pathE1, slugP2, slugP3, "p3/t3", "p4"}, paths)
	})

	t.Run("table", func(t *testing.T) {
		stdout, stderr, err := runCapturing(t, cmdList, argAll)
		require.NoError(t, err)
		require.Equal(t, status, stderr)
		for _, row := range []string{pathE1, nameE1, "3 secrets", descT1, nameP4} {
			require.Contains(t, stdout, row)
		}
	})
}

func TestTreeWarnsAboutChildrenThatFailedToLoad(t *testing.T) {
	stdout, stderr, err := runCapturing(t, "tree", "--full")
	require.NoError(t, err)
	require.Contains(t, stderr, "! Failed to fetch targets for p2: "+targetsFailure+"\n")
	require.Contains(t, stderr, "! Failed to fetch environments for p3/t3: "+envsFailure+"\n")
	require.Contains(t, stdout, "Project Two (p2)")
}

func TestExploreWarnsAboutChildrenThatFailedToLoad(t *testing.T) {
	_, stderr, _ := runCapturing(t, "explore")
	require.Contains(t, stderr, "! Failed to fetch targets for p2: "+targetsFailure+"\n")
	require.Contains(t, stderr, "! Failed to fetch environments for p3/t3: "+envsFailure+"\n")
}

func TestEveryRootMapsAPIErrors(t *testing.T) {
	_, _, first := runCapturing(t, cmdList, "targets", slugP2)
	_, _, second := runCapturing(t, cmdList, "targets", slugP2)
	for _, err := range []error{first, second} {
		require.Error(t, err)
		require.NotContains(t, err.Error(), "failed to list targets")
	}
}
