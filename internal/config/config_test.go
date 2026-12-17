package config

import (
	"testing"
)

func TestOrigin(t *testing.T) {
	for _, v := range []struct {
		s  string
		ok bool
	}{{"https://example.test", true}, {"http://127.0.0.1:1234", true}, {"https://x/", false}, {"ftp://x", false}, {"https://example.test?x", false}, {"https://name@example.test", false}} {
		if ValidOrigin(v.s) != v.ok {
			t.Error(v.s)
		}
	}
}
