package cmd_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

const flagFormat = "--format"

func TestStdoutCarriesOnlyCommandOutput(t *testing.T) {
	t.Run("pull", func(t *testing.T) {
		doc := levelsDocument(storedEnv, map[string]string{levelProject: "A=1\n"})
		stdout, stderr, err := runPullCapturing(t, doc, testProjectSlug)
		require.NoError(t, err)
		require.Equal(t, "A=1\n", stdout)
		require.Contains(t, stderr, "Pulling secrets from "+testProjectSlug)
	})

	for name, args := range map[string][]string{
		"tree json":     {"tree", flagFormat, storedJSON},
		"list all json": {cmdList, argAll, flagFormat, storedJSON},
	} {
		t.Run(name, func(t *testing.T) {
			stdout, stderr, err := runCapturing(t, args...)
			require.NoError(t, err)
			require.True(t, json.Valid([]byte(stdout)), stdout)
			require.Contains(t, stderr, "Failed to fetch targets for p2")
		})
	}
}
