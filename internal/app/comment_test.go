package app

import (
	"fmt"
	"strings"
	"testing"

	"github.com/chancelyg/memento/internal/httpx"
)

func TestCommentContact(t *testing.T) {
	c := setup(t)
	c.content()
	const path = "/p/posts/comments"
	for _, bad := range []string{
		`"site":"http://guest.example"`, `"site":"javascript:alert(1)"`, `"site":"https://"`, `"site":"https://u:p@guest.example"`,
		`"site":"https://guest.example/` + strings.Repeat("a", 200) + `"`,
		`"email":"guest"`, `"email":"Guest <guest@mail.example>"`,
	} {
		c.expect("POST", path, `{"author":"guest","body":"x",`+bad+`}`, 400)
	}
	c.expect("POST", path, `{"body":"nameless","site":"https://guest.example"}`, 400)
	c.expect("POST", path, `{"author":"guest","body":"hello","site":"https://guest.example/me","email":"guest@mail.example"}`, 201)
	c.expect("POST", path, `{"author":"plain","body":"no contact","site":"","email":""}`, 201)

	c.login()
	admin := c.expect("GET", "/admin", "", 200)
	if !strings.Contains(admin, `href="mailto:guest@mail.example"`) || !strings.Contains(admin, `href="https://guest.example/me"`) {
		t.Fatal("contact missing in moderation")
	}
	c.expect("POST", "/private/comments/1", `{"status":"approved"}`, 200)
	c.expect("POST", "/private/comments/2", `{"status":"approved"}`, 200)
	// The owner is signed by the site, whatever the form says.
	c.expect("POST", path, `{"body":"owner","site":"https://other.example","email":"other@mail.example"}`, 201)
	c.cookie = nil

	page := c.expect("GET", "/p/posts", "", 200)
	if !strings.Contains(page, `<a href="https://guest.example/me" rel="nofollow ugc noopener"><strong>guest</strong></a>`) || !strings.Contains(page, "<strong>plain</strong>") {
		t.Fatal("signature links")
	}
	home := c.expect("GET", "/", "", 200)
	if !strings.Contains(home, "<strong>guest</strong>") || strings.Contains(home, "guest.example") {
		t.Fatal("home digest nests a link")
	}
	api := c.send("GET", "/api/comments", "", "memento_comments", "").Body.String()
	if !strings.Contains(api, `"site":"https://guest.example/me"`) {
		t.Fatal("site missing in API")
	}
	for name, body := range map[string]string{"page": page, "home": home, "api": api} {
		if strings.Contains(body, "mail.example") || strings.Contains(body, "other.example") {
			t.Fatal("contact leaked to", name)
		}
	}
}

func TestCommentLimits(t *testing.T) {
	c := setup(t)
	c.content()
	const path = "/p/posts/comments"
	send := func(i, status int) {
		t.Helper()
		c.expect("POST", path, fmt.Sprintf(`{"author":"guest","body":"message %d"}`, i), status)
	}
	for i := range 3 {
		send(i, 201)
	}
	send(3, 429)
	c.login()
	for i := range 5 {
		c.expect("POST", path, fmt.Sprintf(`{"body":"owner %d"}`, i), 201)
	}
	session := c.cookie
	c.cookie = nil

	// A full queue refuses visitors until the owner has moderated.
	_, err := c.a.DB.Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i<197)
 INSERT INTO comments(slug,author,body,status,owner,created) SELECT 'posts','x','x','pending',0,'2025-01-01' FROM n`)
	httpx.Check(err)
	send(4, 503)
	c.cookie = session
	c.expect("POST", path, `{"body":"still open to the owner"}`, 201)
	c.expect("POST", "/private/comments/1", `{"status":"rejected"}`, 200)
	c.cookie = nil
	send(4, 429)
}
