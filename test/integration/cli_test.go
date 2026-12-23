//go:build integration

package integration

import (
	"bytes"
	"os/exec"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	cliBinary  = "../../bin/dotenv"
	cmdVersion = "version"
)

func runCLI(t *testing.T, args ...string) string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), cliBinary, args...)
	var out bytes.Buffer
	cmd.Stdout = &out
	require.NoError(t, cmd.Run())
	return out.String()
}

func TestCLIVersion(t *testing.T) {
	assert.Contains(t, runCLI(t, cmdVersion, "--short"), "v")
}

func TestCLIHelp(t *testing.T) {
	output := runCLI(t, "--help")
	assert.Contains(t, output, "DotEnv CLI")
	assert.Contains(t, output, "Available Commands:")
}

func TestCLICommands(t *testing.T) {
	commands := []string{
		"init", "login", "pull", "push", "list",
		"export", "refresh", "update",
	}

	for _, command := range commands {
		t.Run(command, func(t *testing.T) {
			assert.Contains(t, runCLI(t, command, "--help"), command)
		})
	}
}

func TestCLIGlobalFlags(t *testing.T) {
	tests := []struct {
		name string
		args []string
	}{
		{"debug", []string{"--debug", cmdVersion}},
		{"quiet", []string{"--quiet", cmdVersion}},
		{"no-color", []string{"--no-color", cmdVersion}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			runCLI(t, tt.args...)
		})
	}
}
