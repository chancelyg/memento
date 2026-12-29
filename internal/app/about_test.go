package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chancelyg/memento/internal/httpx"
)

// page writes one Markdown file into the content source.
func (c *client) page(file, head, body string) {
	c.t.Helper()
	name := filepath.Join(c.a.Content.Dir, "content", file)
	httpx.Check(os.MkdirAll(filepath.Dir(name), 0700))
	httpx.Check(os.WriteFile(name, []byte("---\ntitle: about\ndate: 2025-02-20\n"+head+"---\n"+body), 0600))
}

// restart opens the same data directory again, as after an upgrade. The
// session is stored, so a signed-in client stays signed in.
func (c *client) restart() *client {
	c.t.Helper()
	a, err := openApp(c.a.Content.Dir)
	httpx.Check(err)
	c.t.Cleanup(func() { a.DB.Close() })
	return &client{t: c.t, a: a, h: a.Router(), cookie: c.cookie, csrf: c.csrf}
}

func TestAboutTakeover(t *testing.T) {
	c := setup(t)
	c.content()
	if strings.Contains(c.expect("GET", "/", "", 200), `href="/p/about"`) {
		t.Fatal("link without a page")
	}
	c.page("pages/关于.md", "slug: about\n", "\n从仓库来的介绍\n")
	// An upgraded site finds the page in the tree it published before.
	httpx.Check(c.a.Content.Update(""))
	_, err := c.a.DB.Exec("UPDATE config SET site=json_remove(site,'$.about','$.about_date')")
	httpx.Check(err)
	c = c.restart()
	body := c.expect("GET", "/p/about", "", 200)
	if !strings.Contains(body, "从仓库来的介绍") || !strings.Contains(body, "<h1>关于</h1>") || !strings.Contains(body, "更新于 <time>2025-02-20</time>") {
		t.Fatal("not taken over")
	}
	if !strings.Contains(c.expect("GET", "/", "", 200), `href="/p/about"`) {
		t.Fatal("no link")
	}
	if !strings.Contains(c.expect("GET", "/search?q=仓库来的", "", 200), "/p/about") || !strings.Contains(c.expect("GET", "/sitemap.xml", "", 200), "/p/about</loc><lastmod>2025-02-20<") || strings.Contains(c.expect("GET", "/rss.xml", "", 200), "/p/about") {
		t.Fatal("search, sitemap or feed")
	}
	c.expect("GET", "/p/pages", "", 404)
	c.expect("POST", "/p/about/comments", `{"body":"hi","author":"guest"}`, 201)

	// From now on only the admin changes it; a refresh names what it skips.
	c.page("pages/关于.md", "slug: about\n", "仓库里的新版本")
	c.login()
	if admin := c.expect("GET", "/admin", "", 200); !strings.Contains(admin, "从仓库来的介绍</textarea>") || !strings.Contains(admin, `id="panel-about"`) || !strings.Contains(admin, "留空则不显示关于页面") {
		t.Fatal("editor is empty")
	}
	if reply := c.expect("POST", "/private/refresh", "", 200); !strings.Contains(reply, "pages/关于.md") || !strings.Contains(reply, "pages/pages.md") {
		t.Fatal(reply)
	}
	if !strings.Contains(c.expect("GET", "/admin", "", 200), "<code>pages/关于.md</code>") {
		t.Fatal("skipped files not listed")
	}
	c.expect("PUT", "/private/settings/about", `{"body":"## 新标题\r\n\r\n后台写的"}`, 204)
	// Other settings keep it.
	c.expect("PUT", "/private/settings/site", `{"slogan":"x"}`, 200)
	c = c.restart()
	if body = c.expect("GET", "/p/about", "", 200); !strings.Contains(body, "后台写的") || strings.Contains(body, "仓库") {
		t.Fatal("saved page lost")
	}

	// Removing it is final: the file in the repository does not come back.
	c.expect("PUT", "/private/settings/about", `{"body":"  "}`, 204)
	c.expect("GET", "/p/about", "", 404)
	c = c.restart()
	c.page("notes/new.md", "slug: new\n", "x")
	httpx.Check(c.a.Content.Update(""))
	c.expect("GET", "/p/about", "", 404)
}

func TestAboutNeverExposesProtectedPages(t *testing.T) {
	for _, head := range []string{"password: secret\n", "draft: true\n"} {
		c := setup(t)
		c.content()
		c.page("pages/a.md", "slug: about\n"+head, "secret-text")
		httpx.Check(c.a.Content.Update(""))
		c.expect("GET", "/p/about", "", 404)
		if c.a.Settings.Site().About != nil {
			t.Fatal("taken over", head)
		}
	}
}

// A page written by a release that already kept it in the admin is shown as is.
func TestAboutStoredEarlier(t *testing.T) {
	c := setup(t)
	c.content()
	c.page("pages/关于.md", "slug: about\n", "仓库里的")
	httpx.Check(c.a.Content.Update(""))
	_, err := c.a.DB.Exec("UPDATE config SET site=json_set(site,'$.about','早先写的','$.about_date','2025-12-18')")
	httpx.Check(err)
	c = c.restart()
	if page := c.expect("GET", "/p/about", "", 200); !strings.Contains(page, "早先写的") || !strings.Contains(page, "2025-12-18") {
		t.Fatal("stored page lost")
	}
}

func TestAboutEditor(t *testing.T) {
	c := setup(t)
	c.content()
	const api = "/private/settings/about"
	c.expect("PUT", api, `{"body":"x"}`, 401)
	c.expect("POST", api+"/preview", `{"body":"x"}`, 401)
	c.login()
	html := c.expect("POST", api+"/preview", `{"body":"**粗** <script>alert(1)</script> [a](javascript:alert(1))"}`, 200)
	if !strings.Contains(html, `strong`) || strings.Contains(html, "script\\u003ealert") || strings.Contains(html, "javascript:") {
		t.Fatal(html)
	}
	c.expect("GET", "/p/about", "", 404)
	if !strings.Contains(c.expect("PUT", api, `{"body":"![x](.assets/a.png)"}`, 400), "不支持本地图片") {
		t.Fatal("image refusal without a reason")
	}
	if !strings.Contains(c.expect("PUT", api, `{"body":"`+strings.Repeat("字", 10001)+`"}`, 400), "1 万字") {
		t.Fatal("length refusal without a reason")
	}
	c.expect("PUT", api, `{"body":"`+strings.Repeat("字", 10000)+`"}`, 204)

	// An article cannot share the address, whichever came first.
	before := c.a.Content.Current().Revision
	c.page("notes/me.md", "slug: about\n", "an article")
	if reply := c.expect("POST", "/private/refresh", "", 409); !strings.Contains(reply, "notes/me.md") || c.a.Content.Current().Revision != before {
		t.Fatal(reply)
	}
	c.expect("PUT", api, `{"body":""}`, 204)
	c.expect("POST", "/private/refresh", "", 200)
	if !strings.Contains(c.expect("PUT", api, `{"body":"x"}`, 400), "notes/me.md") || !strings.Contains(c.expect("GET", "/p/about", "", 200), "an article") {
		t.Fatal("page took an article's address")
	}
}
