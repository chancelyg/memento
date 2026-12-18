package auth

import (
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"

	"github.com/chancelyg/memento/internal/httpx"
)

// KeyPrefix starts every API key, so a leaked one is easy to recognise.
const KeyPrefix = "memento_"

// Lifetimes are the validity periods, in days, a key can be issued with;
// 0 means it never expires.
var Lifetimes = []int{30, 90, 180, 0}

// APIKey is what the administration shows of a key. The key itself is only
// returned once, when it is created.
type APIKey struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	Prefix  string `json:"prefix"`
	Created int64  `json:"created"`
	Expires int64  `json:"expires"` // 0: never
	Expired bool   `json:"expired"`
}

// CreatedDate and ExpiresDate format the times in the site's time zone.
func (k APIKey) CreatedDate(zone *time.Location) string {
	return time.Unix(k.Created, 0).In(zone).Format(time.DateOnly)
}

func (k APIKey) ExpiresDate(zone *time.Location) string {
	if k.Expires == 0 {
		return ""
	}
	return time.Unix(k.Expires, 0).In(zone).Format(time.DateOnly)
}

// Key accepts a request that carries one unexpired API key. Every key grants
// all /api/ operations; none grants session-only ones.
func (a *Service) Key(w http.ResponseWriter, r *http.Request) bool {
	values := r.Header.Values("X-API-Key")
	if len(values) == 1 && strings.HasPrefix(values[0], KeyPrefix) {
		var id int64
		err := a.DB.QueryRow("SELECT id FROM api_keys WHERE digest=? AND (expires IS NULL OR expires>?)", Digest(values[0]), time.Now().Unix()).Scan(&id)
		if err == nil {
			return true
		}
	}
	httpx.Fail(w, 401)
	return false
}

// Keys lists the API keys, newest first.
func (a *Service) Keys() []APIKey {
	rows, err := a.DB.Query("SELECT id,name,prefix,created,coalesce(expires,0) FROM api_keys ORDER BY id DESC")
	httpx.Check(err)
	defer rows.Close()
	now := time.Now().Unix()
	out := []APIKey{}
	for rows.Next() {
		var k APIKey
		httpx.Check(rows.Scan(&k.ID, &k.Name, &k.Prefix, &k.Created, &k.Expires))
		k.Expired = k.Expires != 0 && k.Expires <= now
		out = append(out, k)
	}
	httpx.Check(rows.Err())
	return out
}

// HandleKeys lists, creates and deletes API keys for the signed-in owner.
// Keys cannot be edited: replace one by creating another and deleting it.
func (a *Service) HandleKeys(w http.ResponseWriter, r *http.Request) {
	if !a.Authorize(w, r) {
		return
	}
	switch r.Method {
	case "GET":
		httpx.Reply(w, 200, a.Keys())
	case "POST":
		var req struct {
			Name string
			Days *int
		}
		if !httpx.Decode(r, &req) {
			httpx.Fail(w, 400)
			return
		}
		name := strings.TrimSpace(req.Name)
		if name == "" || utf8.RuneCountInString(name) > 40 || req.Days == nil || !slices.Contains(Lifetimes, *req.Days) {
			httpx.Reply(w, 400, "名称为 1–40 个字符，有效期为 30、90、180 天或不过期")
			return
		}
		key := KeyPrefix + Token()
		now := time.Now()
		var expires any
		if *req.Days > 0 {
			expires = now.AddDate(0, 0, *req.Days).Unix()
		}
		res, err := a.DB.Exec("INSERT INTO api_keys(name,prefix,digest,created,expires) VALUES(?,?,?,?,?)", name, key[:len(KeyPrefix)+6], Digest(key), now.Unix(), expires)
		httpx.Check(err)
		id, _ := res.LastInsertId()
		httpx.Reply(w, 201, httpx.Object{"id": id, "key": key})
	case "DELETE":
		id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
		if err != nil {
			httpx.Fail(w, 404)
			return
		}
		res, err := a.DB.Exec("DELETE FROM api_keys WHERE id=?", id)
		httpx.Check(err)
		if n, _ := res.RowsAffected(); n == 0 {
			httpx.Fail(w, 404)
			return
		}
		httpx.Reply(w, 204, nil)
	default:
		httpx.Fail(w, 405)
	}
}
