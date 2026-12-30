package content

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"math"
	"net/url"
	"os"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/text"
	"gopkg.in/yaml.v3"

	"github.com/chancelyg/memento/internal/httpx"
	"github.com/chancelyg/memento/internal/media"
)

// Kinds are the content directories, in the order they are read.
var Kinds = []string{"posts", "notes", "refs"}

const maxArticle = 4 << 20

// maxPassword limits a reading password, in bytes.
const maxPassword = 72

// Article is one published Markdown file. Only the rendered text is kept in
// memory; images stay on disk in the published tree.
type Article struct {
	Title      string   `yaml:"title"`
	Slug       string   `yaml:"slug"`
	Date       string   `yaml:"date"`
	Updated    string   `yaml:"update_date"`
	Summary    string   `yaml:"summary"`
	Categories []string `yaml:"categories"`
	Pinned     bool     `yaml:"pinned"`
	Column     bool     `yaml:"column"`
	Default    bool     `yaml:"default"`
	Cover      string   `yaml:"cover"`
	Raw        bool     `yaml:"raw"`
	Draft      bool     `yaml:"draft"`

	// Password is the reading password as written in the front matter; empty
	// for public articles. It never leaves the server.
	Password string `yaml:"-"`

	// Modified is the file's modification time in the published tree: the
	// source file's for a local directory, the last commit's for a repository.
	Modified time.Time `yaml:"-"`

	Kind string        `yaml:"-"`
	File string        `yaml:"-"` // path inside the published tree
	Body string        `yaml:"-"`
	HTML template.HTML `yaml:"-"`
	TOC  []heading     `yaml:"-"`
	// Minutes is the estimated reading time, at least one.
	Minutes int    `yaml:"-"`
	Image   string `yaml:"-"` // cover: absolute URL or media path
	// Files maps each image the article references to its ETag. Only these
	// files are served for the article.
	Files map[string]string `yaml:"-"`
}

type heading struct {
	ID, Text string
	Level    int
}

func (p *Article) URL() string { return "/p/" + p.Slug }

// Protected reports whether reading the article needs its password. Such an
// article is listed like any other; only its body is gated.
func (p *Article) Protected() bool { return p.Password != "" }

// Revised is the date the article declares as its last change: update_date
// when given, otherwise the publication date.
func (p *Article) Revised() string {
	if p.Updated != "" {
		return p.Updated
	}
	return p.Date
}

// MediaURL is the address of a file inside the published tree.
func (p *Article) MediaURL(file string) string {
	return "/media/" + p.Slug + "/" + (&url.URL{Path: file}).EscapedPath()
}

func (p *Article) Topic() string {
	if len(p.Categories) > 0 {
		return p.Categories[0]
	}
	return "其他"
}

type Index struct {
	Posts    []*Article
	BySlug   map[string]*Article
	Root     string // published tree on disk
	Revision string
	Ignored  []string // files in the retired pages directory, not published
}

var (
	frontMatter = regexp.MustCompile(`\A---\r?\n((?s:.*?)\r?\n)?---\r?\n`)
	slugRE      = regexp.MustCompile(`^[\pL\pN][\pL\pN_.-]{0,159}$`)
	md          = goldmark.New(goldmark.WithExtensions(extension.GFM))
)

// image resolves a local reference relative to the article and records it.
// When dims is non-nil, parsed pixel dimensions are cached by file path.
func (p *Article) image(root, ref string, dims map[string][2]int) (string, [2]int, error) {
	if p.Slug == AboutSlug && p.File == "" {
		return "", [2]int{}, fmt.Errorf("「关于」不支持本地图片：%s", ref)
	}
	file := path.Join(path.Dir(p.File), ref)
	if !fs.ValidPath(file) || file == "." {
		return "", [2]int{}, fmt.Errorf("图片路径越界：%s", ref)
	}
	mediaURL := func() string {
		dest := p.MediaURL(file)
		if p.Password == "" {
			if ver := strings.Trim(p.Files[file], `"`); ver != "" {
				dest += "?v=" + ver
			}
		}
		return dest
	}
	if _, ok := p.Files[file]; ok {
		var size [2]int
		if dims != nil {
			size = dims[file]
		}
		return mediaURL(), size, nil
	}
	f, err := os.OpenInRoot(root, file)
	if err != nil {
		return "", [2]int{}, fmt.Errorf("找不到图片：%s", ref)
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, media.MaxImage+1))
	if err != nil || media.Raster(b) == "" {
		return "", [2]int{}, fmt.Errorf("不是可用的图片（最大 10 MiB）：%s", ref)
	}
	sum := sha256.Sum256(b)
	p.Files[file] = `"` + hex.EncodeToString(sum[:16]) + `"`
	var size [2]int
	if dims != nil {
		w, h := media.Dimensions(b)
		size = [2]int{w, h}
		dims[file] = size
	}
	return mediaURL(), size, nil
}

func local(u *url.URL) bool { return !u.IsAbs() && u.Host == "" && !strings.HasPrefix(u.Path, "/") }

// Reading speed for the estimate: characters of Chinese, Japanese or Korean,
// and words of other languages, per minute.
const (
	charsPerMinute = 400
	wordsPerMinute = 220
)

// minutes estimates how long the prose takes to read, rounded up.
func minutes(prose string) int {
	chars, words, inWord := 0, 0, false
	for _, r := range prose {
		switch {
		case unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul):
			chars++
			inWord = false
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			if !inWord {
				words++
			}
			inWord = true
		case r != '\'' && r != '’':
			inWord = false
		}
	}
	return max(1, int(math.Ceil(float64(chars)/charsPerMinute+float64(words)/wordsPerMinute)))
}

func (p *Article) render(root string, d *diagrams) error {
	src := []byte(p.Body)
	doc := md.Parser().Parse(text.NewReader(src))
	var remote []*ast.Image
	var plantuml []*ast.FencedCodeBlock
	var prose strings.Builder
	dims := map[string][2]int{}
	err := ast.Walk(doc, func(n ast.Node, enter bool) (ast.WalkStatus, error) {
		if !enter {
			return ast.WalkContinue, nil
		}
		if n.Type() == ast.TypeBlock {
			prose.WriteByte('\n')
		}
		switch node := n.(type) {
		case *ast.Text:
			// Code blocks keep their lines elsewhere, so they are not counted.
			prose.Write(node.Segment.Value(src))
			if node.SoftLineBreak() || node.HardLineBreak() {
				prose.WriteByte('\n')
			}
		case *ast.Paragraph:
			// A protected article's body is only for those who unlock it.
			if p.Summary == "" && p.Password == "" {
				words := []rune(strings.Join(strings.Fields(string(node.Text(src))), " "))
				p.Summary = string(words[:min(len(words), 140)])
			}
		case *ast.Heading:
			if p.Kind == "notes" {
				break
			}
			id := fmt.Sprintf("section-%d", len(p.TOC)+1)
			node.SetAttributeString("id", []byte(id))
			p.TOC = append(p.TOC, heading{id, string(node.Text(src)), node.Level})
		case *ast.FencedCodeBlock:
			// Protected articles never leave the server, not even as diagrams.
			if lang := string(node.Language(src)); (lang == "plantuml" || lang == "puml") && p.Password == "" {
				plantuml = append(plantuml, node)
			}
		case *ast.Image:
			u, err := url.Parse(string(node.Destination))
			if err != nil {
				return ast.WalkStop, fmt.Errorf("图片地址无效：%s", node.Destination)
			}
			if u.IsAbs() {
				if u.Scheme != "https" || p.Password != "" {
					return ast.WalkStop, fmt.Errorf("只允许本地图片或公开文章中的 HTTPS 图片：%s", node.Destination)
				}
				// Remote images become links, never implicit outbound requests.
				remote = append(remote, node)
				return ast.WalkSkipChildren, nil
			}
			node.SetAttributeString("loading", []byte("lazy"))
			node.SetAttributeString("decoding", []byte("async"))
			if !local(u) {
				return ast.WalkContinue, nil
			}
			dest, size, err := p.image(root, u.Path, dims)
			if err != nil {
				return ast.WalkStop, err
			}
			node.Destination = []byte(dest)
			if size[0] > 0 && size[1] > 0 {
				node.SetAttributeString("width", []byte(strconv.Itoa(size[0])))
				node.SetAttributeString("height", []byte(strconv.Itoa(size[1])))
			}
		}
		return ast.WalkContinue, nil
	})
	if err != nil {
		return err
	}
	p.Minutes = minutes(prose.String())
	for _, img := range remote {
		label := strings.TrimSpace(string(img.Text(src)))
		if label == "" {
			label = "外部图片"
		}
		link := ast.NewLink()
		link.Destination = img.Destination
		link.AppendChild(link, ast.NewString([]byte(label+" ↗")))
		img.Parent().ReplaceChild(img.Parent(), img, link)
	}
	for _, block := range plantuml {
		var code bytes.Buffer
		for i := 0; i < block.Lines().Len(); i++ {
			line := block.Lines().At(i)
			code.Write(line.Value(src))
		}
		// A diagram that cannot be rendered stays a code block.
		file := d.render(code.String())
		if file == "" {
			continue
		}
		p.Files[file] = `"` + strings.TrimSuffix(path.Base(file), ".svg") + `"`
		link := ast.NewLink()
		link.Destination = []byte(p.MediaURL(file))
		link.AppendChild(link, ast.NewString([]byte("PlantUML 图")))
		img := ast.NewImage(link)
		img.SetAttributeString("loading", []byte("lazy"))
		img.SetAttributeString("decoding", []byte("async"))
		para := ast.NewParagraph()
		para.AppendChild(para, img)
		block.Parent().ReplaceChild(block.Parent(), block, para)
	}
	var buf bytes.Buffer
	if err = md.Renderer().Render(&buf, src, doc); err != nil {
		return err
	}
	p.HTML = template.HTML(highlight(buf.String()))
	return nil
}

// read parses one Markdown file. It returns nil for drafts.
func read(root, file, kind string, d *diagrams) (*Article, error) {
	f, err := os.OpenInRoot(root, file)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, err
	}
	b, err := io.ReadAll(io.LimitReader(f, maxArticle+1))
	f.Close()
	if err != nil {
		return nil, err
	}
	if len(b) > maxArticle || !utf8.Valid(b) {
		return nil, errors.New("文件超过 4 MiB 或不是 UTF-8")
	}
	m := frontMatter.FindSubmatchIndex(b)
	if m == nil {
		return nil, errors.New("缺少以 --- 包围的文章头")
	}
	p := &Article{Kind: kind, File: file, Body: string(b[m[1]:]), Files: map[string]string{}, Modified: info.ModTime()}
	if m[2] >= 0 {
		dec := yaml.NewDecoder(bytes.NewReader(b[m[2]:m[3]]))
		// Unknown fields fail loudly, so a misspelled password or draft
		// can never publish an article by accident.
		dec.KnownFields(true)
		meta := struct {
			*Article `yaml:",inline"`
			Password yaml.Node `yaml:"password"`
		}{Article: p}
		if err = dec.Decode(&meta); err != nil && err != io.EOF {
			return nil, fmt.Errorf("文章头无效：%v", err)
		}
		if p.Password, err = password(meta.Password); err != nil {
			return nil, err
		}
	}
	if p.Draft {
		return nil, nil
	}
	switch {
	case !slugRE.MatchString(p.Slug):
		return nil, errors.New("slug 为空或含有不允许的字符")
	case strings.TrimSpace(p.Title) == "":
		return nil, errors.New("缺少 title")
	case !httpx.Date(p.Date) || p.Updated != "" && !httpx.Date(p.Updated):
		return nil, errors.New("日期应为 YYYY-MM-DD")
	}
	if err = p.render(root, d); err != nil {
		return nil, err
	}
	if p.Cover != "" {
		if httpx.WebURL(p.Cover) {
			p.Image = p.Cover
		} else if p.Image, _, err = p.image(root, p.Cover, nil); err != nil {
			return nil, err
		}
	}
	return p, nil
}

// password returns the reading password exactly as written, so unquoted 0123
// or 2026-01-01 work too. A field left empty is an error rather than a public
// article. Errors never repeat the value.
func password(n yaml.Node) (string, error) {
	if n.IsZero() {
		return "", nil
	}
	if n.Kind != yaml.ScalarNode || n.Tag == "!!null" || strings.TrimSpace(n.Value) == "" {
		return "", errors.New("password 不能为空，且只能是一个值")
	}
	if len(n.Value) > maxPassword || strings.ContainsAny(n.Value, "\r\n") {
		return "", fmt.Errorf("password 只能有一行，最多 %d 个字节", maxPassword)
	}
	return n.Value, nil
}

// parse reads a published tree. d renders PlantUML blocks; nil keeps them as code.
func parse(root, rev string, d *diagrams) (*Index, error) {
	idx := &Index{Root: root, Revision: rev, BySlug: map[string]*Article{}}
	for _, kind := range Kinds {
		entries, err := os.ReadDir(path.Join(root, kind))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, e := range entries {
			if !e.Type().IsRegular() || !strings.HasSuffix(e.Name(), ".md") {
				continue
			}
			file := kind + "/" + e.Name()
			p, err := read(root, file, kind, d)
			if err != nil {
				return nil, fmt.Errorf("%s：%w", file, err)
			}
			if p == nil {
				continue
			}
			if other := idx.BySlug[p.Slug]; other != nil {
				return nil, fmt.Errorf("%s：slug %s 与 %s 重复", file, p.Slug, other.File)
			}
			idx.BySlug[p.Slug] = p
			idx.Posts = append(idx.Posts, p)
		}
	}
	entries, err := os.ReadDir(path.Join(root, retired))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	for _, e := range entries {
		if e.Type().IsRegular() && strings.HasSuffix(e.Name(), ".md") {
			idx.Ignored = append(idx.Ignored, retired+"/"+e.Name())
		}
	}
	sort.Slice(idx.Posts, func(i, j int) bool {
		x, y := idx.Posts[i], idx.Posts[j]
		if x.Date == y.Date {
			return x.Slug < y.Slug
		}
		return x.Date > y.Date
	})
	return idx, nil
}
