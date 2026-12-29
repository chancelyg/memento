package app

import (
	"strings"
	"testing"
)

func TestAccountMenu(t *testing.T) {
	c := setup(t)
	c.content()
	// Stored by a version that still had the diary in the navigation.
	_, err := c.a.DB.Exec(`UPDATE config SET site=json_set(site,'$.navigation','posts diary home')`)
	if err != nil {
		t.Fatal(err)
	}
	c.expect("POST", "/p/posts/comments", `{"author":"guest","body":"hello"}`, 201)
	navigation := func(page string) string {
		_, rest, _ := strings.Cut(page, `<nav id="nav"`)
		nav, _, _ := strings.Cut(rest, "</nav>")
		return nav
	}

	page := c.expect("GET", "/", "", 200)
	for _, private := range []string{`id="account"`, `href="/diary"`, "/admin#", "data-pending"} {
		if strings.Contains(page, private) {
			t.Fatal("visitor sees", private)
		}
	}

	c.login()
	const badge = `<span class="badge" data-pending>1</span>`
	page = c.expect("GET", "/", "", 200)
	nav := navigation(page)
	if strings.Count(nav, `href="/diary"`) != 1 || strings.Index(nav, "首页") > strings.Index(nav, "日记") || !strings.Contains(nav, `href="/posts"`) || strings.Index(nav, "长文") > strings.Index(nav, "首页") || strings.Contains(nav, "短文") {
		t.Fatal("stored navigation", nav)
	}
	for _, want := range []string{"hi admin</span>" + badge, "留言审查" + badge, `href="/admin#navigation"`} {
		if !strings.Contains(page, want) {
			t.Fatal("menu lacks", want)
		}
	}
	// The diary is only in the navigation, the profile only in the site settings.
	if strings.Count(page, `href="/diary"`) != 1 || strings.Contains(page, `href="/profile"`) {
		t.Fatal("menu lists pages")
	}
	admin := c.expect("GET", "/admin", "", 200)
	if strings.Contains(admin, `data-key="diary"`) {
		t.Fatal("diary in the navigation editor")
	}
	for _, group := range adminPanelIDs(admin) {
		if !strings.Contains(page, `href="/admin#`+group+`"`) || !strings.Contains(admin, `aria-controls="panel-`+group+`"`) {
			t.Fatal("no entry for panel", group)
		}
	}

	c.expect("POST", "/private/comments/1", `{"status":"approved"}`, 200)
	if page = c.expect("GET", "/", "", 200); strings.Contains(page, badge) || strings.Count(page, "data-pending hidden></span>") != 2 {
		t.Fatal("count remains after moderation")
	}
}

// adminPanelIDs returns the name of every panel on the administration page.
func adminPanelIDs(page string) (ids []string) {
	for _, part := range strings.Split(page, `<section id="panel-`)[1:] {
		id, _, _ := strings.Cut(part, `"`)
		ids = append(ids, id)
	}
	return ids
}
