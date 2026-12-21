package favorite

import (
	"bytes"
	"net/netip"
	"strings"
	"testing"

	"github.com/chancelyg/memento/internal/httpx"
	"github.com/chancelyg/memento/internal/media"
)

func TestFavoriteFields(t *testing.T) {
	for _, s := range []string{"电影", "Movie", "MOVIE", "movie"} {
		v, ok := normalize(httpx.Object{"type": s, "name": " x ", "genres": "drama", "rating": float64(0)}, true, "2026-01-02")
		if !ok || v["name"] != "x" || v["type"] != "movie" || v["genres"] != `["drama"]` || v["sort_date"] != "2026-01-02" {
			t.Error(s)
		}
	}
	for _, bad := range []httpx.Object{{"type": "film"}, {"type": nil}, {"name": ""}, {"sort_date": nil}, {"rating": -0.1}, {"rating": 10.1}, {"url": "javascript:alert(1)"}, {"genres": true}} {
		if _, ok := normalize(bad, false, ""); ok {
			t.Error(bad)
		}
	}
	for _, key := range []string{"summary", "rating", "url", "release_date", "genres", "aka"} {
		v, ok := normalize(httpx.Object{key: nil}, false, "")
		val, has := v[key]
		if !ok || !has || val != nil {
			t.Error(key)
		}
	}
	if media.Raster([]byte("<svg></svg>")) != "" || media.Raster(bytes.Repeat([]byte("x"), media.MaxImage+1)) != "" {
		t.Fatal("invalid image accepted")
	}
}

func TestImageAddresses(t *testing.T) {
	for _, addr := range strings.Fields("127.0.0.1 ::1 ::ffff:10.1.1.1 169.254.169.254 100.64.1.1 fc00::1 2001:db8::e 192.0.2.5") {
		if publicIP(netip.MustParseAddr(addr)) {
			t.Fatal(addr)
		}
	}
}
