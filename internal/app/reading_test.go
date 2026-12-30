package app

import (
	"bytes"
	"image"
	"image/png"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBannerOverride(t *testing.T) {
	c := setup(t)
	c.content()
	const api = "/private/settings/banner"
	const media = "/media/home.jpg"
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 12, 5))); err != nil {
		t.Fatal(err)
	}
	data := buf.String() + "private-metadata"
	if c.send("PUT", api, data, "memento_site", "").Code != 401 {
		t.Fatal("key cannot replace session")
	}
	c.login()
	saved := c.csrf
	c.csrf = ""
	c.expect("PUT", api, data, 403)
	c.csrf = saved
	c.expect("PUT", api, data, 204)
	if c.expect("GET", media, "", 200) != buf.String() {
		t.Fatal("image not re-encoded")
	}
	if !strings.Contains(c.expect("PUT", api, "not an image", 400), "只支持 JPEG 或 PNG") {
		t.Fatal("refusal without a reason")
	}
	c.expect("PUT", api, buf.String()[:26], 400)
	res := c.send("GET", media, "", "", "")
	if res.Header().Get("Cache-Control") != "public, no-cache" {
		t.Fatalf("unversioned banner cache: %q", res.Header().Get("Cache-Control"))
	}
	rev := c.a.Settings.BannerVersion()
	if got := c.send("GET", media+"?v="+rev, "", "", "").Header().Get("Cache-Control"); got != "public, max-age=31536000, immutable" {
		t.Fatalf("versioned banner cache: %q", got)
	}
	if got := c.send("GET", media+"?v=stale", "", "", "").Header().Get("Cache-Control"); got != "public, no-cache" {
		t.Fatalf("stale banner cache: %q", got)
	}
	r := httptest.NewRequest("GET", media, nil)
	r.Header.Set("If-None-Match", res.Header().Get("ETag"))
	w := httptest.NewRecorder()
	c.h.ServeHTTP(w, r)
	if res.Header().Get("ETag") == "" || w.Code != 304 {
		t.Fatal("banner revalidation", w.Code)
	}
	c.expect("DELETE", api, "", 204)
	c.expect("GET", media, "", 404)
}

func TestCachingAndConditionalScripts(t *testing.T) {
	c := setup(t)
	c.content()

	// Public pages omit diary/admin-only vendor scripts; diary and admin load them.
	for _, p := range []string{"/", "/posts", "/p/posts", "/favorites", "/phrases"} {
		body := c.expect("GET", p, "", 200)
		for _, script := range []string{"flatpickr.min.js", "date-picker.min.js", "select.min.js"} {
			if strings.Contains(body, script) {
				t.Fatalf("%s unexpectedly loaded %s", p, script)
			}
		}
		if !strings.Contains(body, "/assets/site.js?v=") {
			t.Fatalf("%s missing site.js", p)
		}
	}
	c.login()
	for _, p := range []string{"/diary", "/admin"} {
		body := c.expect("GET", p, "", 200)
		for _, script := range []string{"flatpickr.min.js", "date-picker.min.js", "select.min.js"} {
			if !strings.Contains(body, script) {
				t.Fatalf("%s missing %s", p, script)
			}
		}
	}

	// Versioned static assets and site icon are immutable; unversioned revalidate.
	home := c.expect("GET", "/", "", 200)
	const prefix = `/assets/site.js?v=`
	at := strings.Index(home, prefix)
	if at < 0 {
		t.Fatal("missing versioned site.js")
	}
	ver := home[at+len(prefix):]
	ver = ver[:strings.IndexByte(ver, '"')]
	if got := c.send("GET", "/assets/site.js?v="+ver, "", "", "").Header().Get("Cache-Control"); got != "public, max-age=31536000, immutable" {
		t.Fatalf("versioned asset cache: %q", got)
	}
	if got := c.send("GET", "/assets/site.js", "", "", "").Header().Get("Cache-Control"); got != "public, max-age=3600" {
		t.Fatalf("unversioned asset cache: %q", got)
	}

	var iconBuf bytes.Buffer
	if err := png.Encode(&iconBuf, image.NewRGBA(image.Rect(0, 0, 16, 16))); err != nil {
		t.Fatal(err)
	}
	iconRes := c.expect("PUT", "/private/settings/icon", iconBuf.String(), 200)
	iconURL := field(iconRes, "icon")
	if got := c.send("GET", iconURL, "", "", "").Header().Get("Cache-Control"); got != "public, max-age=31536000, immutable" {
		t.Fatalf("versioned icon cache: %q", got)
	}
	if got := c.send("GET", "/media/icon.png", "", "", "").Header().Get("Cache-Control"); got != "public, no-cache" {
		t.Fatalf("unversioned icon cache: %q", got)
	}

	// Public article media with matching ?v= is immutable; protected media stays private, no-cache.
	dir := filepath.Join(c.a.Content.Dir, "content", "posts")
	if err := os.MkdirAll(filepath.Join(dir, ".assets"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".assets", "pic.png"), iconBuf.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "pic.md"), []byte("---\ntitle: pic\nslug: pic\ndate: 2026-06-12\n---\n![p](.assets/pic.png)\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "secretpic.md"), []byte("---\ntitle: secretpic\nslug: secretpic\ndate: 2026-06-12\npassword: pw\n---\n![p](.assets/pic.png)\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := c.a.Content.Update(""); err != nil {
		t.Fatal(err)
	}
	picTag := strings.Trim(c.a.Content.Current().BySlug["pic"].Files["posts/.assets/pic.png"], `"`)
	if got := c.send("GET", "/media/pic/posts/.assets/pic.png?v="+picTag, "", "", "").Header().Get("Cache-Control"); got != "public, max-age=31536000, immutable" {
		t.Fatalf("versioned public article media cache: %q", got)
	}
	if got := c.send("GET", "/media/pic/posts/.assets/pic.png", "", "", "").Header().Get("Cache-Control"); got != "public, no-cache" {
		t.Fatalf("unversioned public article media cache: %q", got)
	}
	secTag := strings.Trim(c.a.Content.Current().BySlug["secretpic"].Files["posts/.assets/pic.png"], `"`)
	if got := c.send("GET", "/media/secretpic/posts/.assets/pic.png?v="+secTag, "", "", "").Header().Get("Cache-Control"); got != "private, no-cache" {
		t.Fatalf("protected article media must not be immutable: %q", got)
	}
}

func TestReadingAndOffline(t *testing.T) {
	c := setup(t)
	c.content()
	dir := filepath.Join(c.a.Content.Dir, "content", "posts")
	for _, flag := range []string{"column", "pinned"} {
		data := "---\ntitle: " + flag + "\nslug: " + flag + "\ndate: 2016-02-03\n" + flag + ": true\n---\n## Heading\n\n![test](https://img.example/test.png)\n"
		if err := os.WriteFile(filepath.Join(dir, flag+".md"), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := c.a.Content.Update(""); err != nil {
		t.Fatal(err)
	}
	posts := c.expect("GET", "/posts", "", 200)
	if strings.Count(posts, "/p/column") != 1 || !strings.Contains(posts, "置顶") || strings.Index(posts, "/p/pinned") > strings.Index(posts, "/p/posts") {
		t.Fatal("column and pinned ordering")
	}
	if strings.Contains(c.expect("GET", "/notes", "", 200), "<pre>") {
		t.Fatal("rendered entire note")
	}
	note := c.expect("GET", "/p/notes", "", 200)
	if strings.Contains(note, "<aside>") || !strings.Contains(note, "uninterrupted") {
		t.Fatal("empty note sidebar")
	}
	doc := c.send("GET", "/p/column", "", "", "")
	if strings.Contains(doc.Body.String(), `src="https://`) || !strings.Contains(doc.Body.String(), `href="https://img.example/test.png"`) || !strings.Contains(doc.Header().Get("Content-Security-Policy"), "img-src 'self' data:;") {
		t.Fatal("outbound request")
	}
	c.login()
	for _, style := range []string{"ink", "night", "color"} {
		c.expect("PUT", "/private/settings/site", `{"code_style":"`+style+`"}`, 200)
		if !strings.Contains(c.expect("GET", "/p/posts", "", 200), `data-code="`+style+`"`) {
			t.Fatal("style not applied")
		}
	}
	for _, bad := range []string{`{"code_style":"bogus"}`, `{"icon":"https://remote.example/i"}`, `{"csp":"maybe"}`} {
		c.expect("PUT", "/private/settings/site", bad, 400)
	}
}

func TestReplyContextOnlyWhenPublic(t *testing.T) {
	c := setup(t)
	c.content()
	_, err := c.a.DB.Exec(`INSERT INTO comments(slug,parent,author,body,status,owner,created) VALUES
 ('posts',NULL,'Ada','<img onerror=bad> original','approved',0,'2025-02-02'),
 ('posts',1,'Bo','answer','approved',0,'2025-02-03')`)
	if err != nil {
		t.Fatal(err)
	}
	doc := c.expect("GET", "/p/posts", "", 200)
	for _, want := range []string{"回复</small><strong>Ada", "quotation", "&lt;img onerror=bad&gt; original", "?comments=1#c1"} {
		if !strings.Contains(doc, want) {
			t.Fatal(want)
		}
	}
	for _, statement := range []string{"UPDATE comments SET status='rejected' WHERE id=1", "UPDATE comments SET status='approved',slug='locked' WHERE id=1"} {
		if _, err := c.a.DB.Exec(statement); err != nil {
			t.Fatal(err)
		}
		for _, path := range []string{"/", "/p/posts"} {
			body := c.expect("GET", path, "", 200)
			if strings.Contains(body, "Ada") || strings.Contains(body, "original") || strings.Contains(body, "#c1") {
				t.Fatal("leaked parent")
			}
		}
	}
}
