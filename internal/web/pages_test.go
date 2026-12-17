package web

import (
	"net/http/httptest"
	"net/url"
	"testing"
)

func TestPaginationPreservesSearch(t *testing.T) {
	req := httptest.NewRequest("GET", "/search?q=Go%2B&type=posts&page=5", nil)
	var v view
	v.paginate(req, 240, 5, 12)
	var active int
	for _, link := range v.Pages {
		target, err := url.Parse(link.URL)
		if err != nil || target.Query().Get("q") != "Go+" || target.Query().Get("type") != "posts" {
			t.Fatal("lost query filters")
		}
		if link.Active {
			active++
			if target.Query().Get("page") != "5" {
				t.Fatal("wrong current page")
			}
		}
	}
	if active != 1 || len(v.Pages) != 7 {
		t.Fatalf("active=%d pages=%d", active, len(v.Pages))
	}
}
