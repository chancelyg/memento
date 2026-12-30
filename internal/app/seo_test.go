package app

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var ldScript = regexp.MustCompile(`<script type="application/ld\+json">(.*?)</script>`)

func schema(t *testing.T, page string) map[string]any {
	t.Helper()
	m := ldScript.FindStringSubmatch(page)
	if m == nil {
		return nil
	}
	var v map[string]any
	if err := json.Unmarshal([]byte(m[1]), &v); err != nil {
		t.Fatalf("schema: %v: %s", err, m[1])
	}
	return v
}

func TestSearchMetadata(t *testing.T) {
	c := setup(t)
	c.content()

	post := c.expect("GET", "/p/posts", "", 200)
	for _, want := range []string{
		`<meta property="og:type" content="article">`,
		`<meta property="article:published_time" content="2026-06-12T00:00:00&#43;08:00">`, // html/template escapes +
		`<meta property="article:tag" content="Go">`,
		`<meta property="og:site_name" content="Memento">`,
		`<meta name="twitter:card" content="summary">`,
	} {
		if !strings.Contains(post, want) {
			t.Fatalf("article lacks %s", want)
		}
	}
	ld := schema(t, post)
	if ld["@type"] != "BlogPosting" || ld["headline"] != "文章 posts" || ld["datePublished"] != "2026-06-12T00:00:00+08:00" || ld["keywords"] != "Go" {
		t.Fatalf("article schema: %v", ld)
	}
	if author, _ := ld["author"].(map[string]any); author["name"] != "admin" || !strings.HasSuffix(ld["url"].(string), "/p/posts") {
		t.Fatalf("article schema: %v", ld)
	}

	c.login()
	c.expect("PUT", "/private/settings/about", `{"body":"关于本站"}`, 204)
	c.expect("DELETE", "/session", "", 204)
	c.cookie, c.csrf = nil, ""
	about := c.expect("GET", "/p/about", "", 200)
	if ld := schema(t, about); ld["@type"] != "WebPage" || !strings.Contains(about, `og:type" content="website"`) || strings.Contains(about, "article:published_time") {
		t.Fatalf("page schema: %v", ld)
	}
	home := c.expect("GET", "/", "", 200)
	if ld := schema(t, home); ld["@type"] != "WebSite" || ld["name"] != "Memento" {
		t.Fatalf("home schema: %v", ld)
	}
	for _, want := range []string{
		`<title>Memento</title>`,
		`<meta property="og:title" content="Memento">`,
		`<meta name="twitter:card" content="summary">`,
	} {
		if !strings.Contains(home, want) {
			t.Fatalf("home lacks %s", want)
		}
	}
	// Uploading a homepage banner upgrades homepage and fallback article cards to summary_large_image.
	var banner bytes.Buffer
	if err := png.Encode(&banner, image.NewRGBA(image.Rect(0, 0, 16, 4))); err != nil {
		t.Fatal(err)
	}
	if got := c.send("PUT", "/api/settings/banner", banner.String(), "memento_site", "").Code; got != 204 {
		t.Fatalf("upload banner: %d", got)
	}
	for _, p := range []string{"/", "/p/posts"} {
		if !strings.Contains(c.expect("GET", p, "", 200), `<meta name="twitter:card" content="summary_large_image">`) {
			t.Fatalf("%s with banner must use summary_large_image", p)
		}
	}
	// A locked article shares its title but no structured description.
	if page := c.expect("GET", "/p/locked", "", 200); schema(t, page) != nil || !strings.Contains(page, `og:title" content="文章 locked`) || strings.Contains(page, "locked-body") {
		t.Fatal("locked article metadata")
	}
	// Private pages describe nothing.
	for _, p := range []string{"/login", "/search?q=body"} {
		if page := c.expect("GET", p, "", 200); schema(t, page) != nil || strings.Contains(page, "og:type") {
			t.Fatal(p)
		}
	}
	if !strings.Contains(c.expect("GET", "/archive?page=2", "", 200), `/archive?page=2">`) {
		t.Fatal("later list pages must be their own canonical")
	}

	sitemap := c.expect("GET", "/sitemap.xml", "", 200)
	if !strings.Contains(sitemap, "/p/posts</loc><lastmod>2026-06-12</lastmod>") || !regexp.MustCompile(`<url><loc>[^<]+/</loc></url>`).MatchString(sitemap) || !strings.Contains(sitemap, "/p/locked</loc>") || !strings.Contains(sitemap, "/p/refs</loc>") {
		t.Fatal(sitemap)
	}

	// RSS excludes refs and about, uses the site timezone, and includes atom/category metadata.
	rss := c.expect("GET", "/rss.xml", "", 200)
	for _, want := range []string{
		`xmlns:atom="http://www.w3.org/2005/Atom"`,
		`<atom:link href="http://example.com/rss.xml" rel="self" type="application/rss+xml"/>`,
		`<lastBuildDate>Fri, 12 Jun 2026 00:00:00 +0800</lastBuildDate>`,
		`<guid isPermaLink="true">http://example.com/p/posts</guid>`,
		`<pubDate>Fri, 12 Jun 2026 00:00:00 +0800</pubDate>`,
		`<category>长文</category><category>Go</category>`,
		`/p/notes</link>`,
	} {
		if !strings.Contains(rss, want) {
			t.Fatalf("rss lacks %s:\n%s", want, rss)
		}
	}
	if strings.Contains(rss, "/p/refs") || strings.Contains(rss, "/p/about") {
		t.Fatalf("rss must exclude refs and about: %s", rss)
	}

	// Feeds support ETag revalidation and HEAD with empty body.
	for _, p := range []string{"/rss.xml", "/sitemap.xml", "/robots.txt"} {
		res := c.send("GET", p, "", "", "")
		etag := res.Header().Get("ETag")
		if etag == "" || res.Header().Get("Cache-Control") != "public, no-cache" {
			t.Fatalf("%s headers: %v", p, res.Header())
		}
		r := httptest.NewRequest("GET", p, nil)
		r.Header.Set("If-None-Match", etag)
		w := httptest.NewRecorder()
		c.h.ServeHTTP(w, r)
		if w.Code != 304 {
			t.Fatalf("%s 304 got %d", p, w.Code)
		}
		head := c.send("HEAD", p, "", "", "")
		if head.Code != 200 || head.Header().Get("ETag") != etag || head.Body.Len() != 0 {
			t.Fatalf("HEAD %s got %d len=%d", p, head.Code, head.Body.Len())
		}
	}

	// RSS caps output at 30 items.
	postsDir := filepath.Join(c.a.Content.Dir, "content", "posts")
	for i := 1; i <= 35; i++ {
		slug := fmt.Sprintf("extra-%02d", i)
		date := fmt.Sprintf("2026-07-%02d", (i-1)%28+1)
		if err := os.WriteFile(filepath.Join(postsDir, slug+".md"), []byte("---\ntitle: "+slug+"\nslug: "+slug+"\ndate: "+date+"\n---\nbody\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := c.a.Content.Update(""); err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(c.expect("GET", "/rss.xml", "", 200), "<item>"); got != 30 {
		t.Fatalf("rss item count: got %d, want 30", got)
	}

	// Reading answers HEAD; write handlers still refuse it.
	for _, p := range []string{"/", "/p/posts", "/sitemap.xml", "/robots.txt", "/rss.xml", "/assets/site.js"} {
		c.expect("HEAD", p, "", 200)
	}
	c.expect("HEAD", "/p/missing", "", 404)
	for _, p := range []string{"/api/favorites", "/private/diaries", "/session", "/api/health", "/media/home.jpg"} {
		if code := c.send("HEAD", p, "", "", "").Code; code != 404 && code != 405 {
			t.Fatalf("HEAD %s got %d", p, code)
		}
	}
}
