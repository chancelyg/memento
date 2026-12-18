package app

import (
	"encoding/base64"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/chancelyg/memento/internal/auth"
	"github.com/chancelyg/memento/internal/httpx"
)

func TestAgentScopesAndModeration(t *testing.T) {
	c := setup(t)
	c.content()
	endpoints := [][2]string{{"GET", "/api/auth/verify"}, {"GET", "/api/diaries"}, {"GET", "/api/settings/site"}, {"POST", "/api/refresh"}, {"GET", "/api/comments/pending"}}
	c.login()
	// Any key reaches every API; a session does not stand in for one.
	for _, ep := range endpoints {
		for _, key := range []string{"memento_site", "memento_diaries"} {
			if got := c.send(ep[0], ep[1], "", key, "").Code; got != 200 {
				t.Fatalf("%s with %s: %d", ep[1], key, got)
			}
		}
		if got := c.send(ep[0], ep[1], "", "memento_other", "").Code; got != 401 {
			t.Fatalf("%s with an unknown key: %d", ep[1], got)
		}
		c.expect(ep[0], ep[1], "", 401)
	}
	c.expect("POST", "/p/posts/comments", `{"body":"owner"}`, 201)
	cookie := c.cookie
	c.cookie = nil
	path := "/p/posts/comments"
	c.expect("POST", path, `{"author":"guest","body":"spam","website":"filled"}`, 400)
	c.expect("POST", path, `{"author":"guest","body":"bad","parent":99}`, 400)
	body := `{"author":"guest","body":"reply","parent":1}`
	c.expect("POST", path, body, 201)
	c.expect("POST", path, body, 429)
	if !strings.Contains(c.send("GET", "/api/comments/pending", "", "memento_comments", "").Body.String(), `"pending":1`) {
		t.Fatal("wrong pending count")
	}
	c.expect("POST", "/private/comments/2", `{"status":"approved"}`, 401)
	c.cookie = cookie
	c.expect("POST", "/private/comments/2", `{"status":"unknown"}`, 400)
	c.expect("POST", "/private/comments/99", `{"status":"rejected"}`, 404)
	c.expect("POST", "/private/comments/2", `{"status":"rejected"}`, 200)
	if strings.Contains(c.expect("GET", "/private/comments/pending", "", 200), `"pending":1`) {
		t.Fatal("stale moderation count")
	}
}

func TestPosterUpload(t *testing.T) {
	c := setup(t)
	png := "\x89PNG\r\n\x1a\n"
	gif := "GIF89atest"
	const path = "/api/favorites/1/image"
	c.expect("POST", path, png, 401)
	if c.send("POST", path, png, "memento_favorites", "").Code != 404 {
		t.Fatal("missing item")
	}
	payload := httpx.Marshal(httpx.Object{"type": "movie", "name": "Example", "image_base64": base64.StdEncoding.EncodeToString([]byte(png))})
	if c.send("POST", "/api/favorites", payload, "memento_favorites", "").Code != 201 {
		t.Fatal("create")
	}
	if c.send("POST", path, gif, "memento_favorites", "").Code != 200 || c.expect("GET", path, "", 200) != gif {
		t.Fatal("raw image")
	}
	for _, tc := range []struct {
		name, body, mime string
		status           int
	}{
		{"image", png, "multipart/form-data", 400},
		{"wrong", png, "multipart/form-data; boundary=test", 400},
		{"image", "<svg/>", "multipart/form-data; boundary=test", 400},
		{"image", png, "multipart/form-data; boundary=test", 200},
	} {
		data := "--test\r\nContent-Disposition: form-data; name=\"" + tc.name + "\"; filename=\"poster\"\r\n\r\n" + tc.body + "\r\n--test--\r\n"
		r := httptest.NewRequest("POST", path, strings.NewReader(data))
		r.Header.Set("Content-Type", tc.mime)
		r.Header.Set("X-API-Key", "memento_favorites")
		w := httptest.NewRecorder()
		c.h.ServeHTTP(w, r)
		if w.Code != tc.status {
			t.Fatalf("status: %d, want %d", w.Code, tc.status)
		}
		if tc.status != 200 && c.expect("GET", path, "", 200) != gif {
			t.Fatal("rejected image replaced poster")
		}
	}
	if c.expect("GET", path, "", 200) != png {
		t.Fatal("multipart image")
	}
	var item struct {
		Data struct {
			ImageURL string `json:"image_url"`
		}
	}
	httpx.Check(json.Unmarshal([]byte(c.expect("GET", "/api/favorites/1", "", 200)), &item))
	versioned := item.Data.ImageURL
	if !strings.HasPrefix(versioned, path+"?v=") {
		t.Fatalf("poster url %q", versioned)
	}
	w := c.send("GET", versioned, "", "", "")
	if w.Header().Get("Cache-Control") != "public, max-age=31536000, immutable" || w.Body.String() != png {
		t.Fatalf("versioned poster: %q", w.Header().Get("Cache-Control"))
	}
	if c.send("GET", path, "", "", "").Header().Get("Cache-Control") != "public, no-cache" {
		t.Fatal("unversioned poster must revalidate")
	}
	r := httptest.NewRequest("GET", path, nil)
	r.Header.Set("If-None-Match", w.Header().Get("ETag"))
	rec := httptest.NewRecorder()
	c.h.ServeHTTP(rec, r)
	if rec.Code != 304 {
		t.Fatalf("revalidation: %d", rec.Code)
	}
}

func TestAuthRollbackAndHeaders(t *testing.T) {
	c := setup(t)
	challenge := c.challenge()
	_, err := c.a.DB.Exec("CREATE TRIGGER reject_session BEFORE INSERT ON sessions BEGIN SELECT RAISE(ABORT,'rollback'); END")
	httpx.Check(err)
	data := httpx.Marshal(httpx.Object{"challenge": challenge, "code": auth.OTP(c.cfg().TOTP, time.Now().Unix()/30)})
	c.expect("POST", "/session", data, 500)
	var step, attempts int
	httpx.Check(c.a.DB.QueryRow("SELECT step,attempts FROM otp,challenges").Scan(&step, &attempts))
	if step != -1 || attempts != 0 {
		t.Fatal("failed login consumed OTP or challenge")
	}
	_, err = c.a.DB.Exec("DROP TRIGGER reject_session")
	httpx.Check(err)
	c.login()
	for _, name := range []string{"Origin", "X-CSRF-Token"} {
		r := httptest.NewRequest("DELETE", "/session", nil)
		r.AddCookie(c.cookie)
		r.Header.Set("Origin", origin)
		r.Header.Set("X-CSRF-Token", c.csrf)
		r.Header.Add(name, "other")
		w := httptest.NewRecorder()
		c.h.ServeHTTP(w, r)
		if w.Code != 403 {
			t.Fatal("ambiguous credential", name)
		}
	}
	for _, url := range []string{"/diary", "/admin", "/session", "/private/diaries", "/api/diaries", "/profile"} {
		h := c.send("GET", url, "", "", "").Header()
		if h.Get("Cache-Control") != "no-store" || h.Get("Access-Control-Allow-Origin") != "" || h.Get("X-Content-Type-Options") != "nosniff" || h.Get("X-Frame-Options") != "DENY" || h.Get("Referrer-Policy") != "no-referrer" {
			t.Fatal("missing isolation", url)
		}
	}
}

func TestOfflineCLIAndRefresh(t *testing.T) {
	c := setup(t)
	t.Chdir(t.TempDir())
	t.Setenv("MEMENTO_DATA", c.a.Content.Dir)
	for _, args := range [][]string{{"unknown"}, {"serve", "extra"}, {"init"}, {"configure"}, {"refresh", "--data", c.a.Content.Dir}} {
		if Run(args) == nil {
			t.Fatal("accepted invalid CLI args", args)
		}
	}
	c.content()
	args := []string{"refresh"}
	if err := Run(args); err != nil {
		t.Fatal(err)
	}
	httpx.Check(os.WriteFile(filepath.Join(c.a.Content.Dir, "content", "posts", "posts.md"), []byte("invalid"), 0600))
	if Run(args) == nil {
		t.Fatal("invalid refresh")
	}
	if c.send("POST", "/api/refresh", "", "memento_refresh", "").Code != 409 {
		t.Fatal("refresh must fail closed")
	}
	c.expect("GET", "/p/posts", "", 200)
}
