package web

import (
	"encoding/json"
	"html/template"
	"net/http"
	"strings"
	"time"

	"github.com/chancelyg/memento/internal/content"
	"github.com/chancelyg/memento/internal/httpx"
)

// seo fills the metadata search engines and link previews read on public
// pages: a fallback share image and the schema.org description of the page.
func (a *Server) seo(v *view, r *http.Request) {
	if v.Private {
		return
	}
	base := a.Auth.Base(r)
	if v.Image != "" {
		v.LargeCard = true
	} else if rev := a.Settings.BannerVersion(); rev != "" {
		v.Image = base + "/media/home.jpg?v=" + rev
		v.LargeCard = true
	} else if v.Site.Icon != "" {
		v.Image = v.Site.Icon
		if !httpx.WebURL(v.Image) {
			v.Image = base + v.Image
		}
	}
	author := v.Site.Nickname
	if author == "" {
		author = v.Site.Name
	}
	var data map[string]any
	switch {
	case v.Page == "home":
		data = map[string]any{"@type": "WebSite", "name": v.Site.Name, "url": v.Canonical}
	case v.Page == "article" && v.Post != nil:
		p := v.Post
		data = map[string]any{"@type": "WebPage", "name": p.Title, "url": v.Canonical}
		if p.Kind != content.AboutSlug {
			v.Published, v.Modified = a.stamp(p.Date), a.stamp(p.Revised())
			data = map[string]any{
				"@type":            "BlogPosting",
				"headline":         p.Title,
				"url":              v.Canonical,
				"mainEntityOfPage": v.Canonical,
				"datePublished":    v.Published,
				"dateModified":     v.Modified,
				"author":           map[string]any{"@type": "Person", "name": author, "url": base + "/"},
			}
			if len(p.Categories) > 0 {
				data["keywords"] = strings.Join(p.Categories, ", ")
			}
		}
	default:
		return
	}
	data["@context"] = "https://schema.org"
	data["inLanguage"] = "zh-CN"
	if v.Description != "" {
		data["description"] = v.Description
	}
	if v.Image != "" {
		data["image"] = v.Image
	}
	// json.Marshal escapes <, > and &, so the result cannot close the script.
	b, err := json.Marshal(data)
	httpx.Check(err)
	v.Schema = template.JS(b)
}

// stamp turns an article date into a timestamp at midnight in the site's zone.
func (a *Server) stamp(date string) string {
	t, err := time.ParseInLocation(time.DateOnly, date, a.Config.Zone())
	if err != nil {
		return date
	}
	return t.Format(time.RFC3339)
}
