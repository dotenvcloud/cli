package cmd

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPushRefusesJSONWithTrailingData(t *testing.T) {
	file := filepath.Join(t.TempDir(), "secrets.json")
	require.NoError(t, os.WriteFile(file, []byte(`{"A":"x"} trailing`), 0o600))
	_, err := parseSecretsFile(file)
	require.ErrorContains(t, err, "invalid JSON")
}

func TestPushReadsJSONScalarsExactlyAsWritten(t *testing.T) {
	file := filepath.Join(t.TempDir(), "secrets.json")
	require.NoError(t, os.WriteFile(file, []byte(`{"A":12345678901234567890,"B":1.0,"C":1e21,"D":true,"E":null}`), 0o600))
	got, err := parseSecretsFile(file)
	require.NoError(t, err)
	require.Equal(t, map[string]string{"A": "12345678901234567890", "B": "1.0", "C": "1e21", "D": "true", "E": ""}, got)
}
