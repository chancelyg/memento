package phrase

import (
	"reflect"
	"strings"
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
	if got := rendered("**一二**\n三四五").Excerpt(4); got != "一二 三…" {
		t.Error(got)
	}
	if got := rendered("短句").Excerpt(4); got != "短句" {
		t.Error(got)
	}
}

func rendered(body string) Phrase {
	p := Phrase{Body: body}
	p.render()
	return p
}

func TestRender(t *testing.T) {
	for body, want := range map[string]string{
		"一\n二\n\n三":                                         "<p>一<br>\n二</p>\n<p>三</p>\n",
		"**粗** `a<b` <b>x</b>":                              "<p><strong>粗</strong> <code>a&lt;b</code> &lt;b&gt;x&lt;/b&gt;</p>\n",
		"<script>alert(1)</script>":                         "<p>&lt;script&gt;alert(1)&lt;/script&gt;</p>\n",
		"# 标题":                                              "<p><strong>标题</strong></p>\n",
		"上文\n---":                                           "<p>上文</p>\n<hr>\n",
		"上\n\n    缩进\n\t再缩进":                                "<p>上</p>\n<p>缩进<br>\n再缩进</p>\n",
		"- 甲\n\n      深":                                    "<ul>\n<li>\n<p>甲</p>\n<p>深</p>\n</li>\n</ul>\n",
		"    缩进":                                            "<p>缩进</p>\n",
		"[a]: https://a.example":                            "<p>[a]: <a href=\"https://a.example\" rel=\"noreferrer\">https://a.example</a></p>\n",
		"[x](javascript:alert(1))":                          "<p><a href=\"\" rel=\"noreferrer\">x</a></p>\n",
		"见 https://a.example/b，好":                           "<p>见 <a href=\"https://a.example/b\" rel=\"noreferrer\">https://a.example/b</a>，好</p>\n",
		"![<图>](https://a.example/b.png)":                   "<p><a href=\"https://a.example/b.png\" rel=\"noreferrer\">&lt;图&gt; ↗</a></p>\n",
		"[![](https://a.example/b.png)](https://a.example)": "<p><a href=\"https://a.example\" rel=\"noreferrer\">图片 ↗</a></p>\n",
	} {
		if got := string(rendered(body).HTML); got != want {
			t.Errorf("%q:\n got %q\nwant %q", body, got, want)
		}
	}
	if got := rendered("**a** \\* &amp; [b](https://a.example \"t>\")").Text; got != "a * & b" {
		t.Error(got)
	}
	// Text is never blank, so a page always has a title.
	if got := rendered("---").Text; got != "---" {
		t.Error(got)
	}
}

func TestScale(t *testing.T) {
	long := strings.Repeat("字", 40)
	for body, want := range map[string]string{
		long:               "large",
		"**" + long + "**": "large",
		"[" + long + "](https://example.org/a/long/address)": "large",
		long + "字":              "medium",
		strings.Repeat(long, 3): "medium",
		strings.Repeat(long, 4): "text",
		"- 短":                   "text",
		"> 短":                   "text",
		"# 短":                   "text",
	} {
		if got := rendered(body).Scale; got != want {
			t.Errorf("%q: %s", body, got)
		}
	}
}
