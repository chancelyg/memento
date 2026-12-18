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
}

type Comment struct {
	ID, Parent                                      int64
	ArticleTitle, ParentURL, ParentName, ParentText string
	ParentRank                                      int
	Slug, Author, Body, Status, Created             string
	Owner                                           bool
}

// List returns comments newest first. With an empty slug it lists every
// article; the public digest stops at the first three on public articles, and
// rows are read lazily, so it never scans the whole table. Reply ranks are
// only needed inside one article's thread.
func (a *Service) List(slug string, admin bool, limit, offset int) []Comment {
	publicName := a.Settings.Site().Name
	if publicName == "" {
		publicName = "站长"
	}
	rows, e := a.DB.Query(`SELECT c.id,c.slug,coalesce(p.id,0),c.author,c.body,c.status,c.owner,c.created,
 coalesce(p.author,''),coalesce(p.owner,0),coalesce(substr(p.body,1,110),''),
 CASE WHEN p.id IS NULL OR ?='' THEN 0 ELSE (SELECT count(*) FROM comments newer WHERE newer.slug=c.slug AND newer.status='approved' AND newer.id>p.id) END
 FROM comments c LEFT JOIN comments p ON p.id=c.parent AND p.slug=c.slug AND p.status='approved'
 WHERE (?='' OR c.slug=?) AND (? AND c.status!='rejected' OR c.status='approved') ORDER BY c.id DESC LIMIT ? OFFSET ?`, slug, slug, slug, admin, limit, offset)
	httpx.Check(e)
	defer rows.Close()
	var out []Comment
	idx := a.Content.Current()
	for rows.Next() {
		var c Comment
		var parentOwner bool
		httpx.Check(rows.Scan(&c.ID, &c.Slug, &c.Parent, &c.Author, &c.Body, &c.Status, &c.Owner, &c.Created, &c.ParentName, &parentOwner, &c.ParentText, &c.ParentRank))
		if c.Parent != 0 && strings.TrimSpace(c.ParentName) == "" {
			c.ParentName = "匿名读者"
			if parentOwner {
				c.ParentName = publicName
			}
		}
		p := idx.BySlug[c.Slug]
		if p != nil {
			c.ArticleTitle = p.Title
		}
		if c.Owner && strings.TrimSpace(c.Author) == "" {
			c.Author = publicName
		}
		if !c.Owner && strings.TrimSpace(c.Author) == "" {
			c.Author = "匿名读者"
		}
		if len(c.Created) >= 10 {
			c.Created = c.Created[:10]
		}
		if !admin && slug == "" {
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
	var n int
	httpx.Check(a.DB.QueryRow("SELECT count(*) FROM comments WHERE status='pending'").Scan(&n))
	var latest int64
	httpx.Check(a.DB.QueryRow("SELECT coalesce(max(id),0) FROM comments WHERE status='pending'").Scan(&latest))
	httpx.Reply(w, 200, httpx.Object{"pending": n, "latest_id": latest})
}

func (a *Service) Submit(w http.ResponseWriter, r *http.Request) {
	p := a.Content.Current().BySlug[chi.URLParam(r, "slug")]
	if !a.Auth.Origin(r) || !a.Content.Allowed(r, p) {
		httpx.Fail(w, 403)
		return
	}
	var req struct {
		Author, Body, Website string
		Parent                int64
	}
	if !httpx.Decode(r, &req) || req.Website != "" {
		httpx.Fail(w, 400)
		return
	}
	owner := a.Auth.CSRF(r) != ""
	status := "pending"
	if owner {
		if !a.Auth.Authorize(w, r) {
			return
		}
		status = "approved"
		req.Author = a.Settings.Site().Nickname
	}
	body, author := strings.TrimSpace(req.Body), strings.TrimSpace(req.Author)
	if len([]rune(body)) > 3000 || len([]rune(author)) > 50 || body == "" || author == "" {
		httpx.Fail(w, 400)
		return
	}
	tx, e := a.DB.Begin()
	httpx.Check(e)
	defer tx.Rollback()
	if req.Parent != 0 {
		var n int
		httpx.Check(tx.QueryRow("SELECT count(*) FROM comments WHERE id=? AND slug=? AND status='approved'", req.Parent, p.Slug).Scan(&n))
		if n == 0 {
			httpx.Fail(w, 400)
			return
		}
	}
	var n int
	httpx.Check(tx.QueryRow("SELECT count(*) FROM comments WHERE slug=? AND body=? AND created>?", p.Slug, body, time.Now().Add(-time.Minute).UTC().Format(time.RFC3339)).Scan(&n))
	if n > 0 {
		httpx.Fail(w, 429)
		return
	}
	_, e = tx.Exec("INSERT INTO comments(slug,parent,author,body,status,owner,created) VALUES(?,nullif(?,0),?,?,?,?,?)", p.Slug, req.Parent, author, body, status, owner, database.Stamp())
	httpx.Check(e)
	httpx.Check(tx.Commit())
	httpx.Reply(w, 201, httpx.Object{"status": status})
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
