package web

import (
	"bytes"
	"database/sql"
	"encoding/xml"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/chancelyg/memento/internal/auth"
	"github.com/chancelyg/memento/internal/comment"
	"github.com/chancelyg/memento/internal/config"
	"github.com/chancelyg/memento/internal/content"
	"github.com/chancelyg/memento/internal/favorite"
	"github.com/chancelyg/memento/internal/httpx"
	"github.com/chancelyg/memento/internal/phrase"
	"github.com/chancelyg/memento/internal/setting"
)

type Server struct {
	DB        *sql.DB
	Config    *config.Store
	Templates *template.Template
	Auth      *auth.Service
	Content   *content.Service
	Settings  *setting.Service
	Comments  *comment.Service
	Favorites *favorite.Service
	Phrases   *phrase.Service
}

func (a *Server) commentPage(v *view, r *http.Request, slug string) {
	const size = 30
	page := httpx.Number(r.URL.Query(), "comments", 1)
	if page < 1 || page > 1000000 {
		page = 1
	}
	status := ""
	if slug == "" {
		statuses := []string{"", "approved", "rejected", "pending"}
		if status = r.URL.Query().Get("status"); !slices.Contains(statuses, status) {
			status = ""
		}
		q := r.URL.Query()
		q.Set("status", status)
		q.Del("comments")
		v.CommentFilters = links(q, "status", statuses, map[string]string{"approved": "已通过", "rejected": "已标记为垃圾", "pending": "待审核"})
		for i := range v.CommentFilters {
			v.CommentFilters[i].URL += "#review"
		}
	}
	rows := a.Comments.List(slug, status, slug == "", size+1, (page-1)*size)
	v.Comments = rows[:min(len(rows), size)]
	if slug != "" {
		// A reply may reference a different page. Rank only approved comments in this thread.
		for i := range v.Comments {
			c := &v.Comments[i]
			if c.Parent == 0 {
				continue
			}
			c.ParentURL = fmt.Sprintf("?comments=%d#c%d", c.ParentRank/size+1, c.Parent)
		}
	}
	suffix := "#comments"
	if slug == "" {
		suffix = "#review"
	}
	for _, direction := range []int{-1, 1} {
		if direction == -1 && page == 1 || direction == 1 && len(rows) <= size {
			continue
		}
		title := "上一页"
		if direction == 1 {
			title = "下一页"
		}
		q := r.URL.Query()
		q.Set("comments", strconv.Itoa(page+direction))
		v.CommentLinks = append(v.CommentLinks, link{title, "?" + q.Encode() + suffix, false})
	}
}

var labels = map[string]string{"posts": "长文", "notes": "短文", "refs": "参考", "about": "关于", "archive": "归档", "login": "登录", "diary": "日记", "admin": "后台管理", "search": "搜索", "favorites": "收藏", "phrases": "片语", "home": "首页"}

type link struct {
	Title, URL string
	Active     bool
}

type view struct {
	Columns                                                                                []*content.Article
	BannerVersion                                                                          string
	Ignored                                                                                []string
	CommentLinks, CommentFilters                                                           []link
	Years                                                                                  []string
	Today                                                                                  string
	Site                                                                                   setting.Site
	CSRF, Username, Title, Page, Canonical, Description, Image, Query, Tag, Kind, Revision string
	About, Published, Modified                                                             string
	Schema                                                                                 template.JS
	Tracker                                                                                template.HTML
	Nav, Tags, Pages, Filters                                                              []link
	Post                                                                                   *content.Article
	Articles                                                                               []*content.Article
	Groups                                                                                 map[string][]*content.Article
	Comments                                                                               []comment.Comment
	Favorites                                                                              []httpx.Object
	Favorite                                                                               httpx.Object
	Phrases                                                                                []phrase.Phrase
	Owner, Locked, Private, Panorama, MustChange, TOTP, LargeCard                          bool
	Total, Count, Pending                                                                  int
	Runtime                                                                                runtime
	Keys                                                                                   []apiKey
	Lifetimes                                                                              []int
	NavItems                                                                               []navItem
}

// ownerGroup is one group of the administration's panels, by what they are
// for. The account menu and the page itself list the same ones.
type ownerGroup struct {
	Title   string
	Entries []ownerEntry
}

// ownerEntry is a panel at /admin#Panel, in the element panel-Panel.
type ownerEntry struct{ Title, Panel string }

var ownerGroups = []ownerGroup{
	{"网站配置", []ownerEntry{
		{Title: "基本设置", Panel: "site"},
		{Title: "外观配置", Panel: "appearance"},
		{Title: "导航设置", Panel: "navigation"},
		{Title: "访问统计", Panel: "analytics"},
	}},
	{"内容管理", []ownerEntry{
		{Title: "留言审查", Panel: "review"},
		{Title: "收藏内容", Panel: "favorites"},
		{Title: "文章设置", Panel: "publish"},
		{Title: "关于博客", Panel: "about"},
	}},
	{"账户管理", []ownerEntry{
		{Title: "登录安全", Panel: "login"},
		{Title: "API-KEY", Panel: "keys"},
	}},
	{"帮助", []ownerEntry{
		{Title: "写作指南", Panel: "help"},
	}},
}

// navItem is one row of the navigation editor.
type navItem struct {
	Key, Label string
	On         bool
}

var navLabels = map[string]string{"home": "首页", "posts": "长文", "notes": "短文", "refs": "参考", "phrases": "片语", "favorites": "收藏", "pages": "关于"}

// navItems lists the shown entries in order, then the hidden ones.
func navItems(value string) []navItem {
	if strings.TrimSpace(value) == "" {
		value = setting.Navigation
	}
	var out []navItem
	shown := map[string]bool{}
	for _, key := range strings.Fields(value) {
		if key == "diary" {
			continue
		}
		out = append(out, navItem{key, navLabels[key], true})
		shown[key] = true
	}
	for _, key := range strings.Fields(setting.Navigation) {
		if !shown[key] {
			out = append(out, navItem{key, navLabels[key], false})
		}
	}
	return out
}

// runtime is what the administration page shows of the stored configuration.
type runtime struct {
	Origin, Zone, Repository, Branch, DeployKey, PlantUML, Hook, Hooked string
	TTL, PermitDays                                                     int
	Permits                                                             []int
	Webhook, SSH                                                        bool
}

// apiKey is one row of the key list, dated in the site's time zone.
type apiKey struct {
	ID                             int64
	Name, Prefix, Created, Expires string
	Expired                        bool
}

func runtimeView(c config.Security) runtime {
	v := runtime{Origin: c.Origin, Zone: c.Zone, Repository: c.Repository, Branch: c.Branch, PlantUML: c.PlantUML, TTL: c.TTL, PermitDays: c.PermitDays, Permits: config.Permits, Webhook: c.Webhook != "", SSH: config.SSHRepo(c.Repository)}
	v.DeployKey, _ = config.PublicKey(c.DeployKey)
	return v
}

func links(q url.Values, name string, items []string, names map[string]string) []link {
	current := q.Get(name)
	q.Del("page")
	var out []link
	for _, item := range items {
		label := names[item]
		if item == "" {
			label = "全部"
		} else if label == "" {
			label = item
		}
		q.Set(name, item)
		out = append(out, link{label, "?" + q.Encode(), item == current})
	}
	return out
}

func (v *view) paginate(r *http.Request, n, page, size int) {
	last := (n + size - 1) / size
	if last < 2 {
		return
	}
	q := r.URL.Query()
	for i := 1; i <= last; i++ {
		if i > 1 && i < last && (i < page-2 || i > page+2) {
			continue
		}
		q.Set("page", strconv.Itoa(i))
		v.Pages = append(v.Pages, link{strconv.Itoa(i), "?" + q.Encode(), page == i})
	}
}

func (a *Server) Page(w http.ResponseWriter, r *http.Request) {
	idx := a.Content.Current()
	route := r.URL.Path
	if strings.HasPrefix(route, "/api/") || strings.HasPrefix(route, "/private/") {
		httpx.Fail(w, 404)
		return
	}
	id := strings.TrimPrefix(route, "/")
	if id == "" {
		id = "home"
	}
	q := r.URL.Query()
	page := httpx.Number(q, "page", 1)
	if page < 1 || page > 1000000 {
		httpx.Fail(w, 400)
		return
	}
	v := view{Today: time.Now().In(a.Config.Zone()).Format(time.DateOnly), Page: id, Title: labels[id], Site: a.Settings.Site(), CSRF: a.Auth.CSRF(r), Canonical: a.Auth.Base(r) + route, Query: strings.TrimSpace(q.Get("q")), Kind: q.Get("type"), Tag: q.Get("tag"), Groups: map[string][]*content.Article{}}
	v.Description = v.Site.Slogan
	if id == "home" || id == "admin" {
		v.BannerVersion = a.Settings.BannerVersion()
	}
	// External links remain navigable, but only local resources may load on their own.
	if !setting.Local(v.Site.Icon, a.Config.Get().Origin) {
		v.Site.Icon = ""
	}
	if v.CSRF != "" {
		cfg := a.Config.Get()
		v.Username = cfg.Username
		v.MustChange = cfg.MustChangePassword
		v.TOTP = cfg.TOTP != ""
		v.Owner = !v.MustChange
		if v.Owner {
			v.Pending, _ = a.Comments.Waiting()
		}
	}
	nav := v.Site.Navigation
	if strings.TrimSpace(nav) == "" {
		nav = setting.Navigation
	}
	for _, key := range strings.Fields(nav) {
		if key == "diary" {
			continue
		}
		dest, title := "/"+key, labels[key]
		if key == "home" {
			dest = "/"
		}
		if key == "pages" {
			if a.Content.Find(content.AboutSlug) == nil {
				continue
			}
			dest = "/p/" + content.AboutSlug
			title = "关于"
		}
		v.Nav = append(v.Nav, link{title, dest, route == dest})
	}
	if v.Owner {
		v.Nav = append(v.Nav, link{labels["diary"], "/diary", id == "diary"})
	}
	switch {
	case id == "login":
		if v.CSRF != "" {
			http.Redirect(w, r, "/admin", 303)
			return
		}
		v.Private = true
	case id == "profile" || id == "diary" || id == "admin":
		if v.CSRF == "" {
			http.Redirect(w, r, "/login?next="+id, 303)
			return
		}
		if v.MustChange && id != "admin" {
			http.Redirect(w, r, "/admin", 303)
			return
		}
		if id == "profile" {
			// Its settings moved to the administration; old links still work.
			http.Redirect(w, r, "/admin#site", 303)
			return
		}
		v.Private = true
		if id == "admin" {
			v.Runtime = runtimeView(a.Config.Get())
			v.Runtime.Hook = a.Auth.Base(r) + "/hooks/github"
			if t := a.Config.Get().Hooked; t > 0 {
				v.Runtime.Hooked = time.Unix(t, 0).In(a.Config.Zone()).Format("2006-01-02 15:04")
			}
			v.NavItems = navItems(v.Site.Navigation)
			if v.Site.About != nil {
				v.About = *v.Site.About
			}
			for _, k := range a.Auth.Keys() {
				v.Keys = append(v.Keys, apiKey{k.ID, k.Name, k.Prefix, k.CreatedDate(a.Config.Zone()), k.ExpiresDate(a.Config.Zone()), k.Expired})
			}
			v.Lifetimes = auth.Lifetimes
			v.Revision = idx.Revision
			v.Ignored = idx.Ignored
			v.Count = len(idx.Posts)
			a.commentPage(&v, r, "")
			v.Favorites, v.Total = a.Favorites.List("", "", page, 24)
			v.paginate(r, v.Total, page, 24)
		}
	case strings.HasPrefix(id, "p/"):
		p := a.Content.Find(strings.TrimPrefix(id, "p/"))
		if p == nil {
			httpx.Fail(w, 404)
			return
		}
		v.Page = "article"
		v.Title = p.Title
		// A protected article's summary is never taken from its body.
		v.Description = p.Summary
		v.Locked = !a.Content.Allowed(r, p)
		if !v.Locked {
			v.Post = p
			a.commentPage(&v, r, p.Slug)
			// Its images need the password, so they cannot be share cards.
			if p.Image != "" && !p.Protected() {
				v.Image = p.Image
				if !httpx.WebURL(p.Image) {
					v.Image = a.Auth.Base(r) + p.Image
				}
			}
			for _, other := range idx.Posts {
				if other != p && other.Kind == p.Kind && other.Topic() == p.Topic() {
					v.Articles = append(v.Articles, other)
					if len(v.Articles) == 4 {
						break
					}
				}
			}
		}
	case strings.HasPrefix(id, "favorites/"):
		n, e := strconv.ParseInt(strings.TrimPrefix(id, "favorites/"), 10, 64)
		if e != nil {
			httpx.Fail(w, 404)
			return
		}
		v.Favorite, e = a.Favorites.Get(n)
		if e == sql.ErrNoRows {
			httpx.Fail(w, 404)
			return
		}
		httpx.Check(e)
		v.Page = "work"
		v.Title = v.Favorite["name"].(string)
	case id == "favorites":
		if v.Kind != "" && favorite.Kinds[v.Kind] == "" {
			httpx.Fail(w, 400)
			return
		}
		v.Filters = links(r.URL.Query(), "type", []string{"", "movie", "book", "game"}, favorite.Kinds)
		v.Favorites, v.Total = a.Favorites.List(v.Kind, "", page, 24)
		v.paginate(r, v.Total, page, 24)
	case strings.HasPrefix(id, "phrases/"):
		n, e := strconv.ParseInt(strings.TrimPrefix(id, "phrases/"), 10, 64)
		if e != nil {
			httpx.Fail(w, 404)
			return
		}
		p, e := a.Phrases.Get(n, v.Owner)
		if e == sql.ErrNoRows {
			httpx.Fail(w, 404)
			return
		}
		httpx.Check(e)
		v.Page = "phrase"
		v.Title, v.Description = p.Excerpt(30), p.Excerpt(120)
		v.Phrases = []phrase.Phrase{p}
		v.Private = p.Private
	case id == "phrases":
		const size = 20
		v.Phrases, v.Total = a.Phrases.List(v.Owner, v.Query, page, size)
		v.paginate(r, v.Total, page, size)
	case id == "home" || id == "posts" || id == "notes" || id == "refs" || id == "search" || id == "archive":
		tags := []string{}
		seen := map[string]bool{}
		posts := idx.Posts
		if about := a.Content.About(); about != nil && id == "search" {
			posts = append([]*content.Article{about}, posts...)
		}
		for _, p := range posts {
			if (id == "posts" || id == "notes" || id == "refs") && id != p.Kind || id == "search" && v.Kind != "" && v.Kind != p.Kind {
				continue
			}
			for _, t := range p.Categories {
				if t != "" && !seen[t] {
					tags = append(tags, t)
					seen[t] = true
				}
			}
			if v.Tag != "" && !slices.Contains(p.Categories, v.Tag) {
				continue
			}
			// Protected bodies are searched too: results show titles only.
			if (id == "search" || id == "refs") && !strings.Contains(strings.ToLower(p.Title+" "+p.Body+" "+p.Summary+" "+strings.Join(p.Categories, " ")), strings.ToLower(v.Query)) {
				continue
			}
			if id == "posts" && p.Column {
				if page == 1 {
					v.Columns = append(v.Columns, p)
				}
				continue
			}
			v.Articles = append(v.Articles, p)
			if id == "refs" {
				v.Groups[p.Topic()] = append(v.Groups[p.Topic()], p)
			}
			if id == "archive" {
				yr := p.Date[:4]
				if len(v.Groups[yr]) == 0 {
					v.Years = append(v.Years, yr)
				}
				v.Groups[yr] = append(v.Groups[yr], p)
			}
		}
		if id == "refs" {
			for _, group := range v.Groups {
				sort.SliceStable(group, func(i, j int) bool { return group[i].Default && !group[j].Default })
			}
		}
		if id == "home" {
			v.Panorama = v.BannerVersion != ""
			v.Favorites, _ = a.Favorites.List("", "", 1, 6)
			v.Phrases, _ = a.Phrases.List(v.Owner, "", 1, 3)
			v.Comments = a.Comments.List("", "", false, -1, 0)
			// Recently written: long and short posts, columns and references,
			// by when their files last changed.
			sort.SliceStable(v.Articles, func(i, j int) bool { return v.Articles[i].Modified.After(v.Articles[j].Modified) })
			v.Articles = v.Articles[:min(6, len(v.Articles))]
			// The list is ordered by update time, so it shows that date. Copies
			// keep the shared index untouched.
			for i, p := range v.Articles {
				if !p.Modified.IsZero() {
					c := *p
					c.Date = p.Modified.In(a.Config.Zone()).Format("2006-01-02")
					v.Articles[i] = &c
				}
			}
		}
		if id == "posts" || id == "search" {
			sort.Strings(tags)
			v.Tags = links(r.URL.Query(), "tag", append([]string{""}, tags...), nil)
		}
		if id == "posts" {
			sort.SliceStable(v.Articles, func(i, j int) bool { return v.Articles[i].Pinned && !v.Articles[j].Pinned })
		}
		if id == "search" {
			v.Filters = links(r.URL.Query(), "type", []string{"", "posts", "notes", "refs"}, labels)
			v.Private = true
		}
		if id == "notes" || id == "posts" || id == "search" {
			const size = 12
			n := len(v.Articles)
			v.paginate(r, n, page, size)
			v.Articles = v.Articles[min(n, (page-1)*size):min(n, page*size)]
		}
	default:
		httpx.Fail(w, 404)
		return
	}
	// Later pages of a list are pages of their own, not copies of the first.
	if page > 1 {
		v.Canonical += "?page=" + strconv.Itoa(page)
	}
	a.seo(&v, r)
	a.track(&v, w, r)
	var buf bytes.Buffer
	httpx.Check(a.Templates.ExecuteTemplate(&buf, "base", &v))
	if !v.Private && v.CSRF == "" {
		etag := "\"" + auth.Digest(buf.String()) + "\""
		w.Header().Set("ETag", etag)
		w.Header().Set("Cache-Control", "private, no-cache")
		if r.Header.Get("If-None-Match") == etag {
			w.WriteHeader(304)
			return
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write(buf.Bytes())
}

// track adds the analytics script to pages a visitor reads, never to private
// pages or the owner's visits. A script from another site also needs the
// policy switched off, and stays out of protected articles: it could read the
// password typed there and the text behind it.
func (a *Server) track(v *view, w http.ResponseWriter, r *http.Request) {
	if v.Private || v.CSRF != "" {
		return
	}
	t, err := setting.ParseTracker(v.Site.Beacon, a.Auth.Base(r))
	if err != nil || t.Src == "" {
		return
	}
	relaxed := v.Site.CSP == "off"
	scripts := "'self'"
	if t.Origin != "" {
		if !relaxed || v.Locked || v.Post != nil && v.Post.Protected() {
			return
		}
		scripts += " " + t.Origin
	}
	v.Tracker = t.Tag()
	if relaxed {
		// Services often collect on a different host than the script's.
		w.Header().Set("Content-Security-Policy", policy+"; script-src "+scripts+"; connect-src 'self' https:")
	}
}

const rssLimit = 30

func (a *Server) Feed(w http.ResponseWriter, r *http.Request) {
	base := a.Auth.Base(r)
	var buf bytes.Buffer
	contentType := "application/xml; charset=utf-8"
	if r.URL.Path == "/robots.txt" {
		contentType = "text/plain; charset=utf-8"
		fmt.Fprintf(&buf, "User-agent: *\nDisallow: /private/\nDisallow: /admin\nSitemap: %s/sitemap.xml\n", base)
	} else {
		esc := func(s string) string { var b bytes.Buffer; xml.EscapeText(&b, []byte(s)); return b.String() }
		rss := r.URL.Path == "/rss.xml"
		fmt.Fprint(&buf, xml.Header)
		if rss {
			site := a.Settings.Site()
			zone := a.Config.Zone()
			var items []*content.Article
			var latest string
			for _, p := range a.Content.Current().Posts {
				if p.Kind != "posts" && p.Kind != "notes" {
					continue
				}
				items = append(items, p)
				if rev := p.Revised(); rev > latest {
					latest = rev
				}
				if len(items) == rssLimit {
					break
				}
			}
			fmt.Fprintf(&buf, `<rss version="2.0" xmlns:atom="http://www.w3.org/2005/Atom"><channel><title>%s</title><link>%s/</link><atom:link href="%s/rss.xml" rel="self" type="application/rss+xml"/><description>%s</description>`, esc(site.Name), esc(base), esc(base), esc(site.Slogan))
			if latest != "" {
				if t, err := time.ParseInLocation(time.DateOnly, latest, zone); err == nil {
					fmt.Fprintf(&buf, "<lastBuildDate>%s</lastBuildDate>", t.Format(time.RFC1123Z))
				}
			}
			for _, p := range items {
				link := esc(base + p.URL())
				t, _ := time.ParseInLocation(time.DateOnly, p.Date, zone)
				fmt.Fprintf(&buf, `<item><title>%s</title><link>%s</link><guid isPermaLink="true">%s</guid><pubDate>%s</pubDate>`, esc(p.Title), link, link, t.Format(time.RFC1123Z))
				kind := labels[p.Kind]
				if kind != "" {
					fmt.Fprintf(&buf, "<category>%s</category>", esc(kind))
				}
				for _, cat := range p.Categories {
					if cat != "" && cat != kind {
						fmt.Fprintf(&buf, "<category>%s</category>", esc(cat))
					}
				}
				fmt.Fprintf(&buf, "<description>%s</description></item>", esc(p.Summary))
			}
			fmt.Fprint(&buf, "</channel></rss>")
		} else {
			fmt.Fprint(&buf, `<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">`)
			fmt.Fprintf(&buf, "<url><loc>%s/</loc></url>", esc(base))
			posts := a.Content.Current().Posts
			if about := a.Content.About(); about != nil {
				posts = append([]*content.Article{about}, posts...)
			}
			for _, p := range posts {
				fmt.Fprintf(&buf, "<url><loc>%s</loc><lastmod>%s</lastmod></url>", esc(base+p.URL()), esc(p.Revised()))
			}
			fmt.Fprint(&buf, "</urlset>")
		}
	}
	etag := `"` + auth.Digest(buf.String()) + `"`
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "public, no-cache")
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Length", strconv.Itoa(buf.Len()))
	if r.Method != http.MethodHead {
		w.Write(buf.Bytes())
	}
}
