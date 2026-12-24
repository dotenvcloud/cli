//go:build integration

package integration_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dotenvcloud/cli/test/mocks"
)

func TestInvalidKeyFileFailsBeforeAnyRequest(t *testing.T) {
	const clientKey, oldKey, secret = "--client-key", "--old-key", "secret"
	missing := filepath.Join(t.TempDir(), "missing.key")
	envFile := filepath.Join(t.TempDir(), ".env")
	require.NoError(t, os.WriteFile(envFile, []byte("KEY=value\n"), 0o600))
	project := mocks.DefaultProjectSlug

	commands := []struct {
		args  []string
		flags []string
	}{
		{[]string{cmdPull, project}, []string{clientKey}},
		{[]string{cmdPush, project + "/" + targetProduction, envFile, flagForce}, []string{clientKey}},
		{[]string{"project", "create", "new-project"}, []string{clientKey}},
		{[]string{"key", "re-encrypt-history", project}, []string{clientKey, oldKey}},
		{[]string{secret, "show", project, "--version", "1"}, []string{clientKey, oldKey}},
		{[]string{secret, "diff", project, "1", "2"}, []string{clientKey, oldKey}},
	}
	for _, command := range commands {
		for _, flag := range command.flags {
			t.Run(strings.Join(command.args[:2], " ")+" "+flag, func(t *testing.T) {
				_, server := newLoggedInWorkspace(t)
				server.Reset()

				err := runCLI(append(append([]string{}, command.args...), flag, missing)...)

				require.Error(t, err)
				assert.Contains(t, err.Error(), flag+" takes a path to a key file")
				assert.Empty(t, server.GetCalls(), "no request may be sent for an invalid key file")
			})
		}
	}
}
