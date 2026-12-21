package comment

import (
	"net/http/httptest"
	"testing"
	"time"
)

func TestLimiter(t *testing.T) {
	var l limiter
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for range perMinute {
		if !l.allow("a", now) {
			t.Fatal("refused too early")
		}
	}
	if l.allow("a", now.Add(59*time.Second)) || !l.allow("b", now) {
		t.Fatal("minute limit, or visitors share it")
	}
	// The rest of the day's allowance, one a minute.
	for i := perMinute; i < perDay; i++ {
		if !l.allow("a", now.Add(time.Duration(i)*time.Minute)) {
			t.Fatal("refused comment", i)
		}
	}
	if l.allow("a", now.Add(23*time.Hour)) || !l.allow("a", now.Add(24*time.Hour)) {
		t.Fatal("daily limit")
	}
	if len(l.seen) != 1 {
		t.Fatal("idle visitors kept", l.seen)
	}
}

func TestVisitor(t *testing.T) {
	for _, c := range [][3]string{
		{"203.0.113.5:1000", "", "203.0.113.5"},
		{"203.0.113.5:1000", "198.51.100.1", "203.0.113.5"},
		{"127.0.0.1:1000", "198.51.100.1", "198.51.100.1"},
		{"[::1]:1000", "198.51.100.1", "198.51.100.1"},
		{"127.0.0.1:1000", "", "127.0.0.1"},
		{"127.0.0.1:1000", "junk", "127.0.0.1"},
		{"127.0.0.1:1000", "::ffff:198.51.100.1", "198.51.100.1"},
		{"[2001:db8:1:2:3::4]:1000", "", "2001:db8:1:2::/64"},
	} {
		r := httptest.NewRequest("POST", "/", nil)
		r.RemoteAddr = c[0]
		if c[1] != "" {
			r.Header.Set("X-Real-IP", c[1])
		}
		if got := visitor(r); got != c[2] {
			t.Errorf("%s with %q: %s; want %s", c[0], c[1], got, c[2])
		}
	}
}
