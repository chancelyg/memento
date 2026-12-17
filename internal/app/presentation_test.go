package app

import (
	"strings"
	"testing"
)

func TestHomepageAndThreads(t *testing.T) {
	c := setup(t)
	c.content()
	home := c.expect("GET", "/", "", 200)
	if strings.Contains(home, "/media/home.jpg") || strings.Contains(home, "/p/refs") || !strings.Contains(home, "/p/notes") {
		t.Fatal("home selection")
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
