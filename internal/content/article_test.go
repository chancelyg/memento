package content

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, root, name, data string) {
	t.Helper()
	p := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}

const pngStub = "\x89PNG\r\n\x1a\n"

func TestParseRelativeImages(t *testing.T) {
	root := t.TempDir()
	var realPNG bytes.Buffer
	if err := png.Encode(&realPNG, image.NewNRGBA(image.Rect(0, 0, 64, 48))); err != nil {
		t.Fatal(err)
	}
	write(t, root, "posts/初夏 散步.md", "---\ntitle: 初夏\nslug: summer\ndate: 2026-06-12\ncategories: [生活]\ncover: .assets/a.png\n---\n![湖](.assets/a.png) ![再看](.assets/a.png) ![stub](.assets/stub.png) ![lost](/imgs/old.png) ![r](https://img.example/x.png)\n")
	write(t, root, "posts/秘密.md", "---\ntitle: 秘密\nslug: secret\ndate: 2026-06-12\npassword: pw\n---\n![密](.assets/a.png)\n")
	write(t, root, "posts/.assets/a.png", realPNG.String())
	write(t, root, "posts/.assets/stub.png", pngStub)
	write(t, root, "posts/.assets/unused.png", pngStub)
	idx, err := parse(root, "r1", nil)
	if err != nil {
		t.Fatal(err)
	}
	p := idx.BySlug["summer"]
	html := string(p.HTML)
	ver := strings.Trim(p.Files["posts/.assets/a.png"], `"`)
	wantURL := "/media/summer/posts/.assets/a.png?v=" + ver
	if ver == "" || strings.Count(html, `src="`+wantURL+`"`) != 2 || strings.Count(html, `width="64" height="48"`) != 2 {
		t.Fatal(html)
	}
	if !strings.Contains(html, `loading="lazy" decoding="async"`) || !strings.Contains(html, `src="/imgs/old.png" alt="lost" loading="lazy" decoding="async"`) || strings.Contains(html, `src="https://`) {
		t.Fatal(html)
	}
	if strings.Contains(html, `alt="stub" loading="lazy" decoding="async" width=`) {
		t.Fatal("stub image must not emit bogus dimensions:", html)
	}
	if len(p.Files) != 2 || p.Files["posts/.assets/a.png"] == "" || p.Image != wantURL || p.Topic() != "生活" {
		t.Fatal("references", p.Files, p.Image)
	}
	// Protected articles never expose a versioned public URL.
	sec := idx.BySlug["secret"]
	if strings.Contains(string(sec.HTML), "?v=") || !strings.Contains(string(sec.HTML), `src="/media/secret/posts/.assets/a.png"`) {
		t.Fatal("protected media url:", sec.HTML)
	}
}

func TestParseRejects(t *testing.T) {
	for name, doc := range map[string]string{
		"unknown field": "---\ntitle: a\nslug: a\ndate: 2026-01-01\npasword: x\n---\n",
		"missing image": "---\ntitle: a\nslug: a\ndate: 2026-01-01\n---\n![x](.assets/none.png)\n",
		"escape":        "---\ntitle: a\nslug: a\ndate: 2026-01-01\n---\n![x](../../etc/passwd)\n",
		"not image":     "---\ntitle: a\nslug: a\ndate: 2026-01-01\n---\n![x](note.txt)\n",
		"bad date":      "---\ntitle: a\nslug: a\ndate: 2026/01/01\n---\n",
		"no header":     "hello",
	} {
		root := t.TempDir()
		write(t, root, "notes/doc.md", doc)
		write(t, root, "notes/note.txt", "text")
		if _, err := parse(root, "r", nil); err == nil || !strings.Contains(err.Error(), "notes/doc.md") {
			t.Error(name, err)
		}
	}
	root := t.TempDir()
	write(t, root, "posts/a.md", "---\ntitle: a\nslug: same\ndate: 2026-01-01\n---\n")
	write(t, root, "notes/b.md", "---\ntitle: b\nslug: same\ndate: 2026-01-01\n---\n")
	write(t, root, "posts/c.md", "---\ntitle: c\nslug: c\ndate: 2026-01-01\ndraft: true\n---\n![x](missing.png)")
	if _, err := parse(root, "r", nil); err == nil || !strings.Contains(err.Error(), "重复") {
		t.Fatal(err)
	}
}

func TestMinutes(t *testing.T) {
	for _, c := range []struct {
		body string
		want int
	}{
		{"", 1},
		{strings.Repeat("字", 400), 1},
		{strings.Repeat("字", 401), 2},
		{strings.Repeat("word ", 440), 2},
		{strings.Repeat("one\n", 440), 2},
		{strings.Repeat("字", 200) + "\n\n" + strings.Repeat("it's ", 110), 1},
		{"短文\n\n```go\n" + strings.Repeat("字", 4000) + "\n```\n", 1},
	} {
		p := &Article{Body: c.body}
		if err := p.render("", nil); err != nil {
			t.Fatal(err)
		}
		if p.Minutes != c.want {
			t.Errorf("%.12q: got %d, want %d", c.body, p.Minutes, c.want)
		}
	}
}

func TestArticlePassword(t *testing.T) {
	doc := func(line string) (*Index, error) {
		root := t.TempDir()
		write(t, root, "posts/a.md", "---\ntitle: a\nslug: a\ndate: 2026-01-01\n"+line+"\n---\nbody\n")
		return parse(root, "r", nil)
	}
	// Unquoted values are taken as written, never as numbers or dates.
	for line, want := range map[string]string{
		"summary: x": "", "password: secret": "secret", "password: 0123": "0123", "password: 2026-01-01": "2026-01-01",
		"password: true": "true", `password: "a # b"`: "a # b", "password: '密码'": "密码",
	} {
		idx, err := doc(line)
		if err != nil || idx.BySlug["a"].Password != want {
			t.Error(line, err)
		}
	}
	for _, line := range []string{
		"password:", "password: ~", `password: ""`, `password: "  "`, "password: [hidden]", "password: {hidden: x}",
		`password: "hidden\nhidden"`, "password: " + strings.Repeat("hidden", 13), "password_hash: hidden", "password: hidden\npassword: hidden",
	} {
		if _, err := doc(line); err == nil || strings.Contains(err.Error(), "hidden") {
			t.Error(line, err)
		}
	}
}
