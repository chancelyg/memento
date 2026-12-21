package httpx

import (
	"encoding/json"
	"io"
	"math"
	"net/http"
	"net/mail"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
)

type Object map[string]any

func Marshal(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(b)
}

func Decode(r *http.Request, v any) bool {
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	return d.Decode(v) == nil && d.Decode(new(any)) == io.EOF
}

func Reply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if status == 204 {
		return
	}
	result := Object{"success": status < 400}
	if status >= 400 {
		result["error"] = v
	} else {
		result["data"] = v
	}
	json.NewEncoder(w).Encode(result)
}

func Fail(w http.ResponseWriter, status int) { Reply(w, status, http.StatusText(status)) }
func Check(err error) {
	if err != nil {
		panic(err)
	}
}

func ID(r *http.Request) int64 { v, _ := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64); return v }
func Number(q url.Values, k string, def int) int {
	if !q.Has(k) {
		return def
	}
	n, e := strconv.Atoi(q.Get(k))
	if e != nil {
		return 0
	}
	return n
}

func Paging(q url.Values) (int, int, bool) {
	p, s := Number(q, "page", 1), Number(q, "per_page", 24)
	return p, s, p > 0 && p <= math.MaxInt32 && s > 0 && s <= 100
}

func Date(s string) bool {
	_, e := time.Parse(time.DateOnly, s)
	return e == nil && !strings.HasPrefix(s, "0000")
}

func WebURL(s string) bool {
	u, e := url.Parse(s)
	return e == nil && u.Hostname() != "" && u.User == nil && (u.Scheme == "http" || u.Scheme == "https")
}

// Mailbox reports whether s is a bare address such as name@example.org.
func Mailbox(s string) bool {
	a, err := mail.ParseAddress(s)
	return err == nil && a.Address == s
}
