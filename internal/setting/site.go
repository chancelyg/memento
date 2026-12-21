package setting

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/mail"
	"net/url"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/chancelyg/memento/internal/auth"
	"github.com/chancelyg/memento/internal/httpx"
)

type Service struct {
	DB   *sql.DB
	Auth *auth.Service
	mu   sync.Mutex
	site atomic.Pointer[Site]
}

type Site struct {
	CodeStyle  string `json:"code_style"`
	Name       string `json:"name"`
	Navigation string `json:"navigation"`
	Beacon     string `json:"beacon"`
	Welcome    string `json:"welcome"`
	Slogan     string `json:"slogan"`
	Contact    string `json:"contact"`
	Icon       string `json:"icon"`
	Nickname   string `json:"nickname"`
	Email      string `json:"email"`
	City       string `json:"city"`
	Homepage   string `json:"homepage"`
	Bio        string `json:"bio"`
}

// mailbox reports whether s is a bare address such as name@example.org.
func mailbox(s string) bool {
	a, err := mail.ParseAddress(s)
	return err == nil && a.Address == s
}

// ContactURL is the link behind the stored contact, which is either a web
// address or a mailbox.
func (s Site) ContactURL() string {
	if !mailbox(s.Contact) {
		return s.Contact
	}
	return "mailto:" + url.PathEscape(s.Contact)
}

const Navigation = "home posts notes refs favorites diary pages"

func ValidNavigation(value string) bool {
	seen := map[string]bool{}
	for _, name := range strings.Fields(value) {
		if !slices.Contains(strings.Fields(Navigation), name) || seen[name] {
			return false
		}
		seen[name] = true
	}
	return len(seen) == 0 || seen["diary"]
}

// Site returns the public profile. It is read from the database once and
// replaced in memory after each committed change.
func (a *Service) Site() Site {
	if s := a.site.Load(); s != nil {
		return *s
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if s := a.site.Load(); s != nil {
		return *s
	}
	var s Site
	var b []byte
	httpx.Check(a.DB.QueryRow("SELECT site FROM config").Scan(&b))
	httpx.Check(json.Unmarshal(b, &s))
	a.site.Store(&s)
	return s
}

func (a *Service) Handle(w http.ResponseWriter, r *http.Request) {
	if !a.Auth.Authorize(w, r) {
		return
	}
	external := strings.HasPrefix(r.URL.Path, "/api/")
	if r.Method == "PUT" {
		var patch map[string]string
		if !httpx.Decode(r, &patch) || len(patch) == 0 {
			httpx.Fail(w, 400)
			return
		}
		a.mu.Lock()
		defer a.mu.Unlock()
		tx, e := a.DB.Begin()
		httpx.Check(e)
		defer tx.Rollback()
		var raw string
		httpx.Check(tx.QueryRow("SELECT site FROM config").Scan(&raw))
		var s Site
		httpx.Check(json.Unmarshal([]byte(raw), &s))
		fields := map[string]*string{"name": &s.Name, "welcome": &s.Welcome, "slogan": &s.Slogan, "contact": &s.Contact, "icon": &s.Icon}
		if !external {
			fields["code_style"] = &s.CodeStyle
			fields["navigation"] = &s.Navigation
			fields["beacon"] = &s.Beacon
			fields["email"] = &s.Email
			fields["nickname"] = &s.Nickname
			fields["city"] = &s.City
			fields["homepage"] = &s.Homepage
			fields["bio"] = &s.Bio
		}
		for k, v := range patch {
			v = strings.TrimSpace(v)
			if fields[k] == nil || len([]rune(v)) > 500 || ((k == "name" || k == "nickname") && (v == "" || len([]rune(v)) > 30)) || (k == "homepage" && v != "" && !httpx.WebURL(v)) {
				httpx.Fail(w, 400)
				return
			}
			if k == "contact" && v != "" && !httpx.WebURL(v) && !mailbox(v) {
				httpx.Reply(w, 400, "联系方式应为邮箱，或以 http(s):// 开头的网址")
				return
			}
			if (k == "icon" || k == "beacon") && v != "" && !Local(v, a.Auth.Config.Get().Origin) {
				httpx.Fail(w, 400)
				return
			}
			if k == "code_style" && v != "ink" && v != "color" && v != "night" || k == "navigation" && !ValidNavigation(v) {
				httpx.Fail(w, 400)
				return
			}
			*fields[k] = v
		}
		_, e = tx.Exec("UPDATE config SET site=?", httpx.Marshal(s))
		httpx.Check(e)
		httpx.Check(tx.Commit())
		a.site.Store(&s)
	}
	s := a.Site()
	if external {
		httpx.Reply(w, 200, httpx.Object{"name": s.Name, "welcome": s.Welcome, "slogan": s.Slogan, "contact": s.Contact, "icon": s.Icon})
		return
	}
	httpx.Reply(w, 200, s)
}
