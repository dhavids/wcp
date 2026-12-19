package host

import (
	"errors"
	"net"
	"testing"
)

func TestSecondServerOnSameDataIsRefused(t *testing.T) {
	dir := t.TempDir()
	if err := LockDataDir(dir, "first"); err != nil {
		t.Fatalf("first lock: %v", err)
	}
	err := LockDataDir(dir, "second")
	if !errors.Is(err, ErrServerRunning) {
		t.Fatalf("second lock: want ErrServerRunning, got %v", err)
	}
}

func TestAddrInUse(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()
	_, err = net.Listen("tcp", ln.Addr().String())
	if !addrInUse(err) {
		t.Fatalf("want a port-in-use error, got %v", err)
	}
}

func TestDataDirInUse(t *testing.T) {
	dir := t.TempDir()
	if inUse, _ := DataDirInUse(dir); inUse {
		t.Fatal("a fresh data folder should not be in use")
	}
	if err := LockDataDir(dir, "first"); err != nil {
		t.Fatalf("lock: %v", err)
	}
	if inUse, info := DataDirInUse(dir); !inUse || info == "" {
		t.Fatalf("a locked folder should be in use, got %v %q", inUse, info)
	}
}
