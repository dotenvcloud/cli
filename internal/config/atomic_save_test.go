package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFileLockIsNotTakenFromALiveHolderWithAnOldLockFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml.lock")
	held, err := acquireFileLock(path, time.Second)
	require.NoError(t, err)
	t.Cleanup(held.release)
	old := time.Now().Add(-time.Hour)
	require.NoError(t, os.Chtimes(path, old, old))

	_, err = acquireFileLock(path, 200*time.Millisecond)

	assert.ErrorContains(t, err, "timed out")
}

func TestFileLockLeftBehindByAnExitedProcessIsAcquiredImmediately(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml.lock")
	require.NoError(t, os.WriteFile(path, nil, 0o600))

	lock, err := acquireFileLock(path, 200*time.Millisecond)

	require.NoError(t, err)
	lock.release()
}

func TestFileLockCanBeReacquiredAfterRelease(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml.lock")
	first, err := acquireFileLock(path, time.Second)
	require.NoError(t, err)
	first.release()

	second, err := acquireFileLock(path, 200*time.Millisecond)

	require.NoError(t, err)
	second.release()
}

func TestSaveDoesNotDependOnAFixedTempFileName(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	require.NoError(t, os.Mkdir(path+".tmp", 0o700))
	loader := NewLoader(path)

	require.NoError(t, loader.Save(DefaultConfig()))

	assert.FileExists(t, path)
}
