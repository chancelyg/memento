package content

import (
	"html"
	"regexp"
	"strings"

	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"
)

// Only process Goldmark's escaped fenced blocks. A lexer that changes whitespace
// must not change what a reader gets from the copy button.
var fence = regexp.MustCompile(`(?s)(<pre><code class="language-([a-zA-Z0-9_.+#-]+)">)([^<]*)(</code></pre>)`)

func highlight(rendered string) string {
	return fence.ReplaceAllStringFunc(rendered, func(block string) string {
		m := fence.FindStringSubmatch(block)
		if len(m[3]) > 64<<10 {
			return block
		}
		lexer := lexers.Get(m[2])
		if lexer == nil {
			return block
		}
		source := html.UnescapeString(m[3])
		next, e := lexer.Tokenise(nil, source)
		if e != nil {
			return block
		}
		var plain, out strings.Builder
		out.WriteString(m[1])
		for tok := next(); tok != chroma.EOF; tok = next() {
			plain.WriteString(tok.Value)
			value := html.EscapeString(tok.Value)
			switch {
			case tok.Type.InCategory(chroma.Keyword):
				out.WriteString(`<span class="keyword">` + value + "</span>")
			case tok.Type.InCategory(chroma.Comment):
				out.WriteString(`<span class="remark">` + value + "</span>")
			case tok.Type.InCategory(chroma.Name):
				out.WriteString(`<span class="symbol">` + value + "</span>")
			case tok.Type.InCategory(chroma.Literal):
				out.WriteString(`<span class="literal">` + value + "</span>")
			default:
				out.WriteString(value)
			}
		}
		if plain.String() != source {
			return block
		}
		out.WriteString(m[4])
		return out.String()
	})
}
