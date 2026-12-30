package favorite

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/chancelyg/memento/internal/auth"
	"github.com/chancelyg/memento/internal/database"
	"github.com/chancelyg/memento/internal/httpx"
	"github.com/chancelyg/memento/internal/media"
)

type Service struct {
	DB   *sql.DB
	Auth *auth.Service
}

const favFields = "id,type,name,url,aka,genres,release_date,rating,summary,extra,image IS NOT NULL,sort_date,created_at,updated_at"

var Kinds = map[string]string{"book": "图书", "game": "游戏", "movie": "电影"}

func scanFavorite(row database.Scanner) (httpx.Object, error) {
	var id int64
	var kind, name, sort, created, updated, extra string
	var link, aka, genres, release, summary *string
	var rating *float64
	var image bool
	e := row.Scan(&id, &kind, &name, &link, &aka, &genres, &release, &rating, &summary, &extra, &image, &sort, &created, &updated)
	if e != nil {
		return nil, e
	}
	var src any
	if image {
		src = fmt.Sprintf("/api/favorites/%d/image?v=%s", id, posterVersion(updated))
	}
	var x map[string]any
	var aliases, types any
	if aka != nil {
		json.Unmarshal([]byte(*aka), &aliases)
	}
	if genres != nil {
		json.Unmarshal([]byte(*genres), &types)
	}
	if types == nil {
		types = []any{}
	}
	if json.Unmarshal([]byte(extra), &x) != nil || x == nil {
		x = map[string]any{}
	}
	return httpx.Object{"id": id, "type": kind, "name": name, "url": link, "aka": aliases, "genres": types, "release_date": release, "rating": rating, "summary": summary, "extra": x, "has_image": image, "image_url": src, "sort_date": sort, "created_at": created, "updated_at": updated}, nil
}

func (a *Service) List(kind, q string, page, size int) ([]httpx.Object, int) {
	tx, e := a.DB.Begin()
	httpx.Check(e)
	defer tx.Rollback()
	where := " FROM favorites WHERE (?='' OR type=?) AND instr(lower(name),lower(?))>0"
	var n int
	httpx.Check(tx.QueryRow("SELECT count(*)"+where, kind, kind, q).Scan(&n))
	rows, e := tx.Query("SELECT "+favFields+where+" ORDER BY sort_date DESC,id DESC LIMIT ? OFFSET ?", kind, kind, q, size, (page-1)*size)
	httpx.Check(e)
	defer rows.Close()
	out := []httpx.Object{}
	for rows.Next() {
		v, e := scanFavorite(rows)
		httpx.Check(e)
		out = append(out, v)
	}
	httpx.Check(rows.Err())
	httpx.Check(tx.Commit())
	return out, n
}

func canonicalKind(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "电影", "movie":
		return "movie"
	case "图书", "book":
		return "book"
	case "游戏", "game":
		return "game"
	}
	return s
}

// normalize checks the plain fields. today is the collection date given to a
// new entry that names none.
func normalize(m httpx.Object, create bool, today string) (httpx.Object, bool) {
	out := httpx.Object{}
	for _, k := range strings.Fields("type name sort_date url release_date summary") {
		v, ok := m[k]
		if !ok {
			continue
		}
		if v == nil && (k == "url" || k == "release_date" || k == "summary") {
			out[k] = nil
			continue
		}
		s, ok := v.(string)
		if !ok {
			return nil, false
		}
		s = strings.TrimSpace(s)
		if k == "type" {
			s = canonicalKind(s)
		}
		if k == "type" && Kinds[s] == "" || (k == "name" || k == "sort_date") && s == "" || k == "url" && s != "" && !httpx.WebURL(s) {
			return nil, false
		}
		if s == "" {
			out[k] = nil
		} else {
			out[k] = s
		}
	}
	if create {
		if out["type"] == nil || out["name"] == nil {
			return nil, false
		}
		if out["sort_date"] == nil {
			out["sort_date"] = today
		}
	}
	if v, ok := m["rating"]; ok {
		n, valid := v.(float64)
		if v != nil && (!valid || n < 0 || n > 10) {
			return nil, false
		}
		out["rating"] = v
	}
	for _, k := range []string{"aka", "genres"} {
		v, ok := m[k]
		if !ok {
			continue
		}
		if v == nil {
			out[k] = nil
			continue
		}
		if k == "genres" {
			switch v.(type) {
			case string:
				v = []any{v}
			case []any:
			default:
				return nil, false
			}
		}
		out[k] = httpx.Marshal(v)
	}
	return out, true
}

func (a *Service) Handle(w http.ResponseWriter, r *http.Request) {
	if r.Method != "GET" || strings.HasPrefix(r.URL.Path, "/private/") {
		if !a.Auth.Authorize(w, r) {
			return
		}
	}
	id := httpx.ID(r)
	if r.Method == "GET" {
		if chi.URLParam(r, "id") != "" {
			v, e := a.Get(id)
			if e == sql.ErrNoRows {
				httpx.Fail(w, 404)
				return
			}
			httpx.Check(e)
			httpx.Reply(w, 200, v)
			return
		}
		q := r.URL.Query()
		p, s, ok := httpx.Paging(q)
		kind := canonicalKind(q.Get("type"))
		if !ok || kind != "" && Kinds[kind] == "" {
			httpx.Fail(w, 400)
			return
		}
		items, n := a.List(kind, strings.TrimSpace(q.Get("q")), p, s)
		httpx.Reply(w, 200, httpx.Object{"items": items, "total": n, "page": p, "per_page": s})
		return
	}
	if r.Method == "DELETE" {
		res, e := a.DB.Exec("DELETE FROM favorites WHERE id=?", id)
		httpx.Check(e)
		if n, _ := res.RowsAffected(); n == 0 {
			httpx.Fail(w, 404)
			return
		}
		httpx.Reply(w, 204, nil)
		return
	}
	create := r.Method == "POST"
	var m httpx.Object
	if !httpx.Decode(r, &m) {
		httpx.Fail(w, 400)
		return
	}
	values, ok := normalize(m, create, time.Now().In(a.Auth.Config.Zone()).Format(time.DateOnly))
	if !ok {
		httpx.Fail(w, 400)
		return
	}
	// An update drops the poster with "image_base64": null.
	raw, has := m["image_base64"]
	if _, remote := m["image_url"]; has && raw == nil && !remote && !create {
		values["image"], values["image_mime"] = nil, nil
		delete(m, "image_base64")
	}
	b, e := imageInput(r.Context(), m, create)
	if e != nil {
		httpx.Reply(w, 400, e.Error())
		return
	}
	if b != nil {
		values["image"] = b
		values["image_mime"] = media.Raster(b)
	}
	delta, valid := m["extra"].(map[string]any)
	if !valid && m["extra"] != nil {
		httpx.Fail(w, 400)
		return
	}
	if delta == nil {
		delta = map[string]any{}
	}
	for _, k := range strings.Fields("developer publisher platforms director writers cast country language duration imdb author isbn pages price binding series") {
		if v, ok := m[k]; ok {
			if _, has := delta[k]; !has {
				delta[k] = v
			}
		}
	}
	if len(values) == 0 && len(delta) == 0 {
		httpx.Fail(w, 400)
		return
	}
	tx, e := a.DB.Begin()
	httpx.Check(e)
	defer tx.Rollback()
	extra := httpx.Object{}
	if !create {
		var raw string
		e = tx.QueryRow("SELECT extra FROM favorites WHERE id=?", id).Scan(&raw)
		if errors.Is(e, sql.ErrNoRows) {
			httpx.Fail(w, 404)
			return
		}
		httpx.Check(e)
		if len(delta) > 0 {
			httpx.Check(json.Unmarshal([]byte(raw), &extra))
		}
	}
	if len(delta) > 0 {
		for k, v := range delta {
			extra[k] = v
		}
		values["extra"] = httpx.Marshal(extra)
	}
	values["updated_at"] = database.Stamp()
	if create {
		values["created_at"] = values["updated_at"]
	}
	// Column names are taken exclusively from the whitelist above.
	cols, slots, args := []string{}, []string{}, []any{}
	for k, v := range values {
		cols = append(cols, k)
		slots = append(slots, "?")
		args = append(args, v)
	}
	status := 200
	if create {
		res, e := tx.Exec("INSERT INTO favorites("+strings.Join(cols, ",")+") VALUES("+strings.Join(slots, ",")+")", args...)
		httpx.Check(e)
		id, e = res.LastInsertId()
		httpx.Check(e)
		status = 201
	} else {
		_, e = tx.Exec("UPDATE favorites SET "+strings.Join(cols, "=?,")+"=? WHERE id=?", append(args, id)...)
		httpx.Check(e)
	}
	v, e := scanFavorite(tx.QueryRow("SELECT "+favFields+" FROM favorites WHERE id=?", id))
	httpx.Check(e)
	httpx.Check(tx.Commit())
	httpx.Reply(w, status, v)
}

func (a *Service) Get(id int64) (httpx.Object, error) {
	return scanFavorite(a.DB.QueryRow("SELECT "+favFields+" FROM favorites WHERE id=?", id))
}
