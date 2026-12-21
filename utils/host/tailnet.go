package host

import (
	"fmt"
	"log"
	"net"
	"net/http"
	"strconv"
	"time"
)

// retryDelay is how long Serve waits before checking again for
// Tailscale, or before listening again after a failure.
const retryDelay = 5 * time.Second

// tailnetRange is the CGNAT block Tailscale assigns IPv4 addresses from.
var tailnetRange = &net.IPNet{
	IP:   net.IPv4(100, 64, 0, 0),
	Mask: net.CIDRMask(10, 32),
}

// Public functions

// TailnetIP returns this machine's Tailscale IPv4 address, or "" when
// Tailscale is not up.
func TailnetIP() string {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return ""
	}
	for _, addr := range addrs {
		ipnet, ok := addr.(*net.IPNet)
		if ok && ipnet.IP.To4() != nil && tailnetRange.Contains(ipnet.IP) {
			return ipnet.IP.String()
		}
	}
	return ""
}

// Serve serves dataDir at listenHost:port, or on the Tailscale IP when
// listenHost is "", waiting for Tailscale to come up; the caller holds
// dataDir's lock (LockDataDir). It listens again whenever the listener
// stops. It returns ErrPortInUse when another program has the port, or
// an error when the store can't be opened.
func Serve(dataDir, listenHost string, port int) error {
	mux, err := newMux(dataDir)
	if err != nil {
		return fmt.Errorf("server: %w", err)
	}

	waiting := false
	for {
		ip := listenHost
		if ip == "" {
			ip = TailnetIP()
		}
		if ip == "" {
			if !waiting {
				log.Printf("server: waiting for Tailscale to come up")
				waiting = true
			}
			time.Sleep(retryDelay)
			continue
		}
		waiting = false

		addr := net.JoinHostPort(ip, strconv.Itoa(port))
		ln, err := listenWhenReady(addr)
		if err != nil {
			return err
		}
		log.Printf("server: listening on %s (data dir %s)", addr, dataDir)
		openServerLog(dataDir).Event("listening", map[string]any{"addr": addr})
		err = http.Serve(ln, mux)
		log.Printf("server: %v", fmt.Errorf("stopped listening on %s: %w", addr, err))
		openServerLog(dataDir).Event("listen.failed",
			map[string]any{"addr": addr, "error": err.Error()})
		time.Sleep(retryDelay)
	}
}

// Helpers

// listenWhenReady listens on addr, waiting while its address is not on
// this machine yet (Tailscale still starting at boot, say). It returns
// ErrPortInUse when another program has the port.
func listenWhenReady(addr string) (net.Listener, error) {
	waiting := false
	for {
		ln, err := net.Listen("tcp", addr)
		switch {
		case err == nil:
			return ln, nil
		case addrInUse(err):
			return nil, fmt.Errorf("server: %w: %s belongs to another program",
				ErrPortInUse, addr)
		case !addrNotReady(err):
			return nil, fmt.Errorf("server: listening on %s: %w", addr, err)
		}
		if !waiting {
			log.Printf("server: waiting for %s to come up on this machine", addr)
			waiting = true
		}
		time.Sleep(retryDelay)
	}
}
