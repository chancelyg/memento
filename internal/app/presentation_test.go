package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/chancelyg/memento/internal/httpx"
)

func TestHomepageAndThreads(t *testing.T) {
	c := setup(t)
	c.content()
	home := c.expect("GET", "/", "", 200)
	if strings.Contains(home, "/media/home.jpg") || strings.Contains(home, "/p/pages") || !strings.Contains(home, "/p/locked") || !strings.Contains(home, "/p/notes") {
		t.Fatal("home selection")
	}
	source, err := os.Stat(filepath.Join(c.a.Content.Dir, "content", "posts", "posts.md"))
	httpx.Check(err)
	if !c.a.Content.Current().BySlug["posts"].Modified.Equal(source.ModTime()) {
		t.Fatal("local source time not kept")
	}
	// Recently written follows the files' modification times, also after a restart.
	root := c.a.Content.Current().Root
	for i, file := range []string{"posts/posts.md", "notes/notes.md", "refs/refs.md"} {
		t := time.Date(2026, 1, 1+i, 0, 0, 0, 0, time.UTC)
		httpx.Check(os.Chtimes(filepath.Join(root, file), t, t))
	}
	httpx.Check(c.a.Content.Load())
	home = c.expect("GET", "/", "", 200)
	refs, notes, posts := strings.Index(home, `href="/p/refs"`), strings.Index(home, `href="/p/notes"`), strings.Index(home, `href="/p/posts"`)
	if refs < 0 || !(refs < notes && notes < posts) {
		t.Fatal("recent order", refs, notes, posts)
	}
	// The list shows the date it is ordered by; the article keeps its own.
	if !strings.Contains(home, "<time>2026-01-03</time>") || c.a.Content.Current().BySlug["refs"].Date == "2026-01-03" {
		t.Fatal("recent list date")
	}
	c.expect("GET", "/media/home.jpg", "", 404)
	for i := 1; i <= 31; i++ {
		var parent any
		if i == 31 {
			parent = 1
		}
		_, err := c.a.DB.Exec("INSERT INTO comments(slug,parent,author,body,status,owner,created) VALUES('posts',?,'','reply','approved',1,'2025-01-01T00:00:00Z')", parent)
		if err != nil {
			t.Fatal(err)
		}
	}
	home = c.expect("GET", "/", "", 200)
	if !strings.Contains(home, "《文章 posts》") || !strings.Contains(home, "<strong>"+c.a.Settings.Site().Name+"</strong>") || strings.Count(home, "class=\"excerpt\"") != 3 {
		t.Fatal("byline")
	}
	if !strings.Contains(c.expect("GET", "/p/posts", "", 200), "?comments=2#c1") || !strings.Contains(c.expect("GET", "/p/posts?comments=2", "", 200), "id=\"c1\"") {
		t.Fatal("reply target")
	}
}
