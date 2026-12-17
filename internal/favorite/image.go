package favorite

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/chancelyg/memento/internal/database"
	"github.com/chancelyg/memento/internal/httpx"
	"github.com/chancelyg/memento/internal/media"
)

func publicIP(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.Zone() != "" {
		return false
	}
	if ip.Is6() && !netip.MustParsePrefix("2000::/3").Contains(ip) {
		return false
	}
	for _, block := range strings.Fields("0.0.0.0/8 100.64.0.0/10 192.0.0.0/24 192.0.2.0/24 192.88.99.0/24 198.18.0.0/15 198.51.100.0/24 203.0.113.0/24 240.0.0.0/4 2001::/23 2001:db8::/32 2002::/16 3fff::/20") {
		if netip.MustParsePrefix(block).Contains(ip) {
			return false
		}
	}
	return true
}

func download(ctx context.Context, raw string) []byte {
	if !httpx.WebURL(raw) {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	req, e := http.NewRequestWithContext(ctx, "GET", raw, nil)
	if e != nil {
		return nil
	}
	ips, e := net.DefaultResolver.LookupNetIP(ctx, "ip", req.URL.Hostname())
	if e != nil || len(ips) == 0 {
		return nil
	}
	for _, ip := range ips {
		if !publicIP(ip) {
			return nil
		}
	}
	tr := &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
		_, port, e := net.SplitHostPort(addr)
		if e != nil {
			return nil, e
		}
		return (&net.Dialer{}).DialContext(ctx, network, net.JoinHostPort(ips[0].String(), port))
	}}
	client := http.Client{Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, e := client.Do(req)
	if e != nil {
		return nil
	}
	defer res.Body.Close()
	if res.StatusCode != 200 || res.ContentLength > media.MaxImage {
		return nil
	}
	b, e := io.ReadAll(io.LimitReader(res.Body, media.MaxImage+1))
	if e != nil {
		return nil
	}
	return b
}

func imageInput(ctx context.Context, m httpx.Object, required bool) ([]byte, bool) {
	raw, has := m["image_base64"]
	link, remote := m["image_url"]
	if !has && !remote {
		return nil, !required
	}
	if has && remote {
		return nil, false
	}
	var b []byte
	if has {
		s, _ := raw.(string)
		if strings.HasPrefix(s, "data:") {
			_, s, _ = strings.Cut(s, ",")
		}
		var e error
		b, e = base64.StdEncoding.DecodeString(strings.TrimSpace(s))
		if e != nil {
			return nil, false
		}
	} else {
		s, _ := link.(string)
		b = download(ctx, s)
	}
	return b, media.Raster(b) != ""
}

func (a *Service) Upload(w http.ResponseWriter, r *http.Request) {
	if !a.Auth.Key(w, r, "favorites") {
		return
	}
	var reader io.Reader = r.Body
	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/") {
		parts, e := r.MultipartReader()
		if e != nil {
			httpx.Fail(w, 400)
			return
		}
		for {
			part, e := parts.NextPart()
			if e != nil {
				httpx.Fail(w, 400)
				return
			}
			if part.FormName() == "image" {
				reader = part
				break
			}
		}
	}
	data, e := io.ReadAll(io.LimitReader(reader, media.MaxImage+1))
	mime := media.Raster(data)
	if e != nil || mime == "" {
		httpx.Fail(w, 400)
		return
	}
	v, e := scanFavorite(a.DB.QueryRow("UPDATE favorites SET image=?,image_mime=?,updated_at=? WHERE id=? RETURNING "+favFields, data, mime, database.Stamp(), httpx.ID(r)))
	if e == sql.ErrNoRows {
		httpx.Fail(w, 404)
		return
	}
	httpx.Check(e)
	httpx.Reply(w, 200, v)
}

// posterVersion turns updated_at into the version in a poster URL. Any change
// to the item moves the URL, so a versioned poster can be cached for good.
func posterVersion(updated string) string {
	return strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, updated)
}

func (a *Service) Poster(w http.ResponseWriter, r *http.Request) {
	var b []byte
	var mime sql.NullString
	var updated string
	e := a.DB.QueryRow("SELECT image,image_mime,updated_at FROM favorites WHERE id=? AND image IS NOT NULL", httpx.ID(r)).Scan(&b, &mime, &updated)
	if e == sql.ErrNoRows {
		httpx.Fail(w, 404)
		return
	}
	httpx.Check(e)
	if !mime.Valid || mime.String == "" {
		mime.String = media.Raster(b)
	}
	if mime.String == "" {
		httpx.Fail(w, 404)
		return
	}
	version := posterVersion(updated)
	h := w.Header()
	h.Set("Content-Type", mime.String)
	h.Set("ETag", `"`+version+`"`)
	h.Set("Cache-Control", "public, no-cache")
	if r.URL.Query().Get("v") == version {
		h.Set("Cache-Control", "public, max-age=31536000, immutable")
	}
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(b))
}
