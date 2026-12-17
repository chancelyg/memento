package httpx

import (
	"net/url"
	"testing"
)

func TestInput(t *testing.T) {
	for _, v := range []struct {
		s  string
		ok bool
	}{{"2024-02-29", true}, {"2023-02-29", false}, {"0000-01-01", false}, {"2025-1-1", false}, {"2024-02-30", false}} {
		if Date(v.s) != v.ok {
			t.Error(v.s)
		}
	}
	for _, bad := range []string{"page=-1", "page=0", "page=99999999999999999999", "per_page=101", "per_page=no"} {
		q, _ := url.ParseQuery(bad)
		if _, _, ok := Paging(q); ok {
			t.Error(bad)
		}
	}
}
