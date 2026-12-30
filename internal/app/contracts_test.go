package app

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/png"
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
	endpoints := [][2]string{{"GET", "/api/auth/verify"}, {"GET", "/api/diaries"}, {"GET", "/api/settings/site"}, {"POST", "/api/refresh"}, {"GET", "/api/comments/pending"}, {"GET", "/api/comments"}}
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

func TestCommentAPI(t *testing.T) {
	c := setup(t)
	c.content()
	const path, key = "/api/comments", "memento_comments"
	call := func(method, path, body string, status int) string {
		t.Helper()
		w := c.send(method, path, body, key, "")
		if w.Code != status {
			t.Fatalf("%s %s got %d; want %d", method, path, w.Code, status)
		}
		return w.Body.String()
	}
	type page struct {
		Data struct {
			Total int
			Items []struct {
				ID                   int64
				Parent               *int64
				Slug, Author, Status string
				Owner                bool
				Title                string `json:"article_title"`
				Created              string `json:"created_at"`
			}
		}
	}
	list := func(query string) (p page) {
		t.Helper()
		httpx.Check(json.Unmarshal([]byte(call("GET", path+query, "", 200)), &p))
		return
	}
	if !strings.Contains(call("GET", path, "", 200), `"items":[]`) {
		t.Fatal("empty list")
	}
	c.expect("POST", "/p/posts/comments", `{"author":"guest","body":"hello"}`, 201)

	// A session is no substitute for a key.
	c.login()
	c.expect("POST", path, `{"slug":"posts","body":"x"}`, 401)
	c.expect("PUT", path+"/1", `{"status":"approved"}`, 401)
	c.cookie = nil

	if p := list("?status=pending"); p.Data.Total != 1 || p.Data.Items[0].Author != "guest" || p.Data.Items[0].Title != "文章 posts" || p.Data.Items[0].Parent != nil || len(p.Data.Items[0].Created) <= 10 {
		t.Fatal("pending", p)
	}
	// Only a public comment of the same article can be answered.
	reply := `{"slug":"posts","body":"thanks","parent":1}`
	call("POST", path, reply, 400)
	call("PUT", path+"/1", `{"status":"approved"}`, 200)
	call("POST", path, `{"slug":"notes","body":"thanks","parent":1}`, 400)
	if field(call("POST", path, reply, 201), "id") != "2" {
		t.Fatal("reply id")
	}
	call("POST", path, reply, 429)
	call("POST", path, `{"slug":"missing","body":"x"}`, 404)
	call("POST", path, `{"slug":"posts","body":" "}`, 400)
	call("POST", path, `{"slug":"posts","body":"x","author":"fake"}`, 400)
	call("POST", path, `{"slug":"locked","body":"note"}`, 201)
	if p := list("?slug=posts&per_page=1"); p.Data.Total != 2 || len(p.Data.Items) != 1 || !p.Data.Items[0].Owner || p.Data.Items[0].Author != "admin" || p.Data.Items[0].Status != "approved" || *p.Data.Items[0].Parent != 1 {
		t.Fatal("reply", p)
	}
	if !strings.Contains(c.expect("GET", "/p/posts", "", 200), "thanks") {
		t.Fatal("reply not public")
	}
	// Withdrawn comments wait again; spam is not listed here.
	call("PUT", path+"/1", `{"status":"pending"}`, 200)
	if list("?status=pending").Data.Total != 1 {
		t.Fatal("not withdrawn")
	}
	call("PUT", path+"/1", `{"status":"rejected"}`, 200)
	if list("").Data.Total != 2 || list("?status=approved").Data.Total != 2 {
		t.Fatal("spam listed")
	}
	call("GET", path+"?status=rejected", "", 400)
	call("GET", path+"?page=0", "", 400)
	call("PUT", path+"/1", `{"status":"unknown"}`, 400)
	call("PUT", path+"/99", `{"status":"approved"}`, 404)
}

func TestSiteImageAPI(t *testing.T) {
	c := setup(t)
	var buf bytes.Buffer
	httpx.Check(png.Encode(&buf, image.NewNRGBA(image.Rect(0, 0, 12, 5))))
	// Trailing data takes the upload past the general request limit.
	data := buf.String() + strings.Repeat("x", 70000)
	c.login()
	for _, v := range []struct {
		api, media  string
		put, remove int
	}{{"/api/settings/icon", "/media/icon.png", 200, 200}, {"/api/settings/banner", "/media/home.jpg", 204, 204}} {
		c.expect("PUT", v.api, data, 401)
		c.expect("DELETE", v.api, "", 401)
		for _, step := range []struct {
			method, body  string
			status, image int
		}{{"PUT", "<svg/>", 400, 404}, {"PUT", data, v.put, 200}, {"DELETE", "", v.remove, 404}} {
			if got := c.send(step.method, v.api, step.body, "memento_site", "").Code; got != step.status {
				t.Fatalf("%s %s got %d; want %d", step.method, v.api, got, step.status)
			}
			c.expect("GET", v.media, "", step.image)
		}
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
	// An update keeps the poster unless it asks to drop it, and says why a
	// new one is refused.
	c.login()
	const edit = "/private/favorites/1"
	c.expect("PUT", edit, `{"name":"Renamed"}`, 200)
	for body, want := range map[string]string{
		`{"image_base64":null,"image_url":"https://example.org/a.jpg"}`: "只能提供一个",
		`{"image_base64":null,"image_url":null}`:                        "只能提供一个",
		`{"image_base64":"PHN2Zy8+"}`:                                   "只支持 JPEG",
		`{"image_base64":"?"}`:                                          "Base64",
		`{"image_url":"http://127.0.0.1/a.jpg"}`:                        "无法下载",
	} {
		if got := c.expect("PUT", edit, body, 400); !strings.Contains(got, want) {
			t.Errorf("%s: %s", body, got)
		}
	}
	large := httpx.Marshal(httpx.Object{"image_base64": base64.StdEncoding.EncodeToString([]byte(png + strings.Repeat("x", 10<<20)))})
	if !strings.Contains(c.expect("PUT", edit, large, 400), "超过 10 MiB") {
		t.Error("oversized poster without a reason")
	}
	if c.expect("GET", path, "", 200) != png {
		t.Fatal("poster changed")
	}
	if !strings.Contains(c.expect("PUT", edit, `{"image_base64":null}`, 200), `"has_image":false`) {
		t.Fatal("poster kept")
	}
	c.expect("GET", path, "", 404)
	c.expect("GET", "/favorites/1", "", 200)
	c.expect("POST", "/private/favorites", `{"type":"movie","name":"No poster","image_base64":null}`, 400)
	if !strings.Contains(c.expect("POST", "/private/favorites", `{"type":"movie","name":"No poster"}`, 400), "缺少海报") {
		t.Error("missing poster without a reason")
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
