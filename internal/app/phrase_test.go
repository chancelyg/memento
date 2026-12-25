package app

import (
	"fmt"
	"strings"
	"testing"

	"github.com/chancelyg/memento/internal/httpx"
)

func TestPhrases(t *testing.T) {
	c := setup(t)
	api := func(method, path, body string, status int) string {
		t.Helper()
		w := c.send(method, "/api/phrases"+path, body, "memento_site", "")
		if w.Code != status {
			t.Fatalf("%s %s got %d; want %d: %s", method, path, w.Code, status, w.Body)
		}
		return w.Body.String()
	}
	for _, target := range []string{"/api/phrases", "/api/phrases/1", "/private/phrases"} {
		c.expect("GET", target, "", 401)
	}
	c.expect("POST", "/api/phrases", `{"body":"x"}`, 401)
	c.expect("POST", "/private/phrases", `{"body":"x"}`, 401)

	for _, bad := range []string{`{}`, `{"body":"  "}`, `{"body":"x","other":1}`, `{"body":"x","private":"yes"}`, `{"body":"x","created_at":"2024-01-02"}`,
		httpx.Marshal(httpx.Object{"body": strings.Repeat("测", 5001)}), httpx.Marshal(httpx.Object{"body": "x", "source": strings.Repeat("测", 501)})} {
		api("POST", "", bad, 400)
	}
	// An imported phrase keeps its time and is dated in the site's zone.
	old := api("POST", "", `{"body":" 旧句\r\n第二行 <b> ","source":"书 https://book.example/a","created_at":"2024-01-01T20:00:00Z"}`, 201)
	if field(old, "body") != "旧句\n第二行 <b>" || field(old, "created_at") != "2024-01-01T20:00:00.000Z" || field(old, "updated_at") != field(old, "created_at") {
		t.Fatal(old)
	}
	api("POST", "", `{"body":"secret words","source":"hidden source","private":true}`, 201)
	api("POST", "", httpx.Marshal(httpx.Object{"body": strings.Repeat("测", 5000)}), 201)

	// Repeating a request returns the phrase it already made.
	if again := api("POST", "", `{"body":"旧句\n第二行 <b>"}`, 409); field(again, "id") != "1" || !strings.Contains(again, `"success":false`) {
		t.Fatal(again)
	}
	api("PUT", "/2", `{"body":"旧句\n第二行 <b>"}`, 409)
	api("PUT", "/1", `{"created_at":"2020-01-01T00:00:00Z"}`, 400)
	api("PUT", "/1", `{}`, 400)
	api("PUT", "/99", `{"private":true}`, 404)

	list := c.expect("GET", "/phrases", "", 200)
	if !strings.Contains(list, `<time datetime="2024-01-02"><strong>02</strong> 2024-01</time>`) || !strings.Contains(list, "第二行 &lt;b&gt;") || !strings.Contains(list, `<a href="https://book.example/a" title="https://book.example/a" rel="noreferrer">book.example ↗</a>`) || strings.Contains(list, "更新于") {
		t.Fatal("public list")
	}
	if strings.Contains(list, `id="phrase-new"`) || strings.Contains(list, "data-phrase-edit") || strings.Contains(list, `id="phrase-edit"`) {
		t.Fatal("owner controls shown to visitors")
	}
	for _, target := range []string{"/", "/phrases", "/phrases?q=secret", "/phrases?q=hidden", "/search?q=secret", "/rss.xml", "/sitemap.xml"} {
		if body := c.expect("GET", target, "", 200); strings.Contains(body, "secret words") || strings.Contains(body, "hidden source") {
			t.Fatal("private phrase leaked to", target)
		}
	}
	c.expect("GET", "/phrases/2", "", 404)
	c.expect("GET", "/phrases/x", "", 404)
	single := c.expect("GET", "/phrases/1", "", 200)
	if !strings.Contains(single, "<title>旧句 第二行 &lt;b&gt; · ") || !strings.Contains(single, `rel="canonical"`) {
		t.Fatal("single page")
	}
	if !strings.Contains(c.expect("GET", "/", "", 200), `href="/phrases/1"`) {
		t.Fatal("home")
	}
	if field(api("GET", "?q=SECRET", "", 200), "total") != "1" || field(api("GET", "", "", 200), "total") != "3" {
		t.Fatal("api list")
	}

	// Changing who can see a phrase does not revise it; changing its text does.
	if v := api("PUT", "/1", `{"private":true}`, 200); field(v, "updated_at") != field(old, "updated_at") || field(v, "private") != "true" {
		t.Fatal(v)
	}
	c.expect("GET", "/phrases/1", "", 404)
	if v := api("PUT", "/1", `{"source":"新来源","private":false}`, 200); field(v, "updated_at") == field(old, "updated_at") || field(v, "body") != field(old, "body") {
		t.Fatal(v)
	}
	if !strings.Contains(c.expect("GET", "/phrases/1", "", 200), "更新于") {
		t.Fatal("revision date")
	}

	c.login()
	page := c.expect("GET", "/phrases", "", 200)
	if !strings.Contains(page, `id="phrase-new"`) || !strings.Contains(page, "secret words") || !strings.Contains(page, `aria-label="仅自己可见"`) {
		t.Fatal("owner page")
	}
	if !strings.Contains(c.expect("GET", "/phrases/2", "", 200), "noindex") {
		t.Fatal("private page indexed")
	}
	c.expect("POST", "/private/phrases", `{"body":"from the page"}`, 201)
	csrf := c.csrf
	c.csrf = "wrong"
	c.expect("DELETE", "/private/phrases/1", "", 403)
	c.csrf = csrf
	c.expect("DELETE", "/private/phrases/1", "", 204)
	c.expect("DELETE", "/private/phrases/1", "", 404)
	c.expect("GET", "/phrases/1", "", 404)
}

func TestPhrasePages(t *testing.T) {
	c := setup(t)
	for i := range 21 {
		_, err := c.a.DB.Exec("INSERT INTO phrases(body,source,private,created_at,updated_at) VALUES(?,'',?,?,?)", fmt.Sprintf("line-%02d.", i), i == 5, fmt.Sprintf("2025-01-%02dT00:00:00.000Z", i+1), "2025-01-01T00:00:00.000Z")
		httpx.Check(err)
	}
	// Twenty public phrases fill one page: a private one must not show in the count.
	first := c.expect("GET", "/phrases", "", 200)
	if strings.Contains(first, "?page=2") || strings.Index(first, "line-20.") > strings.Index(first, "line-19.") {
		t.Fatal("visitor pages")
	}
	c.login()
	if !strings.Contains(c.expect("GET", "/phrases", "", 200), "?page=2") || !strings.Contains(c.expect("GET", "/phrases?page=2", "", 200), "line-00.") {
		t.Fatal("owner pages")
	}
}

func TestPhraseMarkdown(t *testing.T) {
	c := setup(t)
	body := "**先问 Why**\n\n- 甲\n- 乙\n\n<script>x</script>"
	w := c.send("POST", "/api/phrases", httpx.Marshal(httpx.Object{"body": body}), "memento_site", "")
	// The API keeps the Markdown; only pages show it rendered.
	if w.Code != 201 || field(w.Body.String(), "body") != body {
		t.Fatal(w.Code, w.Body)
	}
	page := c.expect("GET", "/phrases/1", "", 200)
	if !strings.Contains(page, "<strong>先问 Why</strong>") || !strings.Contains(page, "<li>甲</li>") || !strings.Contains(page, `data-scale="text"`) || !strings.Contains(page, "<title>先问 Why 甲 乙") || strings.Contains(page, "<script>x") {
		t.Fatal(page)
	}
	// Nothing to say under a phrase, nothing printed.
	if strings.Contains(page, "<footer>") {
		t.Fatal("empty footer")
	}
	if home := c.expect("GET", "/", "", 200); !strings.Contains(home, `<p class="excerpt">先问 Why`) || strings.Contains(home, "**先问") {
		t.Fatal("home")
	}
}
