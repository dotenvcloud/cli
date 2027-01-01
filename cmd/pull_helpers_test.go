package cmd

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	testProjectSlug       = "test-project"
	unsupportedTestFormat = "xml"
	sampleDatabaseURLVar  = "DATABASE_URL"
	sampleAPIVar          = "API_KEY"
	sampleDatabaseURL     = "postgres://localhost/test"
	sampleAPIValue        = "secret123"
)

func TestFormatSecrets(t *testing.T) {
	secrets := map[string]string{
		sampleDatabaseURLVar: sampleDatabaseURL,
		sampleAPIVar:         sampleAPIValue,
		"QUOTED":             `value with "quotes"`,
	}

	tests := []struct {
		name     string
		format   string
		secrets  map[string]string
		contains []string
		wantErr  bool
	}{
		{
			name:    "env output",
			format:  formatENV,
			secrets: secrets,
			contains: []string{
				"DATABASE_URL=postgres://localhost/test",
				"API_KEY=secret123",
				`QUOTED="value with \"quotes\""`,
			},
		},
		{
			name:    "json output",
			format:  formatJSON,
			secrets: secrets,
			contains: []string{
				`"DATABASE_URL": "postgres://localhost/test"`,
				`"API_KEY": "secret123"`,
				`"QUOTED": "value with \"quotes\""`,
			},
		},
		{
			name:    "yaml format",
			format:  formatYAML,
			secrets: secrets,
			contains: []string{
				"DATABASE_URL: postgres://localhost/test",
				"API_KEY: secret123",
			},
		},
		{
			name:    "shell format",
			format:  "shell",
			secrets: secrets,
			contains: []string{
				`export DATABASE_URL="postgres://localhost/test"`,
				`export API_KEY="secret123"`,
				`export QUOTED="value with \"quotes\""`,
			},
		},
		{
			name:    "dockerfile format",
			format:  "dockerfile",
			secrets: secrets,
			contains: []string{
				`ENV DATABASE_URL="postgres://localhost/test"`,
				`ENV API_KEY="secret123"`,
				`ENV QUOTED="value with \"quotes\""`,
			},
		},
		{
			name:    "unsupported output format",
			format:  unsupportedTestFormat,
			secrets: secrets,
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := formatSecrets(tt.secrets, tt.format)

			if tt.wantErr {
				assert.Error(t, err)
			} else {
				assert.NoError(t, err)
				for _, expected := range tt.contains {
					if !assert.Contains(t, result, expected) {
						t.Logf("Result:\n%s", result)
					}
				}
			}
		})
	}
}

func TestFormatSecretsDockerfileEscaping(t *testing.T) {
	tests := []struct {
		name  string
		value string
		want  string
	}{
		{"quote", `a"b`, `ENV V="a\"b"` + "\n"},
		{"backslash", `a\b`, `ENV V="a\\b"` + "\n"},
		{"escaped quote", `a\"b`, `ENV V="a\\\"b"` + "\n"},
		{"trailing backslash", `a\`, `ENV V="a\\"` + "\n"},
		{"dollar", `$HOME and ${PATH}`, `ENV V="\$HOME and \${PATH}"` + "\n"},
		{"backtick", "a`b", "ENV V=\"a`b\"\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := formatSecrets(map[string]string{"V": tt.value}, "dockerfile")
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestFormatSecretsDockerfileRejectsLineBreaks(t *testing.T) {
	for _, value := range []string{"a\nRUN id", "a\rb"} {
		_, err := formatSecrets(map[string]string{"V": value}, "dockerfile")
		require.ErrorContains(t, err, "V")
	}
}
