//go:build integration

package integration_test

import (
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"

	dotenv "github.com/dotenvcloud/sdk-go"

	"github.com/dotenvcloud/cli/cmd"
	"github.com/dotenvcloud/cli/internal/config"
	"github.com/dotenvcloud/cli/test/helpers"
	"github.com/dotenvcloud/cli/test/mocks"
)

const (
	flagOutput       = "--output"
	flagFormat       = "--format"
	flagForce        = "--force"
	flagQuiet        = "--quiet"
	cmdList          = "list"
	cmdPull          = "pull"
	cmdPush          = "push"
	cmdExport        = "export"
	cmdAccount       = "account"
	resourceProjects = "projects"
	resourceOrgs     = "organizations"
	resourceAccounts = "accounts"
	formatJSON       = "json"
	formatYAML       = "yaml"
	formatTable      = "table"
	accountDev       = "dev"
	accountProd      = "prod"
	accountRenamed   = "development"
	targetProduction = "production"
	envOrg           = "env-org"
	envProjectName   = "Environment Project"
	invalidAPIKey    = "invalid-key"
	keyDatabaseURL   = "DATABASE_URL"
	keyAPIKey        = "API_KEY"
	keyNew           = "NEW_KEY"
	valueDatabaseURL = "postgres://localhost/test"
	valueAPIKey      = "test-api-key"
	valueNew         = "new_value"
	cliBinary        = "../../bin/dotenv"
)

var defaultOrg = &config.OrgInfo{ULID: mocks.DefaultOrgULID, Name: mocks.DefaultOrgName}

func newWorkspace(t testing.TB) (*helpers.TestConfig, *mocks.MockAPIServer) {
	t.Helper()
	tc := helpers.NewTestConfig(t)
	server := mocks.NewMockAPIServer()
	t.Cleanup(server.Close)
	server.RequireAPIKey(tc.APIKey)
	return tc, server
}

func newLoggedInWorkspace(t testing.TB) (*helpers.TestConfig, *mocks.MockAPIServer) {
	t.Helper()
	tc, server := newWorkspace(t)
	tc.LoginWithAPIKey(t, accountDev, server.URL, tc.APIKey, defaultOrg)
	return tc, server
}

func runCLI(args ...string) error {
	rootCmd := cmd.NewRootCommand()
	rootCmd.SetArgs(args)
	return rootCmd.Execute()
}

func runCaptured(t *testing.T, args ...string) string {
	t.Helper()
	var err error
	stdout, stderr := helpers.CaptureOutput(t, func() { err = runCLI(args...) })
	require.NoError(t, err, stderr)
	return stdout
}

func orgPath(suffix string) string {
	return "/api/v1/" + mocks.DefaultOrgULID + suffix
}

func findCall(t *testing.T, server *mocks.MockAPIServer, method, path string) mocks.APICall {
	t.Helper()
	for _, call := range server.GetCalls() {
		if call.Method == method && call.Path == path {
			return call
		}
	}
	require.Failf(t, "request not received", "%s %s", method, path)
	return mocks.APICall{}
}

func readSecretsFile(t *testing.T, path string, unmarshal func([]byte, any) error) map[string]string {
	t.Helper()
	content, err := os.ReadFile(path)
	require.NoError(t, err)
	var secrets map[string]string
	require.NoError(t, unmarshal(content, &secrets))
	return secrets
}

func TestFullWorkflow(t *testing.T) {
	tc, server := newLoggedInWorkspace(t)

	t.Run("list organizations", func(t *testing.T) {
		assert.Contains(t, runCaptured(t, cmdList, resourceOrgs, flagFormat, formatTable), mocks.DefaultOrgName)
	})

	t.Run("list projects", func(t *testing.T) {
		assert.Contains(t, runCaptured(t, cmdList, resourceProjects, flagFormat, formatTable), mocks.DefaultProjectName)
	})

	t.Run("pull secrets", func(t *testing.T) {
		envFile := filepath.Join(tc.TempDir, ".env")
		runCaptured(t, cmdPull, mocks.DefaultProjectSlug, flagOutput, envFile)

		content, err := os.ReadFile(envFile)
		require.NoError(t, err)
		assert.Contains(t, string(content), keyDatabaseURL+"="+valueDatabaseURL)
		assert.Contains(t, string(content), keyAPIKey+"="+valueAPIKey)
		assert.Contains(t, string(content), "DEBUG=true")
	})

	t.Run("export json", func(t *testing.T) {
		jsonFile := filepath.Join(tc.TempDir, "secrets.json")
		runCaptured(t, cmdExport, mocks.DefaultProjectSlug, flagFormat, formatJSON, flagOutput, jsonFile)

		secrets := readSecretsFile(t, jsonFile, json.Unmarshal)
		assert.Equal(t, valueDatabaseURL, secrets[keyDatabaseURL])
		assert.Equal(t, valueAPIKey, secrets[keyAPIKey])
	})

	t.Run("export yaml", func(t *testing.T) {
		yamlFile := filepath.Join(tc.TempDir, "secrets.yaml")
		runCaptured(t, cmdExport, mocks.DefaultProjectSlug, flagFormat, formatYAML, flagOutput, yamlFile)

		secrets := readSecretsFile(t, yamlFile, yaml.Unmarshal)
		assert.Equal(t, valueDatabaseURL, secrets[keyDatabaseURL])
		assert.Equal(t, valueAPIKey, secrets[keyAPIKey])
	})

	t.Run("push secrets", func(t *testing.T) {
		newEnvFile := filepath.Join(tc.TempDir, ".env.new")
		helpers.CreateTestEnvFile(t, newEnvFile, map[string]string{keyNew: valueNew})
		pushed, err := os.ReadFile(newEnvFile)
		require.NoError(t, err)

		runCaptured(t, cmdPush, mocks.DefaultProjectSlug+"/"+targetProduction, newEnvFile, flagForce)

		var body dotenv.StoreSecretsRequest
		require.NoError(t, json.Unmarshal(findCall(t, server, http.MethodPost, orgPath("/secrets/store")).Body, &body))
		assert.Equal(t, mocks.DefaultProjectSlug, body.Project)
		assert.Equal(t, targetProduction, body.Target)
		decrypted, err := dotenv.DecryptWithLegacyProjectKey(body.Content, mocks.DefaultEncryptionKey) //nolint:staticcheck // key without a salt
		require.NoError(t, err)
		assert.Equal(t, string(pushed), decrypted)
	})

	t.Run("pull merges pushed target level", func(t *testing.T) {
		jsonFile := filepath.Join(tc.TempDir, "production.json")
		runCaptured(t, cmdPull, mocks.DefaultProjectSlug+"/"+targetProduction, flagFormat, formatJSON, flagOutput, jsonFile)

		secrets := readSecretsFile(t, jsonFile, json.Unmarshal)
		assert.Equal(t, valueNew, secrets[keyNew])
		assert.Equal(t, valueDatabaseURL, secrets[keyDatabaseURL])
	})
}

func TestContextManagement(t *testing.T) {
	tc, server := newLoggedInWorkspace(t)
	prodOrg := &config.OrgInfo{ULID: "01BX5ZZKBKACTAV9WEVGEMMVRZ", Name: "Prod Org"}
	require.NoError(t, tc.AccountManager(t).CreateWithAPIKey(accountProd, server.URL, "prod-key", prodOrg))

	t.Run("use account", func(t *testing.T) {
		runCaptured(t, cmdAccount, "use", accountProd)

		current, err := tc.AccountManager(t).GetCurrent()
		require.NoError(t, err)
		assert.Equal(t, accountProd, current.Name)
	})

	t.Run("list accounts", func(t *testing.T) {
		var accounts []struct {
			Name    string `json:"name"`
			Current bool   `json:"current"`
		}
		require.NoError(t, json.Unmarshal([]byte(runCaptured(t, cmdList, resourceAccounts, flagFormat, formatJSON)), &accounts))

		current := map[string]bool{}
		for _, a := range accounts {
			current[a.Name] = a.Current
		}
		assert.Equal(t, map[string]bool{accountDev: false, accountProd: true}, current)
	})

	t.Run("rename account", func(t *testing.T) {
		runCaptured(t, cmdAccount, "rename", accountDev, accountRenamed)

		assert.ElementsMatch(t, []string{accountRenamed, accountProd}, tc.AccountManager(t).List())
	})
}

func TestErrorHandling(t *testing.T) {
	t.Run("no account configured", func(t *testing.T) {
		newWorkspace(t)
		assert.ErrorContains(t, runCLI(cmdPull, mocks.DefaultProjectSlug), "no accounts configured")
	})

	t.Run("invalid api key", func(t *testing.T) {
		tc, server := newWorkspace(t)
		tc.LoginWithAPIKey(t, accountDev, server.URL, invalidAPIKey, defaultOrg)

		assert.ErrorContains(t, runCLI(cmdList, resourceProjects), "API key is invalid or expired")
	})
}

func authErrorCommands(t *testing.T) map[string][]string {
	t.Helper()
	envFile := filepath.Join(t.TempDir(), ".env")
	require.NoError(t, os.WriteFile(envFile, []byte("KEY=value\n"), 0o600))
	return map[string][]string{
		cmdPull:   {cmdPull, mocks.DefaultProjectSlug},
		cmdPush:   {cmdPush, mocks.DefaultProjectSlug + "/" + targetProduction, envFile, flagForce},
		cmdList:   {cmdList, resourceProjects},
		cmdExport: {cmdExport, mocks.DefaultProjectSlug, flagFormat, formatJSON},
	}
}

func TestRejectedEnvironmentAPIKeyIsReportedAsAnAuthError(t *testing.T) {
	for name, args := range authErrorCommands(t) {
		t.Run(name, func(t *testing.T) {
			_, server := newWorkspace(t)
			t.Setenv(config.EnvAPIKey, invalidAPIKey)
			t.Setenv(config.EnvAPIURL, server.URL)
			t.Setenv(config.EnvOrganization, mocks.DefaultOrgULID)

			var err error
			stdout, stderr := helpers.CaptureOutput(t, func() { err = runCLI(args...) })

			require.Error(t, err)
			assert.Contains(t, err.Error(), "API key is invalid or expired")
			assert.NotContains(t, stdout+stderr, "account context unavailable")
		})
	}
}

func TestForbiddenRequestIsReportedAsMissingPermission(t *testing.T) {
	for name, args := range authErrorCommands(t) {
		t.Run(name, func(t *testing.T) {
			tc, server := newWorkspace(t)
			server.ForbidRequests()
			t.Setenv(config.EnvAPIKey, tc.APIKey)
			t.Setenv(config.EnvAPIURL, server.URL)
			t.Setenv(config.EnvOrganization, mocks.DefaultOrgULID)

			err := runCLI(args...)

			require.Error(t, err)
			assert.Contains(t, err.Error(), "this API key lacks the 'project:read' permission")
		})
	}
}

func TestForbiddenOrganizationListNamesThePermissionOrHintsAtOAuth(t *testing.T) {
	commands := map[string][]string{
		"org list":           {"org", cmdList},
		"list organizations": {cmdList, resourceOrgs},
	}
	for name, args := range commands {
		t.Run(name+"/with permission", func(t *testing.T) {
			tc, server := newWorkspace(t)
			server.ForbidRequests()
			t.Setenv(config.EnvAPIKey, tc.APIKey)
			t.Setenv(config.EnvAPIURL, server.URL)

			err := runCLI(args...)

			require.Error(t, err)
			assert.Contains(t, err.Error(), "this API key lacks the 'project:read' permission")
		})
		t.Run(name+"/without permission", func(t *testing.T) {
			tc, server := newWorkspace(t)
			server.FailRequests(http.StatusForbidden, errorBody("forbidden", "Forbidden", "reason", "Terms violation"))
			t.Setenv(config.EnvAPIKey, tc.APIKey)
			t.Setenv(config.EnvAPIURL, server.URL)

			err := runCLI(args...)

			require.Error(t, err)
			assert.Contains(t, err.Error(), "API key authentication only shows the organization tied to the key")
		})
	}
}

func errorBody(code, message, linkField, link string) map[string]string {
	return map[string]string{"error": code, "message": message, linkField: link}
}

func TestPaymentRequiredIsReportedWithItsLink(t *testing.T) {
	cases := map[string]struct {
		body map[string]string
		want string
	}{
		"plan limit": {
			body: errorBody("plan_limit_exceeded", "Your organization has exceeded its project limit. Please upgrade your plan to continue.",
				"upgrade_url", "https://dotenv.test/billing"),
			want: "plan limit exceeded: Your organization has exceeded its project limit. Please upgrade your plan to continue.\n" +
				"Upgrade: https://dotenv.test/billing",
		},
		"payment overdue": {
			body: errorBody("payment_overdue", "This organization is suspended until its overdue invoices are paid.",
				"pay_url", "https://dotenv.test/pay"),
			want: "payment overdue: This organization is suspended until its overdue invoices are paid.\n" +
				"Pay the overdue invoice: https://dotenv.test/pay",
		},
	}
	for name, tt := range cases {
		for command, args := range authErrorCommands(t) {
			t.Run(name+"/"+command, func(t *testing.T) {
				tc, server := newWorkspace(t)
				server.FailRequests(http.StatusPaymentRequired, tt.body)
				t.Setenv(config.EnvAPIKey, tc.APIKey)
				t.Setenv(config.EnvAPIURL, server.URL)
				t.Setenv(config.EnvOrganization, mocks.DefaultOrgULID)

				err := runCLI(args...)

				require.Error(t, err)
				assert.Equal(t, tt.want, err.Error())
			})
		}
	}
}

func TestEnvironmentVariables(t *testing.T) {
	tc, server := newWorkspace(t)
	t.Setenv(config.EnvAPIKey, tc.APIKey)
	t.Setenv(config.EnvAPIURL, server.URL)
	t.Setenv(config.EnvOrganization, envOrg)
	server.SetProjects(envOrg, []dotenv.Project{{ID: "env-proj", Name: envProjectName, Slug: "env-project"}})

	assert.Contains(t, runCaptured(t, cmdList, resourceProjects, flagFormat, formatTable), envProjectName)

	call := findCall(t, server, http.MethodGet, "/api/v1/"+envOrg+"/projects")
	assert.Equal(t, "Bearer "+tc.APIKey, call.Headers["Authorization"])
	assert.Empty(t, tc.AccountManager(t).List())
}

func TestConcurrentCommands(t *testing.T) {
	_, server := newLoggedInWorkspace(t)

	commands := [][]string{
		{cmdList, resourceProjects},
		{cmdList, resourceOrgs},
		{cmdPull, mocks.DefaultProjectSlug},
	}
	var wg sync.WaitGroup
	for _, args := range commands {
		wg.Go(func() {
			out, err := exec.CommandContext(t.Context(), cliBinary, args...).CombinedOutput()
			if err != nil {
				t.Errorf("%v: %v\n%s", args, err, out)
			}
		})
	}
	wg.Wait()

	findCall(t, server, http.MethodGet, orgPath("/projects"))
	findCall(t, server, http.MethodGet, "/api/v1/organizations")
	findCall(t, server, http.MethodGet, orgPath("/"+mocks.DefaultProjectSlug+"/secrets"))
}

func BenchmarkPullCommand(b *testing.B) {
	newLoggedInWorkspace(b)

	for b.Loop() {
		if err := runCLI(cmdPull, mocks.DefaultProjectSlug, flagQuiet); err != nil {
			b.Fatal(err)
		}
	}
}
