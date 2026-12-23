package setting

import "testing"

func TestParseTracker(t *testing.T) {
	for raw, want := range map[string]string{
		"/u/script.js":                     `<script async src="/u/script.js"></script>`,
		" https://stats.example/s.js?a&b ": `<script async src="https://stats.example/s.js?a&amp;b"></script>`,
		`<script defer src="https://stats.example/script.js" data-website-id="94db-1"></script>`:                                                    `<script async src="https://stats.example/script.js" data-website-id="94db-1"></script>`,
		`<!-- Analytics --><script type="text/javascript" defer src='https://s.example/b.js' data-cf-beacon='{"token": "x"}'></script><!-- End -->`: `<script async src="https://s.example/b.js" data-cf-beacon="{&#34;token&#34;: &#34;x&#34;}"></script>`,
		`<SCRIPT TYPE="module" SRC="/s.js?a=1&amp;b=2" crossorigin="anonymous"></SCRIPT>`:                                                           `<script async src="/s.js?a=1&amp;b=2" type="module" crossorigin="anonymous"></script>`,
	} {
		got, err := ParseTracker(raw, "http://blog.example")
		if err != nil || string(got.Tag()) != want {
			t.Errorf("%s: got %s, %v", raw, got.Tag(), err)
		}
	}
	for raw, origin := range map[string]string{"/s.js": "", "http://blog.example/s.js": "", "https://blog.example/s.js": "https://blog.example", "https://s.example:8443/s.js": "https://s.example:8443"} {
		if got, err := ParseTracker(raw, "http://blog.example"); err != nil || got.Origin != origin {
			t.Errorf("%s: origin %q, %v", raw, got.Origin, err)
		}
	}
	if got, err := ParseTracker(" ", ""); err != nil || got.Src != "" {
		t.Error("empty", got, err)
	}
	for _, raw := range []string{
		"script.js", "//stats.example/s.js", "http://stats.example/s.js", "javascript:alert(1)", "https://u:p@stats.example/s.js",
		"https://a.example;script-src/s.js", "https://*/s.js", "text", "<script></script>", `<script>alert(1)</script>`,
		`<script src="/a.js">alert(1)</script>`, `<script src="/a.js"></script><script src="/b.js"></script>`,
		`<script src="/a.js" onload="x()"></script>`, `<script src="/a.js"></script><img src="/x">`, `<img src="/a.js">`, `<script src="`,
	} {
		if got, err := ParseTracker(raw, "http://blog.example"); err == nil {
			t.Errorf("accepted %s as %s", raw, got.Tag())
		}
	}
}
