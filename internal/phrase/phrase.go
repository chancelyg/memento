// Package phrase keeps the site's phrases: short excerpts and thoughts.
package phrase

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"

	"github.com/chancelyg/memento/internal/auth"
	"github.com/chancelyg/memento/internal/database"
	"github.com/chancelyg/memento/internal/httpx"
)

const (
	maxBody   = 5000
	maxSource = 500
	// stampLayout is how database.Stamp writes times, so text order is time order.
	stampLayout = "2006-01-02T15:04:05.000Z"
)

type Service struct {
	DB   *sql.DB
	Auth *auth.Service
}

type Phrase struct {
	ID      int64  `json:"id"`
	Body    string `json:"body"`
	Source  string `json:"source"`
	Private bool   `json:"private"`
	Created string `json:"created_at"`
	Updated string `json:"updated_at"`
	// Days in the site's time zone. Revised is blank unless it differs.
	Date    string `json:"-"`
	Revised string `json:"-"`
	// Clock is the time of day, shown when Repeat says that the phrase above
	// it in a list has the same date.
	Clock  string `json:"-"`
	Repeat bool   `json:"-"`
}

// Day and Month split the date: the day stands out in the margin.
func (p Phrase) Day() string   { return p.Date[8:] }
func (p Phrase) Month() string { return p.Date[:7] }

// Scale sets the type size: the shorter a phrase, the larger it is printed.
// The page script applies the same limits while one is being written.
func (p Phrase) Scale() string {
	switch n := utf8.RuneCountInString(p.Body); {
	case n <= 40:
		return "large"
	case n <= 120:
		return "medium"
	}
	return "text"
}

// Excerpt is the start of the body on one line.
func (p Phrase) Excerpt(size int) string {
	text := []rune(strings.Join(strings.Fields(p.Body), " "))
	if len(text) > size {
		return string(text[:size]) + "…"
	}
	return string(text)
}

// Part is a piece of a source; URL is blank for plain text. A web address
// reads as its host name.
type Part struct{ Text, URL string }

var webAddress = regexp.MustCompile(`https?://[^\s<>"，。；、）》」】]+`)

// SourceParts splits the source so that web addresses in it become links.
func (p Phrase) SourceParts() []Part {
	var out []Part
	pos := 0
	for _, at := range webAddress.FindAllStringIndex(p.Source, -1) {
		address := p.Source[at[0]:at[1]]
		if !httpx.WebURL(address) {
			continue
		}
		if at[0] > pos {
			out = append(out, Part{Text: p.Source[pos:at[0]]})
		}
		u, _ := url.Parse(address)
		out = append(out, Part{strings.TrimPrefix(u.Hostname(), "www."), address})
		pos = at[1]
	}
	if pos < len(p.Source) {
		out = append(out, Part{Text: p.Source[pos:]})
	}
	return out
}

// SourceText is the source as readers see it, without links.
func (p Phrase) SourceText() string {
	var b strings.Builder
	for _, part := range p.SourceParts() {
		b.WriteString(part.Text)
	}
	return b.String()
}

const fields = "id,body,source,private,created_at,updated_at"

func (a *Service) scan(row database.Scanner) (p Phrase, e error) {
	if e = row.Scan(&p.ID, &p.Body, &p.Source, &p.Private, &p.Created, &p.Updated); e != nil {
		return
	}
	created := a.local(p.Created)
	p.Date, p.Clock = created.Format(time.DateOnly), created.Format("15:04")
	if revised := a.local(p.Updated).Format(time.DateOnly); revised != p.Date {
		p.Revised = revised
	}
	return
}

func (a *Service) local(stamp string) time.Time {
	t, e := time.Parse(time.RFC3339, stamp)
	httpx.Check(e)
	return t.In(a.Auth.Config.Zone())
}

// List returns phrases newest first. Private ones are left out, and not
// counted, unless owner is set.
func (a *Service) List(owner bool, q string, page, size int) ([]Phrase, int) {
	tx, e := a.DB.Begin()
	httpx.Check(e)
	defer tx.Rollback()
	const where = " FROM phrases WHERE (? OR NOT private) AND (instr(lower(body),lower(?))>0 OR instr(lower(source),lower(?))>0)"
	var n int
	httpx.Check(tx.QueryRow("SELECT count(*)"+where, owner, q, q).Scan(&n))
	rows, e := tx.Query("SELECT "+fields+where+" ORDER BY created_at DESC,id DESC LIMIT ? OFFSET ?", owner, q, q, size, (page-1)*size)
	httpx.Check(e)
	defer rows.Close()
	out := []Phrase{}
	for rows.Next() {
		p, e := a.scan(rows)
		httpx.Check(e)
		p.Repeat = len(out) > 0 && out[len(out)-1].Date == p.Date
		out = append(out, p)
	}
	httpx.Check(rows.Err())
	httpx.Check(tx.Commit())
	return out, n
}

// Get returns one phrase. To visitors a private one does not exist.
func (a *Service) Get(id int64, owner bool) (Phrase, error) {
	return a.scan(a.DB.QueryRow("SELECT "+fields+" FROM phrases WHERE id=? AND (? OR NOT private)", id, owner))
}

// Handle serves the owner's page and the API. Both always see private phrases.
func (a *Service) Handle(w http.ResponseWriter, r *http.Request) {
	if !a.Auth.Authorize(w, r) {
		return
	}
	id := httpx.ID(r)
	switch r.Method {
	case "GET":
		if chi.URLParam(r, "id") == "" {
			q := r.URL.Query()
			page, size, ok := httpx.Paging(q)
			if !ok {
				httpx.Fail(w, 400)
				return
			}
			items, n := a.List(true, strings.TrimSpace(q.Get("q")), page, size)
			httpx.Reply(w, 200, httpx.Object{"items": items, "total": n, "page": page, "per_page": size})
			return
		}
		p, e := a.Get(id, true)
		if errors.Is(e, sql.ErrNoRows) {
			httpx.Fail(w, 404)
			return
		}
		httpx.Check(e)
		httpx.Reply(w, 200, p)
	case "DELETE":
		res, e := a.DB.Exec("DELETE FROM phrases WHERE id=?", id)
		httpx.Check(e)
		if n, _ := res.RowsAffected(); n == 0 {
			httpx.Fail(w, 404)
			return
		}
		httpx.Reply(w, 204, nil)
	default:
		a.write(w, r, id)
	}
}

// write creates a phrase on POST and changes the given fields on PUT.
func (a *Service) write(w http.ResponseWriter, r *http.Request, id int64) {
	var req struct {
		Body, Source *string
		Private      *bool
		Created      *string `json:"created_at"`
	}
	create := r.Method == "POST"
	if !httpx.Decode(r, &req) || !create && (req.Created != nil || req.Body == nil && req.Source == nil && req.Private == nil) {
		httpx.Fail(w, 400)
		return
	}
	now := database.Stamp()
	next := Phrase{Created: now, Updated: now}
	if req.Created != nil {
		t, e := time.Parse(time.RFC3339, *req.Created)
		if e != nil {
			httpx.Reply(w, 400, "created_at 应为带时区的时间，例如 2026-01-02T15:04:05+08:00")
			return
		}
		next.Created = t.UTC().Format(stampLayout)
		next.Updated = next.Created
	}
	tx, e := a.DB.Begin()
	httpx.Check(e)
	defer tx.Rollback()
	if !create {
		next, e = a.scan(tx.QueryRow("SELECT "+fields+" FROM phrases WHERE id=?", id))
		if errors.Is(e, sql.ErrNoRows) {
			httpx.Fail(w, 404)
			return
		}
		httpx.Check(e)
	}
	before := next
	if req.Body != nil {
		next.Body = strings.TrimSpace(strings.ReplaceAll(*req.Body, "\r\n", "\n"))
	}
	if req.Source != nil {
		next.Source = strings.Join(strings.Fields(*req.Source), " ")
	}
	if req.Private != nil {
		next.Private = *req.Private
	}
	if next.Body == "" || utf8.RuneCountInString(next.Body) > maxBody || utf8.RuneCountInString(next.Source) > maxSource {
		httpx.Reply(w, 400, "正文应为 1 到 5000 字，来源不超过 500 字")
		return
	}
	// A client that retries, or imports twice, gets the phrase it already has.
	if next.Body != before.Body {
		same, e := a.scan(tx.QueryRow("SELECT "+fields+" FROM phrases WHERE body=? AND id!=? LIMIT 1", next.Body, id))
		if e == nil {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(409)
			json.NewEncoder(w).Encode(httpx.Object{"success": false, "error": "已有正文相同的片语", "data": same})
			return
		}
		if !errors.Is(e, sql.ErrNoRows) {
			httpx.Check(e)
		}
	}
	status := 200
	if create {
		res, e := tx.Exec("INSERT INTO phrases(body,source,private,created_at,updated_at) VALUES(?,?,?,?,?)", next.Body, next.Source, next.Private, next.Created, next.Updated)
		httpx.Check(e)
		id, e = res.LastInsertId()
		httpx.Check(e)
		status = 201
	} else {
		// Publishing or hiding a phrase does not revise it.
		if next.Body != before.Body || next.Source != before.Source {
			next.Updated = now
		}
		_, e = tx.Exec("UPDATE phrases SET body=?,source=?,private=?,updated_at=? WHERE id=?", next.Body, next.Source, next.Private, next.Updated, id)
		httpx.Check(e)
	}
	next.ID = id
	httpx.Check(tx.Commit())
	httpx.Reply(w, status, next)
}
