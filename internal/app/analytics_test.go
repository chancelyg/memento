package app

import (
	"strings"
	"testing"

	"github.com/chancelyg/memento/internal/httpx"
)

func TestAnalyticsScript(t *testing.T) {
	c := setup(t)
	c.content()
	const (
		api      = "/private/settings/site"
		local    = `<script defer src="/u/script.js" data-website-id="id-1"></script>`
		external = `<script defer src="https://stats.example/s.js" data-website-id="id-2"></script>`
	)
	c.login()
	cookie := c.cookie
	save := func(status int, fields httpx.Object) string {
		t.Helper()
		c.cookie = cookie
		defer func() { c.cookie = nil }()
		return c.expect("PUT", api, httpx.Marshal(fields), status)
	}
	// visit reads a page as a visitor and returns its script tag and policy.
	visit := func(path string) (bool, string) {
		t.Helper()
		res := c.send("GET", path, "", "", "")
		if res.Code != 200 {
			t.Fatal(path, res.Code)
		}
		return strings.Contains(res.Body.String(), "data-website-id="), res.Header().Get("Content-Security-Policy")
	}
	c.cookie = nil
	_, strict := visit("/")

	// A script on this site needs no change to the policy.
	save(200, httpx.Object{"beacon": local, "csp": "on"})
	for _, path := range []string{"/", "/p/posts", "/p/locked"} {
		if on, csp := visit(path); !on || csp != strict {
			t.Fatal("local script", path, on, csp)
		}
	}
	for _, path := range []string{"/login", "/search"} {
		if on, _ := visit(path); on {
			t.Fatal("tracked", path)
		}
	}

	// One from another site is refused until the policy is switched off.
	if !strings.Contains(save(400, httpx.Object{"beacon": external}), "CSP") {
		t.Fatal("no reason given")
	}
	save(400, httpx.Object{"beacon": external, "csp": "on"})
	save(200, httpx.Object{"beacon": external, "csp": "off"})
	on, csp := visit("/p/posts")
	if !on || csp != strict+"; script-src 'self' https://stats.example; connect-src 'self' https:" {
		t.Fatal("external script", on, csp)
	}
	for _, path := range []string{"/p/locked", "/login", "/search"} {
		if on, csp := visit(path); on || csp != strict {
			t.Fatal("external script on", path)
		}
	}
	c.cookie = cookie
	for _, path := range []string{"/", "/p/posts", "/p/locked", "/diary"} {
		if on, csp := visit(path); on || csp != strict {
			t.Fatal("owner's visit", path)
		}
	}
	if !strings.Contains(c.expect("GET", "/admin", "", 200), `id="csp-risk" data-variant="destructive" >`) {
		t.Fatal("no standing warning")
	}
	save(400, httpx.Object{"csp": "on"})

	// Empty means no script and the strict policy, whatever the switch says.
	save(200, httpx.Object{"beacon": ""})
	if on, csp := visit("/"); on || csp != strict {
		t.Fatal("empty", on, csp)
	}
	save(200, httpx.Object{"csp": "on"})
	save(400, httpx.Object{"beacon": "<script>alert(1)</script>"})
}
