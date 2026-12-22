package host

import (
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	// maxMisses is how many failed guesses (bad token, unknown join or
	// share code, wrong PIN) one address gets per missWindow.
	maxMisses = 20
	// missWindow is how long misses count, and how long a blocked
	// address waits.
	missWindow = 10 * time.Minute
	// maxTracked bounds the addresses held before expired ones are
	// dropped.
	maxTracked = 10000
)

// guessLimiter counts failed guesses per client address. Its zero value
// is ready to use.
type guessLimiter struct {
	mu     sync.Mutex
	misses map[string]missCount
}

// missCount is one address's misses since start.
type missCount struct {
	count int
	start time.Time
}

// Public functions

// blocked reports whether ip used up its misses, and how long it waits.
func (g *guessLimiter) blocked(ip string, now time.Time) (time.Duration, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	m, ok := g.misses[ip]
	if !ok || now.Sub(m.start) >= missWindow || m.count < maxMisses {
		return 0, false
	}
	return m.start.Add(missWindow).Sub(now), true
}

// miss records one failed guess from ip.
func (g *guessLimiter) miss(ip string, now time.Time) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.misses == nil {
		g.misses = map[string]missCount{}
	}
	if len(g.misses) >= maxTracked {
		g.dropExpired(now)
	}
	m := g.misses[ip]
	if now.Sub(m.start) >= missWindow {
		m = missCount{start: now}
	}
	m.count++
	g.misses[ip] = m
}

// Helpers

// dropExpired forgets addresses whose window has passed; g.mu is held.
func (g *guessLimiter) dropExpired(now time.Time) {
	for ip, m := range g.misses {
		if now.Sub(m.start) >= missWindow {
			delete(g.misses, ip)
		}
	}
}

// limitGuesses answers 429 to an address that used up its misses.
func (a *api) limitGuesses(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		wait, blocked := a.guesses.blocked(clientIP(r), time.Now())
		if !blocked {
			next.ServeHTTP(w, r)
			return
		}
		minutes := int(wait.Minutes()) + 1
		w.Header().Set("Retry-After", fmt.Sprint(int(wait.Seconds())+1))
		http.Error(w, fmt.Sprintf(
			"server: too many failed attempts from your address - try again in %d min",
			minutes,
		), http.StatusTooManyRequests)
	})
}

// missed records a failed guess from r's client.
func (a *api) missed(r *http.Request) {
	a.guesses.miss(clientIP(r), time.Now())
}

// clientIP is r's client address. A request from loopback, a private
// range or the tailnet may come through a proxy or tunnel, so there it
// trusts the address the proxy passes on.
func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip := net.ParseIP(host)
	if ip == nil || !(ip.IsLoopback() || ip.IsPrivate() || tailnetRange.Contains(ip)) {
		return host
	}
	if real := strings.TrimSpace(r.Header.Get("CF-Connecting-IP")); real != "" {
		return real
	}
	// The nearest proxy appends the address it saw; earlier entries
	// come from the client and can be forged.
	if fwd := r.Header.Get("X-Forwarded-For"); fwd != "" {
		hops := strings.Split(fwd, ",")
		return strings.TrimSpace(hops[len(hops)-1])
	}
	return host
}
