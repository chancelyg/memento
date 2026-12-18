package content

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"golang.org/x/crypto/bcrypt"

	"github.com/chancelyg/memento/internal/auth"
	"github.com/chancelyg/memento/internal/httpx"
	"github.com/chancelyg/memento/internal/media"
)

func (a *Service) grant(p *Article, exp string) string {
	mac := hmac.New(sha256.New, []byte(a.Config.Get().Secret))
	mac.Write([]byte(p.Slug + "\x00" + p.Password + "\x00" + exp))
	return hex.EncodeToString(mac.Sum(nil))
}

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
	exp, sig, _ := strings.Cut(c.Value, ".")
	t, e := time.Parse("20060102150405", exp)
	return e == nil && time.Now().Before(t) && auth.Equal(a.grant(p, exp), sig)
}

func (a *Service) Unlock(w http.ResponseWriter, r *http.Request) {
	p := a.Current().BySlug[chi.URLParam(r, "slug")]
	if !a.Auth.Origin(r) || p == nil || p.Password == "" {
		httpx.Fail(w, 403)
		return
	}
	password := r.PostFormValue("password")
	if len(password) > 72 || bcrypt.CompareHashAndPassword([]byte(p.Password), []byte(password)) != nil {
		httpx.Reply(w, 401, "文章密码错误")
		return
	}
	exp := time.Now().UTC().Add(8 * time.Hour).Format("20060102150405")
	a.Auth.Cookie(w, r, "read-"+auth.Digest(p.Slug), exp+"."+a.grant(p, exp), 28800)
	httpx.Reply(w, 200, true)
}

func (a *Service) Source(w http.ResponseWriter, r *http.Request) {
	p := a.Current().BySlug[chi.URLParam(r, "slug")]
	if !a.Allowed(r, p) || !p.Copy {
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
	h.Set("Cache-Control", "public, no-cache")
	if p.Password != "" {
		h.Set("Cache-Control", "private, no-cache")
	}
	http.ServeContent(w, r, "", time.Time{}, f)
}
