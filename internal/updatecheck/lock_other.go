//go:build !windows && !darwin && !linux && !freebsd && !netbsd && !openbsd && !dragonfly

package updatecheck

import (
	"errors"
	"os"
	"time"
)

// openLockFile opens the file at path, creating it if needed. The path must be a regular file, as on Windows.
func openLockFile(path string) (*os.File, error) {
	if info, err := os.Lstat(path); err == nil && !info.Mode().IsRegular() {
		return nil, errors.New("the update-check lock file is not a regular file")
	}
	return os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
}

// acquireLock has no operating-system lock on this platform, so the answer is written without one, and two runs that write at the same
// moment can still collide here. The platforms this build ships for (macOS, Linux and Windows) all take the lock. The lock file is still
// opened, so no request is made where it cannot be opened.
func acquireLock(path string, wait time.Duration) (func(), error) {
	f, err := openLockFile(path)
	if err != nil {
		return nil, err
	}
	_ = f.Close()
	return func() {}, nil
}
