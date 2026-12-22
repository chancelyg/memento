package app

import (
	"database/sql"
	"encoding/base32"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chancelyg/memento/internal/web"

	"golang.org/x/crypto/bcrypt"

	"github.com/chancelyg/memento/internal/auth"
	"github.com/chancelyg/memento/internal/config"
	"github.com/chancelyg/memento/internal/database"
	"github.com/chancelyg/memento/internal/httpx"
	"github.com/chancelyg/memento/internal/setting"
)

type client struct {
	t      *testing.T
	a      *web.Server
	h      http.Handler
	cookie *http.Cookie
	csrf   string
}

func setup(t *testing.T) *client {
	t.Helper()
	dir := t.TempDir()
	hash, e := bcrypt.GenerateFromPassword([]byte("test"), bcrypt.MinCost)
	httpx.Check(e)
	cfg := config.Security{Username: "admin", Hash: string(hash), TOTP: base32.StdEncoding.EncodeToString(make([]byte, 20)), Zone: "Asia/Shanghai", TTL: 7, PermitDays: 1, Secret: config.Token()}
	db, e := database.Open(dir, true)
	httpx.Check(e)
	_, e = db.Exec("INSERT INTO config VALUES(1,?,?)", httpx.Marshal(cfg), httpx.Marshal(setting.Site{Name: "Memento", Nickname: "admin"}))
	httpx.Check(e)
	// Every key is valid for all of /api/; the names only keep tests readable.
	for _, name := range []string{"diaries", "favorites", "site", "refresh", "comments"} {
		_, e = db.Exec("INSERT INTO api_keys(name,prefix,digest,created) VALUES(?,?,?,0)", name, name, auth.Digest(auth.KeyPrefix+name))
		httpx.Check(e)
	}
	httpx.Check(db.Close())
	a, e := openApp(dir)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { a.DB.Close() })
	return &client{t: t, a: a, h: a.Router()}
}

// origin is the address httptest requests are sent to.
const origin = "http://example.com"

func (c *client) cfg() config.Security { return c.a.Config.Get() }

func (c *client) set(change func(*config.Security)) {
	c.t.Helper()
	httpx.Check(c.a.Config.Update(func(s *config.Security, _ *sql.Tx) error { change(s); return nil }))
}

func (c *client) send(method, path, body, key, version string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set("Origin", origin)
	if c.cookie != nil {
		r.AddCookie(c.cookie)
		r.Header.Set("X-CSRF-Token", c.csrf)
	}
	if key != "" {
		r.Header.Set("X-API-Key", key)
	}
	if version != "" {
		r.Header.Set("If-Match", version)
	}
	w := httptest.NewRecorder()
	c.h.ServeHTTP(w, r)
	return w
}

func (c *client) expect(method, path, body string, status int) string {
	c.t.Helper()
	w := c.send(method, path, body, "", "")
	if w.Code != status {
		c.t.Fatalf("%s %s got %d; want %d", method, path, w.Code, status)
	}
	return w.Body.String()
}

func field(raw, k string) string {
	var v struct{ Data map[string]any }
	httpx.Check(json.Unmarshal([]byte(raw), &v))
	return fmt.Sprint(v.Data[k])
}

func (c *client) challenge() string {
	return field(c.expect("POST", "/session", `{"username":"admin","password":"test"}`, 200), "challenge")
}

func (c *client) login() string {
	code := auth.OTP(c.cfg().TOTP, time.Now().Unix()/30)
	res := c.send("POST", "/session", httpx.Marshal(httpx.Object{"challenge": c.challenge(), "code": code}), "", "")
	if res.Code != 200 {
		c.t.Fatal("login failed")
	}
	c.cookie = res.Result().Cookies()[0]
	c.csrf = field(res.Body.String(), "csrf_token")
	return code
}

func (c *client) content() {
	root := filepath.Join(c.a.Content.Dir, "content")
	for _, k := range []string{"posts", "notes", "refs", "pages", "drafts", "locked"} {
		kind := k
		meta := ""
		if k == "locked" {
			kind = "posts"
			meta = "password: article\nraw: true\n"
		}
		if k == "posts" {
			meta = "raw: true\n"
		}
		dir := filepath.Join(root, kind)
		httpx.Check(os.MkdirAll(dir, 0700))
		httpx.Check(os.WriteFile(filepath.Join(dir, k+".md"), []byte("---\nslug: "+k+"\ntitle: 文章 "+k+"\ndate: 2026-06-12\ncategories: [Go]\n"+meta+"---\n## 标题\n\n"+k+"-body\n\n~~~go\nx := 1\n~~~\n<script>alert(1)</script>"), 0600))
	}
	httpx.Check(c.a.Content.Update(""))
}

func TestPublic(t *testing.T) {
	c := setup(t)
	c.content()
	for _, p := range []string{"/", "/posts", "/notes", "/refs", "/search?q=body", "/rss.xml", "/robots.txt", "/sitemap.xml", "/archive", "/favorites", "/login", "/p/posts", "/p/locked", "/assets/site.js", "/assets/layout.css"} {
		body := c.expect("GET", p, "", 200)
		if strings.Contains(body, "locked-body") || strings.Contains(body, "drafts-body") || strings.Contains(body, "<script>alert") || strings.Contains(body, "ZgotmplZ") {
			t.Fatal(p)
		}
	}
	// A protected article is listed like any other; only its body is gated.
	for _, p := range []string{"/", "/posts", "/archive", "/rss.xml", "/sitemap.xml", "/search?q=文章+locked"} {
		if !strings.Contains(c.expect("GET", p, "", 200), "/p/locked") {
			t.Fatal("protected article missing from", p)
		}
	}
	// Its body is searchable, but results show the title only.
	if !strings.Contains(c.expect("GET", "/posts", "", 200), `<span class="lock" role="img" aria-label="加密文章"`) || !strings.Contains(c.expect("GET", "/search?q=locked-body", "", 200), "/p/locked") {
		t.Fatal("lock mark, or body not searchable")
	}
	c.expect("GET", "/p/locked/raw", "", 404)
	c.expect("GET", "/p/drafts", "", 404)
	c.expect("GET", "/p/notes/raw", "", 404)
	if raw := c.expect("GET", "/p/posts/raw", "", 200); !strings.HasPrefix(raw, "## 标题") || strings.Contains(raw, "slug:") {
		t.Fatal("raw source", raw)
	}
	if !strings.Contains(c.expect("GET", "/p/posts", "", 200), `href="/p/posts/raw"`) || strings.Contains(c.expect("GET", "/p/notes", "", 200), "/raw") {
		t.Fatal("raw button")
	}
	c.expect("POST", "/p/posts/comments", `{"body":"first","author":"guest"}`, 201)
	if strings.Contains(c.expect("GET", "/p/posts", "", 200), "first</p>") {
		t.Fatal("pending visible")
	}
	c.login()
	c.expect("POST", "/private/comments/1", `{"status":"approved"}`, 200)
	if !strings.Contains(c.expect("GET", "/p/locked", "", 200), "locked-body") || !strings.Contains(c.expect("GET", "/p/locked/raw", "", 200), "locked-body") {
		t.Fatal("gate")
	}
	if admin := c.expect("GET", "/admin", "", 200); !strings.Contains(admin, `aria-controls="panel-help"`) || !strings.Contains(admin, "<h1>写作指南</h1>") || !strings.Contains(admin, "<table>") {
		t.Fatal("writing guide")
	}
	c.expect("DELETE", "/session", "", 204)
	c.expect("GET", "/session", "", 401)
	if !strings.Contains(c.expect("GET", "/p/posts", "", 200), "first</p>") {
		t.Fatal("approval")
	}
	httpx.Check(os.WriteFile(filepath.Join(c.a.Content.Dir, "content/posts/posts.md"), []byte("bad"), 0600))
	if c.a.Content.Update("") == nil {
		t.Fatal("bad content accepted")
	}
	c.expect("GET", "/p/posts", "", 200)
}

func TestDiarySelectedDate(t *testing.T) {
	c := setup(t)
	c.login()
	const path = "/private/diaries"
	const leap = `{"content":"first","create_date":"2024-02-29"}`
	c.expect("POST", path, `{"content":"invalid","create_date":"2023-02-29"}`, 400)
	if field(c.expect("POST", path, leap, 201), "create_date") != "2024-02-29" {
		t.Fatal("selected date not saved")
	}
	c.expect("PATCH", path+"/1", `{"content":"edit","create_date":"2024-02-28"}`, 400)
	c.expect("POST", path, `{"content":"other","create_date":"2024-02-29"}`, 409)
	c.expect("POST", path, `{"content":"earlier","create_date":"2024-02-01"}`, 201)
	if field(c.expect("POST", path, `{"content":"next","create_date":""}`, 201), "create_date") != "2024-03-01" {
		t.Fatal("automatic date must follow the latest visible date")
	}
	c.expect("DELETE", path+"/1", "", 204)
	results := make(chan int, 2)
	for range 2 {
		go func() { results <- c.send("POST", path, leap, "", "").Code }()
	}
	a, b := <-results, <-results
	if !(a == 201 && b == 409 || a == 409 && b == 201) {
		t.Fatalf("concurrent reuse: %d, %d", a, b)
	}
}

func TestSessionsAndDiary(t *testing.T) {
	c := setup(t)
	d := "/private/diaries"
	payload := `{"content":"day%_"}`
	c.expect("GET", "/diary", "", 303)
	c.expect("POST", d, payload, 401)
	code := c.login()
	c.expect("POST", "/session", httpx.Marshal(httpx.Object{"challenge": c.challenge(), "code": code}), 401)
	c.expect("GET", "/api/diaries", "", 401)
	c.expect("POST", "/api/diaries", payload, 405)
	for _, p := range []string{"/diary", "/profile", "/admin", "/session"} {
		c.expect("GET", p, "", 200)
	}
	csrf := c.csrf
	c.csrf = ""
	c.expect("POST", d, payload, 403)
	c.csrf = csrf
	c.expect("POST", d, `{"content":"x","deleted_at":null}`, 400)
	first := c.expect("POST", d, payload, 201)
	second := c.expect("POST", d, payload, 201)
	day, e := time.Parse(time.DateOnly, field(first, "create_date"))
	httpx.Check(e)
	if field(second, "create_date") != day.AddDate(0, 0, 1).Format(time.DateOnly) {
		t.Fatal("sequence")
	}
	if field(c.expect("GET", d+"?q=%25_", "", 200), "total") != "2" {
		t.Fatal("search")
	}
	c.expect("PATCH", d+"/2", payload, 200)
	if c.send("DELETE", d+"/2", "", "", `"1"`).Code != 412 {
		t.Fatal("conflict")
	}
	c.expect("DELETE", d+"/2", "", 204)
	c.expect("DELETE", d+"/2", "", 404)
	if field(c.expect("POST", d, payload, 201), "create_date") != field(second, "create_date") {
		t.Fatal("reuse")
	}
	if c.send("GET", "/api/diaries", "", "memento_wrong", "").Code != 401 || c.send("GET", "/api/diaries", "", "memento_diaries", "").Code != 200 {
		t.Fatal("scope")
	}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Go(func() {
			if c.send("POST", d, payload, "", "").Code != 201 {
				t.Error("write failed")
			}
		})
	}
	wg.Wait()
	var n int
	httpx.Check(c.a.DB.QueryRow("SELECT count(distinct create_date) FROM diaries WHERE deleted_at IS NULL").Scan(&n))
	if n != 10 {
		t.Fatal(n)
	}
}

func TestFavorites(t *testing.T) {
	c := setup(t)
	p := "/api/favorites"
	payload := httpx.Marshal(httpx.Object{"name": "test", "type": "book", "image_base64": base64.StdEncoding.EncodeToString([]byte("\x89PNG\r\n\x1a\n")), "author": "me", "extra": httpx.Object{"pages": 20}})
	c.login()
	c.expect("POST", p, payload, 401)
	for _, bad := range []string{"", ",\"image_url\":\"http://127.0.0.1:1/\""} {
		if c.send("POST", p, `{"type":"movie","name":"x"`+bad+"}", "memento_favorites", "").Code != 400 {
			t.Fatal("invalid image")
		}
	}
	if c.send("POST", p, payload, "memento_favorites", "").Code != 201 {
		t.Fatal("create")
	}
	c.expect("PUT", "/private/favorites/1", `{"extra":{"pages":10}}`, 200)
	if !strings.Contains(c.expect("GET", p+"/1", "", 200), `"author":"me"`) {
		t.Fatal("merge")
	}
	c.expect("GET", p+"/1/image", "", 200)
	// A new entry is dated today in the site's zone, and the page says so.
	day := strings.TrimSpace(field(c.expect("GET", p+"/1", "", 200), "sort_date"))
	now := time.Now().In(c.a.Config.Zone())
	if day != now.Format(time.DateOnly) && day != now.Add(-time.Minute).Format(time.DateOnly) {
		t.Fatal("collection date", day)
	}
	if !strings.Contains(c.expect("GET", "/favorites/1", "", 200), "<dt>收藏日期</dt><dd>"+day) || !strings.Contains(c.expect("GET", "/admin", "", 200), "<time>"+day) {
		t.Fatal("collection date is not shown")
	}
	c.expect("GET", "/favorites", "", 200)
	c.expect("DELETE", "/private/favorites/1", "", 204)
}

func TestContactAndDateline(t *testing.T) {
	c := setup(t)
	c.content()
	if strings.Contains(c.expect("GET", "/", "", 200), "联系作者") {
		t.Fatal("empty contact shown")
	}
	c.login()
	for _, bad := range []string{"me", "javascript:alert(1)", "mailto:me@example.org", "Me <me@example.org>"} {
		c.expect("PUT", "/private/settings/site", httpx.Marshal(httpx.Object{"contact": bad}), 400)
	}
	c.expect("PUT", "/private/settings/site", `{"contact":"https://example.org/me"}`, 200)
	if !strings.Contains(c.expect("GET", "/", "", 200), `href="https://example.org/me"`) {
		t.Fatal("contact address")
	}
	c.expect("PUT", "/private/settings/site", `{"contact":"me@example.org"}`, 200)
	footer := c.expect("GET", "/p/posts", "", 200)
	last := 0
	for _, want := range []string{"<h1>文章 posts</h1>", "发布于 <time>2026-06-12</time>", "<span>Go</span>", "约 1 分钟", ">归档<", ">RSS ↗<", `href="mailto:me@example.org">联系作者 ↗<`, "回到顶部"} {
		at := strings.Index(footer[last:], want)
		if at < 0 {
			t.Fatal("missing or out of order:", want)
		}
		last += at
	}
	if strings.Contains(footer, "更新于") {
		t.Fatal("no update date was given")
	}
}
