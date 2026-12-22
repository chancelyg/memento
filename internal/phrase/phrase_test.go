package phrase

import (
	"reflect"
	"testing"
)

func TestSourceParts(t *testing.T) {
	for source, want := range map[string][]Part{
		"":                          nil,
		"《瓦尔登湖》梭罗":                  {{Text: "《瓦尔登湖》梭罗"}},
		"https://example.org/a":     {{"example.org", "https://example.org/a"}},
		"见（https://example.org/a）。": {{Text: "见（"}, {"example.org", "https://example.org/a"}, {Text: "）。"}},
		"javascript:alert(1)":       {{Text: "javascript:alert(1)"}},
		"https://u:p@example.org":   {{Text: "https://u:p@example.org"}},
	} {
		if got := (Phrase{Source: source}).SourceParts(); !reflect.DeepEqual(got, want) {
			t.Errorf("%q: %v", source, got)
		}
	}
}

func TestExcerpt(t *testing.T) {
	if got := (Phrase{Body: "一二\n三四五"}).Excerpt(4); got != "一二 三…" {
		t.Error(got)
	}
	if got := (Phrase{Body: "短句"}).Excerpt(4); got != "短句" {
		t.Error(got)
	}
}
