package config

import (
	"fmt"
	"os"
	"time"
)

// fileLock is an advisory OS lock on a sibling `.lock` file. The kernel
// releases it when the holding process exits, so a crash never leaves a
// lock that has to be reclaimed.
type fileLock struct {
	file *os.File
}

func acquireFileLock(path string, timeout time.Duration) (*fileLock, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600) // #nosec G304 -- path is the CLI's own config lock file
	if err != nil {
		return nil, fmt.Errorf("failed to open lock %s: %w", path, err)
	}

	deadline := time.Now().Add(timeout)
	for {
		locked, err := tryLockFile(f)
		if err != nil {
			_ = f.Close()
			return nil, fmt.Errorf("failed to lock %s: %w", path, err)
		}
		if locked {
			return &fileLock{file: f}, nil
		}
		if time.Now().After(deadline) {
			_ = f.Close()
			return nil, fmt.Errorf("timed out waiting for config lock %s", path)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func (l *fileLock) release() {
	if l == nil {
		return
	}
	_ = unlockFile(l.file)
	_ = l.file.Close()
}
