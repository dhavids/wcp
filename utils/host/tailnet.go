package host

import (
	"fmt"
	"log"
	"net"
	"net/http"
	"strconv"
	"time"
)

// retryDelay is how long ServeTailnet waits before checking again for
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

// ServeTailnet serves dataDir on the Tailscale IP at port, so only the
// tailnet can reach it. It waits for Tailscale to come up and listens
// again whenever the listener stops; it only returns if the store
// can't be opened.
func ServeTailnet(dataDir string, port int) error {
	mux, err := newMux(dataDir)
	if err != nil {
		return err
	}

	waiting := false
	for {
		ip := TailnetIP()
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
		ln, err := net.Listen("tcp", addr)
		if err != nil {
			log.Printf("server: %v", err)
			time.Sleep(retryDelay)
			continue
		}
		log.Printf("server: listening on %s (data dir %s)", addr, dataDir)
		err = http.Serve(ln, mux)
		log.Printf("server: %v", fmt.Errorf("stopped listening on %s: %w", addr, err))
		time.Sleep(retryDelay)
	}
}
