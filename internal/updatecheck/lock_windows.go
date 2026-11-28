//go:build windows

package updatecheck

import (
	"errors"
	"fmt"
	"os"
	"syscall"
	"time"
	"unsafe"
)

// LockFileEx and UnlockFileEx come from kernel32. The standard library does not wrap them, and the module needs no other dependency for
// them.
var (
	kernel32         = syscall.NewLazyDLL("kernel32.dll")
	procLockFileEx   = kernel32.NewProc("LockFileEx")
	procUnlockFileEx = kernel32.NewProc("UnlockFileEx")
)

const (
	lockfileFailImmediately = 0x00000001
	lockfileExclusiveLock   = 0x00000002
)

// A busy lock with LOCKFILE_FAIL_IMMEDIATELY is reported as ERROR_LOCK_VIOLATION (33). ERROR_IO_PENDING (997) counts as busy too: the
// gofrs/flock library treats the same flags that way.
const (
	errorLockViolation = syscall.Errno(33)
	errorIOPending     = syscall.Errno(997)
)

// openLockFile opens the file at path, creating it if needed. The path must be a regular file, so a link there cannot take the lock.
func openLockFile(path string) (*os.File, error) {
	if info, err := os.Lstat(path); err == nil && !info.Mode().IsRegular() {
		return nil, errors.New("the update-check lock file is not a regular file")
	}
	return os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
}

// acquireLock takes an exclusive LockFileEx lock on the file at path, waiting up to wait for it. Windows releases the lock when its handle
// closes, which happens when the run ends. The file itself is never removed. After an abrupt end, Windows decides when the lock is released.
func acquireLock(path string, wait time.Duration) (func(), error) {
	f, err := openLockFile(path)
	if err != nil {
		return nil, err
	}
	h := syscall.Handle(f.Fd())
	deadline := time.Now().Add(wait)
	for {
		var ol syscall.Overlapped
		r1, _, callErr := procLockFileEx.Call(uintptr(h), lockfileExclusiveLock|lockfileFailImmediately, 0, 1, 0, uintptr(unsafe.Pointer(&ol)))
		if r1 != 0 {
			return func() {
				var ul syscall.Overlapped
				_, _, _ = procUnlockFileEx.Call(uintptr(h), 0, 1, 0, uintptr(unsafe.Pointer(&ul)))
				_ = f.Close()
			}, nil
		}
		if callErr != errorLockViolation && callErr != errorIOPending {
			_ = f.Close()
			return nil, fmt.Errorf("the update-check lock: LockFileEx: %v", callErr)
		}
		if time.Now().After(deadline) {
			_ = f.Close()
			return nil, errCacheBusy
		}
		time.Sleep(5 * time.Millisecond)
	}
}
