package app

import (
	"encoding/json"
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
	if ld := schema(t, c.expect("GET", "/", "", 200)); ld["@type"] != "WebSite" || ld["name"] != "Memento" {
		t.Fatalf("home schema: %v", ld)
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
	if !strings.Contains(sitemap, "/p/posts</loc><lastmod>2026-06-12</lastmod>") || !regexp.MustCompile(`<url><loc>[^<]+/</loc></url>`).MatchString(sitemap) || !strings.Contains(sitemap, "/p/locked</loc>") {
		t.Fatal(sitemap)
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
