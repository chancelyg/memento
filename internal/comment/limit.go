package comment

import (
	"net/http"
	"net/netip"
	"sync"
	"time"
)

const (
	perMinute = 3
	perDay    = 30
	// maxPending bounds what visitors can store before the owner moderates,
	// however many addresses they write from.
	maxPending = 200
)

// limiter remembers when each visitor's comments of the last day were
// accepted. It lives in memory and starts empty after a restart.
type limiter struct {
	mu   sync.Mutex
	seen map[string][]time.Time
}

// allow records a comment, or reports that the visitor has to wait.
func (l *limiter) allow(from string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	// Times are in order, so a visitor whose last one is a day old is done.
	for k, times := range l.seen {
		if now.Sub(times[len(times)-1]) >= 24*time.Hour {
			delete(l.seen, k)
		}
	}
	times := l.seen[from]
	for len(times) > 0 && now.Sub(times[0]) >= 24*time.Hour {
		times = times[1:]
	}
	if len(times) >= perDay || len(times) >= perMinute && now.Sub(times[len(times)-perMinute]) < time.Minute {
		return false
	}
	if l.seen == nil {
		l.seen = map[string][]time.Time{}
	}
	l.seen[from] = append(times, now)
	return true
}

// visitor identifies who a request comes from. Only a proxy on this machine
// may name the address it serves; anyone else could forge X-Real-IP. An IPv6
// visitor usually holds a whole /64, so that counts as one.
func visitor(r *http.Request) string {
	peer, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	ip := peer.Addr().Unmap()
	if ip.IsLoopback() {
		if real, err := netip.ParseAddr(r.Header.Get("X-Real-IP")); err == nil {
			ip = real.Unmap()
		}
	}
	if ip.Is6() {
		if net, err := ip.WithZone("").Prefix(64); err == nil {
			return net.String()
		}
	}
	return ip.String()
}
