package cmd

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const sep = string(filepath.Separator)

func TestWritePullOutput_CleansPathBeforeCreatingDirectories(t *testing.T) {
	dir := t.TempDir()
	setPullOutputForTest(t, dir+sep+"stray"+sep+".."+sep+"out.env")

	require.NoError(t, writePullOutput(&cobra.Command{}, "A=1\n"))

	data, err := os.ReadFile(filepath.Join(dir, "out.env"))
	require.NoError(t, err)
	assert.Equal(t, "A=1\n", string(data))
	assert.NoDirExists(t, filepath.Join(dir, "stray"))
}

func TestWritePullOutput_BacksUpExistingFileAtCleanedPath(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "out.env")
	require.NoError(t, os.WriteFile(target, []byte("OLD=1\n"), 0o600))
	setPullOutputForTest(t, dir+sep+"."+sep+"out.env")

	require.NoError(t, writePullOutput(&cobra.Command{}, "NEW=1\n"))

	backup, err := os.ReadFile(target + ".backup")
	require.NoError(t, err)
	assert.Equal(t, "OLD=1\n", string(backup))
}

func TestWritePullOutput_BackupIsOwnerOnly(t *testing.T) {
	if runtime.GOOS == platformWindows {
		t.Skip("POSIX permissions")
	}
	dir := t.TempDir()
	target := filepath.Join(dir, "out.env")
	require.NoError(t, os.WriteFile(target, []byte("OLD=1\n"), 0o600))
	require.NoError(t, os.WriteFile(target+".backup", []byte("STALE=1\n"), 0o644)) // #nosec G306 -- loose fixture under test
	setPullOutputForTest(t, target)

	require.NoError(t, writePullOutput(&cobra.Command{}, "NEW=1\n"))

	info, err := os.Stat(target + ".backup")
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
}

func TestWritePullOutput_TightensExistingFileToOwnerOnly(t *testing.T) {
	if runtime.GOOS == platformWindows {
		t.Skip("POSIX permissions")
	}
	dir := t.TempDir()
	target := filepath.Join(dir, "out.env")
	require.NoError(t, os.WriteFile(target, []byte("OLD=1\n"), 0o644)) // #nosec G306 -- loose fixture under test
	setPullOutputForTest(t, target)

	require.NoError(t, writePullOutput(&cobra.Command{}, "NEW=1\n"))

	info, err := os.Stat(target)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
}

func setPullOutputForTest(t *testing.T, path string) {
	t.Helper()
	prevOutput, prevQuiet := pullOutput, pullQuiet
	pullOutput, pullQuiet = path, true
	t.Cleanup(func() { pullOutput, pullQuiet = prevOutput, prevQuiet })
}
