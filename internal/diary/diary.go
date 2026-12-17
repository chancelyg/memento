package diary

import (
	"database/sql"
	"errors"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"

	"github.com/chancelyg/memento/internal/auth"
	"github.com/chancelyg/memento/internal/database"
	"github.com/chancelyg/memento/internal/httpx"
)

type Service struct {
	DB   *sql.DB
	Auth *auth.Service
}

type diary struct {
	ID      int64   `json:"id"`
	Content string  `json:"content"`
	Date    string  `json:"create_date"`
	Created *string `json:"created_at"`
	Updated *string `json:"updated_at"`
	Version int64   `json:"version"`
}

func scanDiary(row database.Scanner) (d diary, e error) {
	e = row.Scan(&d.ID, &d.Content, &d.Date, &d.Created, &d.Updated, &d.Version)
	return
}

const diaryFields = "id,content,create_date,created_at,updated_at,version"

func (a *Service) diaryList(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	page, size, ok := httpx.Paging(q)
	if httpx.Number(q, "per_page", 24) > 100 && page > 0 && page <= math.MaxInt32 {
		size = 100
		ok = true
	}
	start, end, order := q.Get("start_date"), q.Get("end_date"), q.Get("sort")
	if !ok || start != "" && !httpx.Date(start) || end != "" && !httpx.Date(end) || end != "" && start > end || order != "" && order != "asc" && order != "desc" {
		httpx.Fail(w, 400)
		return
	}
	if order == "" {
		order = "desc"
	}
	if end == "" {
		end = "9999-12-31"
	}
	where := " FROM diaries WHERE deleted_at IS NULL AND create_date BETWEEN ? AND ? AND instr(lower(content),lower(?))>0"
	args := []any{start, end, strings.TrimSpace(q.Get("q"))}
	tx, e := a.DB.Begin()
	httpx.Check(e)
	defer tx.Rollback()
	var total int
	httpx.Check(tx.QueryRow("SELECT count(*)"+where, args...).Scan(&total))
	rows, e := tx.Query("SELECT "+diaryFields+where+" ORDER BY create_date "+order+",id "+order+" LIMIT ? OFFSET ?", append(args, size, (page-1)*size)...)
	httpx.Check(e)
	defer rows.Close()
	out := []diary{}
	for rows.Next() {
		v, e := scanDiary(rows)
		httpx.Check(e)
		out = append(out, v)
	}
	httpx.Check(rows.Err())
	httpx.Check(tx.Commit())
	httpx.Reply(w, 200, httpx.Object{"items": out, "page": page, "per_page": size, "total": total})
}

// Only the first visible entry is anchored to the wall clock.
func nextDate(latest sql.NullString, today time.Time) (string, bool) {
	if !latest.Valid {
		return today.Format(time.DateOnly), true
	}
	t, err := time.Parse(time.DateOnly, latest.String)
	if err != nil || latest.String >= "9999-12-31" {
		return "", false
	}
	return t.AddDate(0, 0, 1).Format(time.DateOnly), true
}

func (a *Service) Handle(w http.ResponseWriter, r *http.Request) {
	if !a.Auth.Authorize(w, r, "diaries") {
		return
	}
	id := httpx.ID(r)
	if r.Method == "GET" && chi.URLParam(r, "id") == "" {
		a.diaryList(w, r)
		return
	}
	var payload struct {
		Content string
		Date    string `json:"create_date"`
	}
	if r.Method == "POST" || r.Method == "PATCH" {
		if !httpx.Decode(r, &payload) {
			httpx.Fail(w, 400)
			return
		}
		if payload.Date != "" && (r.Method != "POST" || !httpx.Date(payload.Date)) {
			httpx.Fail(w, 400)
			return
		}
		payload.Content = strings.TrimSpace(payload.Content)
		if payload.Content == "" || utf8.RuneCountInString(payload.Content) > 10000 {
			httpx.Fail(w, 400)
			return
		}
	}
	var match int64
	if vals := r.Header.Values("If-Match"); len(vals) > 0 && (r.Method == "PATCH" || r.Method == "DELETE") {
		raw := vals[0]
		match, _ = strconv.ParseInt(strings.Trim(raw, "\""), 10, 64)
		if len(vals) != 1 || match <= 0 || raw != "\""+strconv.FormatInt(match, 10)+"\"" {
			httpx.Fail(w, 400)
			return
		}
	}
	tx, e := a.DB.Begin()
	httpx.Check(e)
	defer tx.Rollback()
	now := database.Stamp()
	status := 200
	if r.Method == "POST" {
		day := payload.Date
		if day == "" {
			var latest sql.NullString
			httpx.Check(tx.QueryRow("SELECT max(create_date) FROM diaries WHERE deleted_at IS NULL").Scan(&latest))
			var ok bool
			day, ok = nextDate(latest, time.Now().In(a.Auth.Config.Zone()))
			if !ok {
				httpx.Fail(w, 409)
				return
			}
		} else {
			var exists bool
			httpx.Check(tx.QueryRow("SELECT EXISTS(SELECT 1 FROM diaries WHERE create_date=? AND deleted_at IS NULL)", day).Scan(&exists))
			if exists {
				httpx.Fail(w, 409)
				return
			}
		}
		res, e := tx.Exec("INSERT INTO diaries(content,create_date,created_at,updated_at) VALUES(?,?,?,?)", payload.Content, day, now, now)
		httpx.Check(e)
		id, e = res.LastInsertId()
		httpx.Check(e)
		status = 201
	}
	d, e := scanDiary(tx.QueryRow("SELECT "+diaryFields+" FROM diaries WHERE id=? AND deleted_at IS NULL", id))
	if errors.Is(e, sql.ErrNoRows) {
		httpx.Fail(w, 404)
		return
	}
	httpx.Check(e)
	if r.Method == "PATCH" || r.Method == "DELETE" {
		if match != 0 && match != d.Version {
			httpx.Fail(w, 412)
			return
		}
		if d.Version == math.MaxInt64 {
			httpx.Fail(w, 409)
			return
		}
		d.Version++
		d.Updated = &now
		if r.Method == "DELETE" {
			_, e = tx.Exec("UPDATE diaries SET version=?,updated_at=?,deleted_at=? WHERE id=?", d.Version, now, now, id)
			status = 204
		} else {
			d.Content = payload.Content
			_, e = tx.Exec("UPDATE diaries SET version=?,updated_at=?,content=? WHERE id=?", d.Version, now, d.Content, id)
		}
		httpx.Check(e)
	}
	httpx.Check(tx.Commit())
	if status != 204 {
		w.Header().Set("ETag", strconv.Quote(strconv.FormatInt(d.Version, 10)))
	}
	httpx.Reply(w, status, d)
}
