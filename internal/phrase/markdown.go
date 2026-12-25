package phrase

import (
	"bytes"
	"html"
	"html/template"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	renderer "github.com/yuin/goldmark/renderer/html"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"

	"github.com/chancelyg/memento/internal/httpx"
)

// Phrases are often pasted, so syntax that would swallow or restyle ordinary
// text is left out: HTML and link definitions show as written, indented lines
// are not code and a line of dashes does not turn the text above into a title.
var md = goldmark.New(
	goldmark.WithParser(parser.NewParser(
		parser.WithBlockParsers(
			util.Prioritized(parser.NewThematicBreakParser(), 200),
			util.Prioritized(parser.NewListParser(), 300),
			util.Prioritized(parser.NewListItemParser(), 400),
			util.Prioritized(parser.NewATXHeadingParser(), 600),
			util.Prioritized(parser.NewFencedCodeBlockParser(), 700),
			util.Prioritized(parser.NewBlockquoteParser(), 800),
			util.Prioritized(paragraphs{parser.NewParagraphParser()}, 1000),
		),
		parser.WithInlineParsers(
			util.Prioritized(parser.NewCodeSpanParser(), 100),
			util.Prioritized(parser.NewLinkParser(), 200),
			util.Prioritized(parser.NewAutoLinkParser(), 300),
			util.Prioritized(parser.NewEmphasisParser(), 500),
		),
	)),
	goldmark.WithExtensions(extension.GFM),
	goldmark.WithRendererOptions(renderer.WithHardWraps()),
)

// paragraphs takes indented lines too: with no code block to claim them, the
// parser would drop them.
type paragraphs struct{ parser.BlockParser }

func (paragraphs) CanAcceptIndentedLine() bool { return true }

var tag = regexp.MustCompile(`<[^>]*>`)

// render fills in what readers see: HTML, Text without markup, and Scale.
func (p *Phrase) render() {
	src := []byte(p.Body)
	doc := md.Parser().Parse(text.NewReader(src))
	// The shorter a phrase, the larger it is printed, unless it has structure:
	// lists, quotes and headings only read well at the size of text.
	plain := true
	for n := doc.FirstChild(); n != nil; n = n.NextSibling() {
		plain = plain && n.Kind() == ast.KindParagraph
	}
	var headings, images []ast.Node
	httpx.Check(ast.Walk(doc, func(n ast.Node, enter bool) (ast.WalkStatus, error) {
		if enter {
			switch n.Kind() {
			case ast.KindHeading:
				headings = append(headings, n)
			case ast.KindImage:
				images = append(images, n)
				return ast.WalkSkipChildren, nil
			case ast.KindLink, ast.KindAutoLink:
				n.SetAttributeString("rel", []byte("noreferrer"))
			}
		}
		return ast.WalkContinue, nil
	}))
	// Images become links, never implicit outbound requests.
	for _, n := range images {
		label := strings.TrimSpace(string(n.Text(src)))
		if label == "" {
			label = "图片"
		}
		var shown ast.Node = ast.NewString([]byte(html.EscapeString(label + " ↗")))
		if !linked(n) {
			link := ast.NewLink()
			link.Destination = n.(*ast.Image).Destination
			link.SetAttributeString("rel", []byte("noreferrer"))
			link.AppendChild(link, shown)
			shown = link
		}
		n.Parent().ReplaceChild(n.Parent(), n, shown)
	}
	// A phrase has no outline: headings are bold paragraphs.
	for _, n := range headings {
		strong := ast.NewEmphasis(2)
		for n.FirstChild() != nil {
			strong.AppendChild(strong, n.FirstChild())
		}
		para := ast.NewParagraph()
		para.AppendChild(para, strong)
		n.Parent().ReplaceChild(n.Parent(), n, para)
	}
	var buf bytes.Buffer
	httpx.Check(md.Renderer().Render(&buf, src, doc))
	p.HTML = template.HTML(buf.String())
	p.Text = strings.TrimSpace(html.UnescapeString(tag.ReplaceAllString(buf.String(), "")))
	if p.Text == "" {
		p.Text = p.Body
	}
	p.Scale = "text"
	if n := utf8.RuneCountInString(p.Text); plain && n <= 40 {
		p.Scale = "large"
	} else if plain && n <= 120 {
		p.Scale = "medium"
	}
}

func linked(n ast.Node) bool {
	for n = n.Parent(); n != nil; n = n.Parent() {
		if n.Kind() == ast.KindLink {
			return true
		}
	}
	return false
}
