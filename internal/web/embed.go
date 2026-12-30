package web

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"fmt"
	"html/template"
	"io/fs"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"

	"github.com/chancelyg/memento/docs"
	"github.com/chancelyg/memento/internal/favorite"
	"github.com/chancelyg/memento/internal/httpx"
)

//go:embed templates/*.html static/*.js static/layout.css static/vendor
var Files embed.FS

var assetDigest = func() string {
	sum := sha256.New()
	err := fs.WalkDir(Files, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || (!strings.HasSuffix(name, ".css") && !strings.HasSuffix(name, ".js")) {
			return nil
		}
		b, err := Files.ReadFile(name)
		if err != nil {
			return err
		}
		sum.Write(b)
		return nil
	})
	httpx.Check(err)
	return fmt.Sprintf("%x", sum.Sum(nil)[:8])
}()

func Templates() (*template.Template, error) {
	// The writing guide ships with the program, so it always matches it.
	var guide bytes.Buffer
	if err := goldmark.New(goldmark.WithExtensions(extension.GFM)).Convert(docs.Writing, &guide); err != nil {
		return nil, err
	}
	return template.New("site").Funcs(template.FuncMap{
		"assetVersion": func() string { return assetDigest },
		"ownerGroups":  func() []ownerGroup { return ownerGroups },
		"help":         func() template.HTML { return template.HTML(guide.String()) },
		"fieldName": func(key string) string {
			names := map[string]string{"director": "导演", "writers": "编剧", "cast": "主演", "country": "地区", "language": "语言", "duration": "片长", "imdb": "IMDb", "author": "作者", "isbn": "ISBN", "pages": "页数", "price": "定价", "binding": "装帧", "series": "系列", "developer": "开发商", "publisher": "发行方", "platforms": "平台"}
			if names[key] != "" {
				return names[key]
			}
			return key
		},
		"label": func(s string) string {
			if v := favorite.Kinds[s]; v != "" {
				return v
			}
			return labels[s]
		},
		"json": func(v any) string {
			if v == nil {
				return ""
			}
			return httpx.Marshal(v)
		},
		"display": func(v any) string {
			if v == nil {
				return ""
			}
			if s, ok := v.(string); ok {
				return s
			}
			if a, ok := v.([]any); ok {
				out := []string{}
				for _, item := range a {
					out = append(out, fmt.Sprint(item))
				}
				return strings.Join(out, " / ")
			}
			return httpx.Marshal(v)
		},
		"text": func(v *string) string {
			if v == nil {
				return ""
			}
			return *v
		},
		"score": func(v *float64) string {
			if v == nil {
				return ""
			}
			return fmt.Sprint(*v)
		},
	}).ParseFS(Files, "templates/*.html")
}
