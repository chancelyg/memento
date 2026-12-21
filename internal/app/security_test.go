package app

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chancelyg/memento/internal/auth"
	"github.com/chancelyg/memento/internal/config"
	"github.com/chancelyg/memento/internal/httpx"
)

func TestAccessBoundaries(t *testing.T) {
	c := setup(t)
	c.content()
	c.login()
	for _, path := range []string{"/private/diaries", "/private/settings/site", "/session"} {
		method := "POST"
		if path == "/session" {
			method = "DELETE"
		} else if path == "/private/settings/site" {
			method = "PUT"
		}
		req := httptest.NewRequest(method, path, nil)
		req.AddCookie(c.cookie)
		req.Header.Set("X-CSRF-Token", c.csrf)
		req.Header.Set("Origin", "https://other.invalid")
		w := httptest.NewRecorder()
		c.h.ServeHTTP(w, req)
		if w.Code != 403 {
			t.Fatal(path, w.Code)
		}
	}
	c.expect("PUT", "/private/settings/site", `{"email":"private@example.invalid","name":"<script>alert(1)</script>"}`, 200)
	if strings.Contains(c.expect("GET", "/", "", 200), "<script>alert") {
		t.Fatal("unescaped HTML")
	}
	if strings.Contains(c.send("GET", "/api/settings/site", "", "memento_site", "").Body.String(), "private@example") {
		t.Fatal("private field")
	}
	if c.send("PUT", "/api/settings/site", `{"email":"new"}`, "memento_site", "").Code != 400 {
		t.Fatal("scope")
	}
	c.csrf = ""
	c.expect("POST", "/private/diaries", `{"content":"bad"}`, 403)
	c.set(func(s *config.Security) { s.Username = "changed" })
	c.expect("GET", "/session", "", 401)
}

func TestProtectedMediaAndSnapshot(t *testing.T) {
	c := setup(t)
	c.content()
	dir := filepath.Join(c.a.Content.Dir, "content")
	p := filepath.Join(dir, "posts", "locked.md")
	b, e := os.ReadFile(p)
	httpx.Check(e)
	httpx.Check(os.WriteFile(p, append(b, []byte("\n\n![x](img.png)\n")...), 0600))
	if c.a.Content.Update("") == nil {
		t.Fatal("missing image")
	}
	for _, name := range []string{"img.png", "unused.png"} {
		httpx.Check(os.WriteFile(filepath.Join(dir, "posts", name), []byte("\x89PNG\r\n\x1a\n"), 0600))
	}
	httpx.Check(c.a.Content.Update(""))
	const img = "/media/locked/posts/img.png"
	c.expect("GET", img, "", 404)
	req := httptest.NewRequest("POST", "/p/locked/unlock", strings.NewReader("password=article"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", origin)
	w := httptest.NewRecorder()
	c.h.ServeHTTP(w, req)
	if w.Code != 200 {
		t.Fatal(w.Code)
	}
	c.cookie = w.Result().Cookies()[0]
	if c.cookie.MaxAge != 400*24*60*60 || !c.cookie.HttpOnly || strings.Contains(c.cookie.Value, "article") {
		t.Fatal("permit cookie", c.cookie)
	}
	res := c.send("GET", img, "", "", "")
	if res.Code != 200 || res.Header().Get("ETag") == "" || res.Header().Get("Cache-Control") != "private, no-cache" {
		t.Fatal("protected image", res.Code, res.Header())
	}
	c.expect("GET", "/media/locked/posts/unused.png", "", 404)
	c.expect("GET", "/session", "", 401)
	other, e := openApp(c.a.Content.Dir)
	if e != nil {
		t.Fatal(e)
	}
	defer other.DB.Close()
	if other.Content.Current().Revision != c.a.Content.Current().Revision || len(other.Content.Current().Posts) == 0 {
		t.Fatal("published tree lost")
	}
	// The database holds no article content.
	var tables int
	httpx.Check(other.DB.QueryRow("SELECT count(*) FROM sqlite_master WHERE name='snapshots'").Scan(&tables))
	if tables != 0 {
		t.Fatal("snapshot table")
	}
}

func TestHook(t *testing.T) {
	c := setup(t)
	c.set(func(s *config.Security) {
		s.Webhook, s.Repository, s.Branch = auth.Token(), "ssh://git@git.example:2222/test/blog.git", "main"
	})
	body := `{"ref":"refs/heads/other","repository":{"full_name":"test/blog"}}`
	c.expect("POST", "/hooks/github", body, 403)
	mac := hmac.New(sha256.New, []byte(c.cfg().Webhook))
	mac.Write([]byte(body))
	r := httptest.NewRequest("POST", "/hooks/github", strings.NewReader(body))
	r.Header.Set("X-Hub-Signature-256", "sha256="+hex.EncodeToString(mac.Sum(nil)))
	r.Header.Set("X-GitHub-Event", "push")
	w := httptest.NewRecorder()
	c.h.ServeHTTP(w, r)
	if w.Code != 400 {
		t.Fatal(w.Code)
	}
	// A signed delivery for this repository shows the webhook as connected,
	// until the secret changes.
	if c.cfg().Hooked == 0 || c.login() == "" || !strings.Contains(c.expect("GET", "/admin", "", 200), `class="connected"`) {
		t.Fatal("delivery not recorded")
	}
	c.expect("POST", "/private/settings/webhook", "", 200)
	if c.cfg().Hooked != 0 || strings.Contains(c.expect("GET", "/admin", "", 200), `class="connected"`) {
		t.Fatal("new secret still connected")
	}
}
