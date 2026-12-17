package setting

import (
	"testing"
)

func TestNavigation(t *testing.T) {
	for _, s := range []string{"home home diary", "unknown diary", "posts notes", "home diary <script>"} {
		if ValidNavigation(s) {
			t.Error(s)
		}
	}
	if !ValidNavigation(Navigation) || !ValidNavigation("") {
		t.Error("default navigation")
	}
}
