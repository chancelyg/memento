package content

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/chancelyg/memento/internal/auth"
	"github.com/chancelyg/memento/internal/httpx"
	"github.com/chancelyg/memento/internal/media"
)

// permitCookie is how long a browser keeps a permit: 400 days, the most
// browsers allow. How long a permit is honoured is decided on each request.
const permitCookie = 400 * 24 * 60 * 60

// grant signs a permit for p issued at the given Unix time. The password is
// part of the signature, so changing it revokes every permit.
func (a *Service) grant(p *Article, issued string) string {
	mac := hmac.New(sha256.New, []byte(a.Config.Get().Secret))
	mac.Write([]byte(p.Slug + "\x00" + p.Password + "\x00" + issued))
	return hex.EncodeToString(mac.Sum(nil))
}

// Allowed reports whether the request may read p: the article is public, the
// administrator is signed in, or this browser holds a permit younger than the
// configured number of days.
func (a *Service) Allowed(r *http.Request, p *Article) bool {
	if p == nil {
		return false
	}
	if p.Password == "" || a.Auth.CSRF(r) != "" {
		return true
	}
	c, e := r.Cookie("read-" + auth.Digest(p.Slug))
	if e != nil {
		return false
	}
	issued, sig, _ := strings.Cut(c.Value, ".")
	t, e := strconv.ParseInt(issued, 10, 64)
	if e != nil || !auth.Equal(a.grant(p, issued), sig) {
		return false
	}
	days := a.Config.Get().PermitDays
	return days == 0 || time.Now().Before(time.Unix(t, 0).AddDate(0, 0, days))
}

func (a *Service) Unlock(w http.ResponseWriter, r *http.Request) {
	p := a.Find(chi.URLParam(r, "slug"))
	if !a.Auth.Origin(r) || p == nil || p.Password == "" {
		httpx.Fail(w, 403)
		return
	}
	if !auth.Equal(auth.Digest(p.Password), auth.Digest(r.PostFormValue("password"))) {
		httpx.Reply(w, 401, "文章密码错误")
		return
	}
	issued := strconv.FormatInt(time.Now().Unix(), 10)
	a.Auth.Cookie(w, r, "read-"+auth.Digest(p.Slug), issued+"."+a.grant(p, issued), permitCookie)
	httpx.Reply(w, 200, true)
}

// Raw serves the Markdown body of an article marked raw. The front matter is
// left out: it may hold the reading password.
func (a *Service) Raw(w http.ResponseWriter, r *http.Request) {
	p := a.Current().BySlug[chi.URLParam(r, "slug")]
	if !a.Allowed(r, p) || !p.Raw {
		httpx.Fail(w, 404)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	io.WriteString(w, p.Body)
}

// Media serves an image the article references, from the published tree.
func (a *Service) Media(w http.ResponseWriter, r *http.Request) {
	i := a.Current()
	p := i.BySlug[chi.URLParam(r, "slug")]
	file := chi.URLParam(r, "*")
	if p == nil || !a.Allowed(r, p) {
		httpx.Fail(w, 404)
		return
	}
	etag, ok := p.Files[file]
	if !ok {
		httpx.Fail(w, 404)
		return
	}
	f, err := os.OpenInRoot(i.Root, file)
	if err != nil {
		httpx.Fail(w, 404)
		return
	}
	defer f.Close()
	head := make([]byte, 512)
	n, _ := io.ReadFull(f, head)
	h := w.Header()
	if strings.HasPrefix(file, diagramDir+"/") {
		// Diagrams come from the PlantUML server: opened on their own they
		// must not run anything.
		h.Set("Content-Type", "image/svg+xml")
		h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox")
	} else {
		h.Set("Content-Type", media.Raster(head[:n]))
	}
	h.Set("ETag", etag)
	if p.Password != "" {
		h.Set("Cache-Control", "private, no-cache")
	} else if strings.HasPrefix(file, diagramDir+"/") || r.URL.Query().Get("v") == strings.Trim(etag, `"`) {
		h.Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		h.Set("Cache-Control", "public, no-cache")
	}
	http.ServeContent(w, r, "", time.Time{}, f)
}
