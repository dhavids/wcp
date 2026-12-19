package host

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

var (
	// ErrServerRunning means another server already uses the data folder.
	ErrServerRunning = errors.New("another wcp server already uses this data")

	// ErrPortInUse means another program already listens on the port.
	ErrPortInUse = errors.New("port already in use")
)

// heldLocks keeps lock files open, and so locked, until the process exits.
var heldLocks []*os.File

// Public functions

// LockDataDir takes the data folder's server lock for the life of this
// process and records where (which address, which pid) next to it. It
// fails with ErrServerRunning, naming the other server, when another
// process holds the lock.
func LockDataDir(dataDir, where string) error {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return fmt.Errorf("server: %w", err)
	}
	infoPath := filepath.Join(dataDir, "server.info")
	f, err := os.OpenFile(
		filepath.Join(dataDir, "server.lock"), os.O_RDWR|os.O_CREATE, 0o600,
	)
	if err != nil {
		return fmt.Errorf("server: opening the data lock: %w", err)
	}
	if err := lockFile(f); err != nil {
		f.Close()
		if !errors.Is(err, errLocked) {
			return fmt.Errorf("server: locking the data: %w", err)
		}
		other, _ := os.ReadFile(infoPath)
		return fmt.Errorf("%w in %s (%s)",
			ErrServerRunning, dataDir, strings.TrimSpace(string(other)))
	}
	heldLocks = append(heldLocks, f)

	info := fmt.Sprintf("%s, pid %d", where, os.Getpid())
	if err := os.WriteFile(infoPath, []byte(info), 0o600); err != nil {
		return fmt.Errorf("server: recording the data lock: %w", err)
	}
	return nil
}

// DataDirInUse reports whether a running server holds dataDir's lock,
// and what it recorded about itself.
func DataDirInUse(dataDir string) (bool, string) {
	f, err := os.Open(filepath.Join(dataDir, "server.lock"))
	if err != nil {
		return false, ""
	}
	defer f.Close()
	if !errors.Is(lockFile(f), errLocked) {
		return false, ""
	}
	info, _ := os.ReadFile(filepath.Join(dataDir, "server.info"))
	return true, strings.TrimSpace(string(info))
}

// ServerPID returns the pid of the server holding dataDir's lock, or 0
// when none does.
func ServerPID(dataDir string) int {
	inUse, info := DataDirInUse(dataDir)
	at := strings.LastIndex(info, "pid ")
	if !inUse || at < 0 {
		return 0
	}
	pid, err := strconv.Atoi(info[at+len("pid "):])
	if err != nil {
		return 0
	}
	return pid
}
