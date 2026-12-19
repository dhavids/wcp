package host

import (
	"errors"
	"fmt"
	"os"

	"golang.org/x/sys/windows"
)

// errLocked means another process holds the lock.
var errLocked = errors.New("locked")

// lockFile takes an exclusive lock on f without waiting.
func lockFile(f *os.File) error {
	err := windows.LockFileEx(
		windows.Handle(f.Fd()),
		windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY,
		0, 1, 0, new(windows.Overlapped),
	)
	if errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
		return errLocked
	}
	if err != nil {
		return fmt.Errorf("LockFileEx: %w", err)
	}
	return nil
}

// addrInUse reports whether a listen error means the port is taken.
func addrInUse(err error) bool {
	return errors.Is(err, windows.WSAEADDRINUSE)
}

// addrNotReady reports whether a listen error means the address is not
// on this machine (yet).
func addrNotReady(err error) bool {
	return errors.Is(err, windows.WSAEADDRNOTAVAIL)
}
