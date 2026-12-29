package comment

import (
	"database/sql"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/chancelyg/memento/internal/auth"
	"github.com/chancelyg/memento/internal/content"
	"github.com/chancelyg/memento/internal/database"
	"github.com/chancelyg/memento/internal/httpx"
	"github.com/chancelyg/memento/internal/setting"
)

type Service struct {
	DB       *sql.DB
	Auth     *auth.Service
	Content  *content.Service
	Settings *setting.Service
	limit    limiter
}

type Comment struct {
	ID, Parent                                      int64
	ArticleTitle, ParentURL, ParentName, ParentText string
	ParentRank                                      int
	Slug, Author, Body, Status, Created             string
	Site                                            string // https address, may be blank
	Email                                           string // only filled for the administration
	Owner                                           bool
}

// ownerName signs the owner's comments that carry no name of their own.
func (a *Service) ownerName() string {
	if name := a.Settings.Site().Name; name != "" {
		return name
	}
	return "站长"
}

// signature is the name shown for a comment, whose stored author may be blank.
func signature(author string, owner bool, ownerName string) string {
	switch {
	case strings.TrimSpace(author) != "":
		return author
	case owner:
		return ownerName
	}
	return "匿名读者"
}

// List returns comments newest first. With an empty slug it lists every
// article. The administration sees every status, spam included. The public
// digest stops at the first three on public articles, and rows are read
// lazily, so it never scans the whole table. Reply ranks are only needed
// inside one article's thread. A status narrows the administration's list.
func (a *Service) List(slug, status string, admin bool, limit, offset int) []Comment {
	publicName := a.ownerName()
	rows, e := a.DB.Query(`SELECT c.id,c.slug,coalesce(p.id,0),c.author,c.body,c.status,c.owner,c.created,c.site,c.email,
 coalesce(p.author,''),coalesce(p.owner,0),coalesce(substr(p.body,1,110),''),
 CASE WHEN p.id IS NULL OR ?='' THEN 0 ELSE (SELECT count(*) FROM comments newer WHERE newer.slug=c.slug AND newer.status='approved' AND newer.id>p.id) END
 FROM comments c LEFT JOIN comments p ON p.id=c.parent AND p.slug=c.slug AND p.status='approved'
 WHERE (?='' OR c.slug=?) AND (?='' OR c.status=?) AND (? OR c.status='approved') ORDER BY c.id DESC LIMIT ? OFFSET ?`, slug, slug, slug, status, status, admin, limit, offset)
	httpx.Check(e)
	defer rows.Close()
	var out []Comment
	for rows.Next() {
		var c Comment
		var parentOwner bool
		httpx.Check(rows.Scan(&c.ID, &c.Slug, &c.Parent, &c.Author, &c.Body, &c.Status, &c.Owner, &c.Created, &c.Site, &c.Email, &c.ParentName, &parentOwner, &c.ParentText, &c.ParentRank))
		if c.Parent != 0 {
			c.ParentName = signature(c.ParentName, parentOwner, publicName)
		}
		p := a.Content.Find(c.Slug)
		if p != nil {
			c.ArticleTitle = p.Title
		}
		c.Author = signature(c.Author, c.Owner, publicName)
		if len(c.Created) >= 10 {
			c.Created = c.Created[:10]
		}
		if !admin {
			c.Email = ""
		}
		if !admin && slug == "" {
			// The digest wraps each comment in a link, which cannot nest another.
			c.Site = ""
			if p == nil || p.Password != "" {
				continue
			}
		}
		out = append(out, c)
		if len(out) == 3 && slug == "" && !admin {
			break
		}
	}
	httpx.Check(rows.Err())
	return out
}

func (a *Service) Pending(w http.ResponseWriter, r *http.Request) {
	if !a.Auth.Authorize(w, r) {
		return
	}
	n, latest := a.Waiting()
	httpx.Reply(w, 200, httpx.Object{"pending": n, "latest_id": latest})
}

// Waiting counts the comments to moderate and returns the newest one's ID.
func (a *Service) Waiting() (n int, latest int64) {
	httpx.Check(a.DB.QueryRow("SELECT count(*), coalesce(max(id),0) FROM comments WHERE status='pending'").Scan(&n, &latest))
	return n, latest
}

// entry is one comment as the API returns it.
type entry struct {
	ID      int64  `json:"id"`
	Slug    string `json:"slug"`
	Title   string `json:"article_title"`
	Parent  *int64 `json:"parent"`
	Author  string `json:"author"`
	Site    string `json:"site"`
	Body    string `json:"body"`
	Status  string `json:"status"`
	Owner   bool   `json:"owner"`
	Created string `json:"created_at"`
}

// Handle lists comments for moderation and posts the owner's comments. Unlike
// the administration, it leaves out those marked as spam.
func (a *Service) Handle(w http.ResponseWriter, r *http.Request) {
	if !a.Auth.Authorize(w, r) {
		return
	}
	if r.Method == "POST" {
		var req struct {
			Slug, Body string
			Parent     int64
		}
		if !httpx.Decode(r, &req) {
			httpx.Fail(w, 400)
			return
		}
		p := a.Content.Find(req.Slug)
		if p == nil {
			httpx.Fail(w, 404)
			return
		}
		a.add(w, Comment{Slug: p.Slug, Author: a.Settings.Site().Nickname, Body: req.Body, Parent: req.Parent, Owner: true}, "")
		return
	}
	q := r.URL.Query()
	page, size, ok := httpx.Paging(q)
	status, slug := q.Get("status"), q.Get("slug")
	if !ok || !slices.Contains([]string{"", "pending", "approved"}, status) {
		httpx.Fail(w, 400)
		return
	}
	const where = " FROM comments WHERE status!='rejected' AND (?='' OR status=?) AND (?='' OR slug=?)"
	args := []any{status, status, slug, slug}
	var total int
	httpx.Check(a.DB.QueryRow("SELECT count(*)"+where, args...).Scan(&total))
	rows, e := a.DB.Query("SELECT id,slug,parent,author,site,body,status,owner,created"+where+" ORDER BY id DESC LIMIT ? OFFSET ?", append(args, size, (page-1)*size)...)
	httpx.Check(e)
	defer rows.Close()
	name := a.ownerName()
	items := []entry{}
	for rows.Next() {
		var c entry
		httpx.Check(rows.Scan(&c.ID, &c.Slug, &c.Parent, &c.Author, &c.Site, &c.Body, &c.Status, &c.Owner, &c.Created))
		c.Author = signature(c.Author, c.Owner, name)
		if p := a.Content.Find(c.Slug); p != nil {
			c.Title = p.Title
		}
		items = append(items, c)
	}
	httpx.Check(rows.Err())
	httpx.Reply(w, 200, httpx.Object{"items": items, "total": total, "page": page, "per_page": size})
}

func (a *Service) Submit(w http.ResponseWriter, r *http.Request) {
	p := a.Content.Find(chi.URLParam(r, "slug"))
	if !a.Auth.Origin(r) || !a.Content.Allowed(r, p) {
		httpx.Fail(w, 403)
		return
	}
	var req struct {
		Author, Body, Site, Email string
		Website                   string // hidden from people; only bots fill it
		Parent                    int64
	}
	if !httpx.Decode(r, &req) || req.Website != "" {
		httpx.Fail(w, 400)
		return
	}
	owner := a.Auth.CSRF(r) != ""
	if owner {
		if !a.Auth.Authorize(w, r) {
			return
		}
		req.Author, req.Site, req.Email = a.Settings.Site().Nickname, "", ""
	}
	a.add(w, Comment{Slug: p.Slug, Author: req.Author, Site: req.Site, Email: req.Email, Body: req.Body, Parent: req.Parent, Owner: owner}, visitor(r))
}

// add stores a comment and replies. The owner's are public at once; visitors'
// wait for moderation and are limited by from, the visitor's network address.
func (a *Service) add(w http.ResponseWriter, c Comment, from string) {
	status := "pending"
	if c.Owner {
		status = "approved"
	}
	for _, s := range []*string{&c.Body, &c.Author, &c.Site, &c.Email} {
		*s = strings.TrimSpace(*s)
	}
	if len([]rune(c.Body)) > 3000 || len([]rune(c.Author)) > 50 || c.Body == "" || c.Author == "" ||
		c.Site != "" && (len(c.Site) > 200 || !strings.HasPrefix(c.Site, "https://") || !httpx.WebURL(c.Site)) ||
		c.Email != "" && (len(c.Email) > 254 || !httpx.Mailbox(c.Email)) {
		httpx.Fail(w, 400)
		return
	}
	tx, e := a.DB.Begin()
	httpx.Check(e)
	defer tx.Rollback()
	if c.Parent != 0 {
		var n int
		httpx.Check(tx.QueryRow("SELECT count(*) FROM comments WHERE id=? AND slug=? AND status='approved'", c.Parent, c.Slug).Scan(&n))
		if n == 0 {
			httpx.Fail(w, 400)
			return
		}
	}
	var n int
	httpx.Check(tx.QueryRow("SELECT count(*) FROM comments WHERE slug=? AND body=? AND created>?", c.Slug, c.Body, time.Now().Add(-time.Minute).UTC().Format(time.RFC3339)).Scan(&n))
	if n > 0 {
		httpx.Fail(w, 429)
		return
	}
	if !c.Owner {
		httpx.Check(tx.QueryRow("SELECT count(*) FROM comments WHERE status='pending'").Scan(&n))
		if n >= maxPending {
			httpx.Reply(w, 503, "待审核留言过多，暂时不接收新留言。")
			return
		}
		// Last, so refused comments cost visitors nothing.
		if !a.limit.allow(from, time.Now()) {
			httpx.Fail(w, 429)
			return
		}
	}
	res, e := tx.Exec("INSERT INTO comments(slug,parent,author,site,email,body,status,owner,created) VALUES(?,nullif(?,0),?,?,?,?,?,?,?)", c.Slug, c.Parent, c.Author, c.Site, c.Email, c.Body, status, c.Owner, database.Stamp())
	httpx.Check(e)
	id, e := res.LastInsertId()
	httpx.Check(e)
	httpx.Check(tx.Commit())
	httpx.Reply(w, 201, httpx.Object{"id": id, "status": status})
}

func (a *Service) Moderate(w http.ResponseWriter, r *http.Request) {
	if !a.Auth.Authorize(w, r) {
		return
	}
	var v struct{ Status string }
	if !httpx.Decode(r, &v) || !slices.Contains([]string{"pending", "approved", "rejected"}, v.Status) {
		httpx.Fail(w, 400)
		return
	}
	res, e := a.DB.Exec("UPDATE comments SET status=? WHERE id=?", v.Status, httpx.ID(r))
	httpx.Check(e)
	if n, _ := res.RowsAffected(); n == 0 {
		httpx.Fail(w, 404)
		return
	}
	httpx.Reply(w, 200, true)
}
