package web

import (
	"bytes"
	"context"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/chancelyg/memento/internal/diary"
	"github.com/chancelyg/memento/internal/httpx"
	"github.com/chancelyg/memento/internal/media"
)

// policy is the strict default for every response. Only track relaxes it.
const policy = "default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; object-src 'none'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'"

func (a *Server) Router() http.Handler {
	r := chi.NewRouter()
	journal := diary.Service{DB: a.DB, Auth: a.Auth}
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				if err := recover(); err != nil {
					if err == http.ErrAbortHandler {
						panic(err)
					}
					log.Printf("%s %s: %v", r.Method, r.URL.Path, err)
					httpx.Fail(w, 500)
				}
			}()
			h := w.Header()
			h.Set("Cache-Control", "no-store")
			h.Set("X-Content-Type-Options", "nosniff")
			h.Set("X-Frame-Options", "DENY")
			h.Set("Referrer-Policy", "no-referrer")
			h.Set("Content-Security-Policy", policy)
			if r.URL.Path == "/api/favorites" || strings.HasPrefix(r.URL.Path, "/api/favorites/") {
				h.Set("Access-Control-Allow-Origin", "*")
				if r.Method == "OPTIONS" {
					h.Set("Access-Control-Allow-Headers", "Content-Type, X-API-Key")
					h.Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE")
					w.WriteHeader(204)
					return
				}
			}
			size := int64(65536)
			switch {
			case strings.HasSuffix(r.URL.Path, "/settings/banner") || strings.HasSuffix(r.URL.Path, "/settings/icon"):
				size = media.MaxImage
			case r.URL.Path == "/session":
				size = 8192
			case strings.HasPrefix(r.URL.Path, "/api/favorites") || strings.HasPrefix(r.URL.Path, "/private/favorites"):
				size = 20 << 20
			case r.URL.Path == "/hooks/github":
				size = 2 << 20
			}
			r.Body = http.MaxBytesReader(w, r.Body, size)
			next.ServeHTTP(w, r)
		})
	})
	r.Get("/assets/*", a.asset)
	r.Head("/assets/*", a.asset)
	r.Get("/api/health", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		var ready int
		if err := a.DB.QueryRowContext(ctx, "SELECT id FROM config WHERE id=1").Scan(&ready); err != nil {
			httpx.Fail(w, 503)
			return
		}
		httpx.Reply(w, 200, httpx.Object{"status": "ok"})
	})
	r.Get("/api/auth/verify", func(w http.ResponseWriter, r *http.Request) {
		if a.Auth.Key(w, r) {
			httpx.Reply(w, 200, httpx.Object{"valid": true})
		}
	})
	for _, m := range []string{"GET", "POST", "DELETE"} {
		r.MethodFunc(m, "/session", a.Auth.Session)
	}
	for _, prefix := range []string{"/api", "/private"} {
		for _, p := range []string{"/diaries", "/diaries/{id}"} {
			r.Get(prefix+p, journal.Handle)
		}
		for _, p := range []string{"/favorites", "/favorites/{id}"} {
			r.Get(prefix+p, a.Favorites.Handle)
		}
		r.Post(prefix+"/favorites", a.Favorites.Handle)
		r.Put(prefix+"/favorites/{id}", a.Favorites.Handle)
		r.Delete(prefix+"/favorites/{id}", a.Favorites.Handle)
		for _, m := range []string{"GET", "POST"} {
			r.MethodFunc(m, prefix+"/phrases", a.Phrases.Handle)
		}
		for _, m := range []string{"GET", "PUT", "DELETE"} {
			r.MethodFunc(m, prefix+"/phrases/{id}", a.Phrases.Handle)
		}
		r.Get(prefix+"/settings/site", a.Settings.Handle)
		r.Put(prefix+"/settings/site", a.Settings.Handle)
		r.Post(prefix+"/refresh", a.Content.Reload)
		r.Get(prefix+"/comments/pending", a.Comments.Pending)
		r.Put(prefix+"/settings/icon", a.Settings.Icon)
		r.Delete(prefix+"/settings/icon", a.Settings.Icon)
		r.Put(prefix+"/settings/banner", a.Settings.Banner)
		r.Delete(prefix+"/settings/banner", a.Settings.Banner)
	}
	for _, m := range []string{"PUT", "POST", "DELETE"} {
		r.MethodFunc(m, "/private/account/{item}", a.Auth.Account)
	}
	r.Get("/private/keys", a.Auth.HandleKeys)
	r.Post("/private/keys", a.Auth.HandleKeys)
	r.Delete("/private/keys/{id}", a.Auth.HandleKeys)
	r.Get("/private/settings/runtime", a.Settings.Runtime)
	r.Put("/private/settings/runtime", a.Settings.Runtime)
	r.Post("/private/settings/webhook", a.Settings.Runtime)
	r.Post("/private/settings/deploy-key", a.Settings.Runtime)
	r.Get("/api/favorites/{id}/image", a.Favorites.Poster)
	r.Post("/api/favorites/{id}/image", a.Favorites.Upload)
	r.Post("/private/diaries", journal.Handle)
	r.Patch("/private/diaries/{id}", journal.Handle)
	r.Delete("/private/diaries/{id}", journal.Handle)
	r.Post("/hooks/github", a.Content.Hook)
	r.Post("/p/{slug}/unlock", a.Content.Unlock)
	r.Post("/p/{slug}/comments", a.Comments.Submit)
	r.Post("/private/comments/{id}", a.Comments.Moderate)
	r.Get("/api/comments", a.Comments.Handle)
	r.Post("/api/comments", a.Comments.Handle)
	r.Put("/api/comments/{id}", a.Comments.Moderate)
	r.Get("/media/home.jpg", a.Settings.Banner)
	r.Get("/media/icon.png", a.Settings.Icon)
	r.Get("/p/{slug}/raw", a.Content.Raw)
	r.Put("/private/settings/about", a.Settings.About)
	r.Post("/private/settings/about/preview", a.Settings.About)
	// Public reading also answers HEAD, which link checkers and previews send
	// first. Only handlers that never branch on the method are registered.
	r.Get("/media/{slug}/*", a.Content.Media)
	r.Head("/media/{slug}/*", a.Content.Media)
	for _, p := range []string{"/rss.xml", "/sitemap.xml", "/robots.txt"} {
		r.Get(p, a.Feed)
		r.Head(p, a.Feed)
	}
	r.Get("/*", a.Page)
	r.Head("/*", a.Page)
	r.MethodNotAllowed(func(w http.ResponseWriter, r *http.Request) { httpx.Fail(w, 405) })
	return r
}

func (a *Server) asset(w http.ResponseWriter, r *http.Request) {
	p := "static/" + chi.URLParam(r, "*")
	b, e := Files.ReadFile(p)
	if e != nil {
		httpx.Fail(w, 404)
		return
	}
	w.Header().Set("ETag", `"`+assetDigest+`"`)
	if r.URL.Query().Get("v") == assetDigest {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		w.Header().Set("Cache-Control", "public, max-age=3600")
	}
	http.ServeContent(w, r, p, time.Time{}, bytes.NewReader(b))
}
