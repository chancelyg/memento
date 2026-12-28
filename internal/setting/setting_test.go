package setting

import (
	"testing"
)

func TestContactURL(t *testing.T) {
	for contact, want := range map[string]string{
		"":                       "",
		"https://example.org/me": "https://example.org/me",
		"me+blog@example.org":    "mailto:me+blog@example.org",
		"a?bcc=b@example.org":    "mailto:a%3Fbcc=b@example.org",
		"Me <me@example.org>":    "Me <me@example.org>",
	} {
		if got := (Site{Contact: contact}).ContactURL(); got != want {
			t.Errorf("%q: got %q, want %q", contact, got, want)
		}
	}
}

func TestNavigation(t *testing.T) {
	for _, s := range []string{"home home", "unknown", "home diary", "home <script>"} {
		if ValidNavigation(s) {
			t.Error(s)
		}
	}
	if !ValidNavigation(Navigation) || !ValidNavigation("") || !ValidNavigation("posts notes") {
		t.Error("default navigation")
	}
}
