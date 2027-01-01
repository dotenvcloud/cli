package secrets

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPathLevel(t *testing.T) {
	for want, path := range map[string]Path{
		LevelEnvironment: {Project: "p", Target: "t", Environment: "api"},
		LevelTarget:      {Project: "p", Target: "t"},
		LevelProject:     {Project: "p"},
	} {
		assert.Equal(t, want, path.Level())
	}
}

func TestParse(t *testing.T) {
	t.Run("env", func(t *testing.T) {
		got, err := Parse("DATABASE_URL=postgres://localhost/test\nTOKEN=s3cr3t\n# Comment line\nEMPTY=", "env")
		require.NoError(t, err)
		assert.Equal(t, map[string]string{"DATABASE_URL": "postgres://localhost/test", "TOKEN": "s3cr3t", "EMPTY": ""}, got)
	})

	t.Run("empty format is env", func(t *testing.T) {
		got, err := Parse("KEY=value", "")
		require.NoError(t, err)
		assert.Equal(t, map[string]string{"KEY": "value"}, got)
	})

	t.Run("json", func(t *testing.T) {
		got, err := Parse(`{"API_KEY": "secret123", "NESTED_JSON": "{\"key\":\"value\"}", "N": 1.50}`, "json")
		require.NoError(t, err)
		assert.Equal(t, map[string]string{"API_KEY": "secret123", "NESTED_JSON": `{"key":"value"}`, "N": "1.50"}, got)
	})

	for name, content := range map[string]string{"invalid": `{"broken": json}`, "trailing data": `{"A":"x"} trailing`} {
		t.Run("json "+name, func(t *testing.T) {
			_, err := Parse(content, "json")
			require.ErrorContains(t, err, "invalid JSON format in secrets: ")
		})
	}

	for _, format := range []string{"yaml", "xml"} {
		t.Run(format+" is refused", func(t *testing.T) {
			_, err := Parse("A: b", format)
			require.EqualError(t, err, "unsupported secret format '"+format+"': expected 'env' or 'json'")
		})
	}
}
