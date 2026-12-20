package host

import (
	"net/http/httptest"
	"testing"
	"time"
)

func TestGuessLimiterBlocksAndExpires(t *testing.T) {
	var g guessLimiter
	now := time.Now()
	for i := 0; i < maxMisses-1; i++ {
		g.miss("1.2.3.4", now)
	}
	if _, blocked := g.blocked("1.2.3.4", now); blocked {
		t.Fatal("blocked before maxMisses")
	}
	g.miss("1.2.3.4", now)
	if _, blocked := g.blocked("1.2.3.4", now); !blocked {
		t.Fatal("not blocked at maxMisses")
	}
	if _, blocked := g.blocked("5.6.7.8", now); blocked {
		t.Fatal("another address was blocked")
	}
	if _, blocked := g.blocked("1.2.3.4", now.Add(missWindow)); blocked {
		t.Fatal("still blocked after missWindow")
	}
}

func TestClientIPTrustsOnlyNearbyProxies(t *testing.T) {
	cases := []struct {
		remote, cf, fwd, want string
	}{
		{"203.0.113.9:5000", "198.51.100.1", "", "203.0.113.9"},
		{"100.101.102.103:5000", "198.51.100.1", "", "198.51.100.1"},
		{"127.0.0.1:5000", "", "10.9.9.9, 198.51.100.2", "198.51.100.2"},
		{"192.168.1.5:5000", "", "", "192.168.1.5"},
	}
	for _, c := range cases {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = c.remote
		if c.cf != "" {
			r.Header.Set("CF-Connecting-IP", c.cf)
		}
		if c.fwd != "" {
			r.Header.Set("X-Forwarded-For", c.fwd)
		}
		if got := clientIP(r); got != c.want {
			t.Errorf("clientIP(%s, cf=%q, fwd=%q) = %q, want %q",
				c.remote, c.cf, c.fwd, got, c.want)
		}
	}
}
