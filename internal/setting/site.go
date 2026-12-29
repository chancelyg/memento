package setting

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/chancelyg/memento/internal/auth"
	"github.com/chancelyg/memento/internal/content"
	"github.com/chancelyg/memento/internal/httpx"
)

type Service struct {
	DB   *sql.DB
	Auth *auth.Service
	// Content shows the about page, whose text is kept here.
	Content *content.Service
	mu      sync.Mutex
	site    atomic.Pointer[Site]
}

type Site struct {
	CodeStyle  string `json:"code_style"`
	Name       string `json:"name"`
	Navigation string `json:"navigation"`
	// Beacon is the analytics script as entered: a <script> tag or an address.
	Beacon string `json:"beacon"`
	// CSP is "off" when the owner allows an analytics script from another
	// site. Anything else, including a missing value, keeps the strict policy.
	CSP      string `json:"csp"`
	Welcome  string `json:"welcome"`
	Slogan   string `json:"slogan"`
	Contact  string `json:"contact"`
	Icon     string `json:"icon"`
	Nickname string `json:"nickname"`
	Email    string `json:"email"`
	City     string `json:"city"`
	Homepage string `json:"homepage"`
	Bio      string `json:"bio"`
	// About is the Markdown of the about page: nil until one is saved or
	// taken over, "" when the owner removed it. AboutDate is its last change.
	About     *string `json:"about,omitempty"`
	AboutDate string  `json:"about_date,omitempty"`
}

// ContactURL is the link behind the stored contact, which is either a web
// address or a mailbox.
func (s Site) ContactURL() string {
	if !httpx.Mailbox(s.Contact) {
		return s.Contact
	}
	return "mailto:" + url.PathEscape(s.Contact)
}

// Navigation is the default public navigation. The key of the about page is
// "pages", as stored by earlier releases. Values stored by earlier
// versions may also contain "diary", which readers skip.
const Navigation = "home posts notes refs phrases favorites pages"

func ValidNavigation(value string) bool {
	seen := map[string]bool{}
	for _, name := range strings.Fields(value) {
		if !slices.Contains(strings.Fields(Navigation), name) || seen[name] {
			return false
		}
		seen[name] = true
	}
	return true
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
			fields["csp"] = &s.CSP
			fields["email"] = &s.Email
			fields["nickname"] = &s.Nickname
			fields["city"] = &s.City
			fields["homepage"] = &s.Homepage
			fields["bio"] = &s.Bio
		}
		for k, v := range patch {
			v = strings.TrimSpace(v)
			limit := 500
			if k == "beacon" {
				limit = 2000
			}
			if fields[k] == nil || len([]rune(v)) > limit || ((k == "name" || k == "nickname") && (v == "" || len([]rune(v)) > 30)) || (k == "homepage" && v != "" && !httpx.WebURL(v)) {
				httpx.Fail(w, 400)
				return
			}
			if k == "contact" && v != "" && !httpx.WebURL(v) && !httpx.Mailbox(v) {
				httpx.Reply(w, 400, "联系方式应为邮箱，或以 http(s):// 开头的网址")
				return
			}
			if k == "icon" && v != "" && !Local(v, a.Auth.Config.Get().Origin) {
				httpx.Fail(w, 400)
				return
			}
			if k == "code_style" && v != "ink" && v != "color" && v != "night" || k == "navigation" && !ValidNavigation(v) || k == "csp" && v != "on" && v != "off" {
				httpx.Fail(w, 400)
				return
			}
			*fields[k] = v
		}
		_, script := patch["beacon"]
		_, policy := patch["csp"]
		if script || policy {
			t, err := ParseTracker(s.Beacon, a.Auth.Base(r))
			if err != nil {
				httpx.Reply(w, 400, err.Error())
				return
			}
			if s.CSP != "off" && t.Origin != "" {
				httpx.Reply(w, 400, "这是外站脚本，需要先关闭内容安全策略（CSP）")
				return
			}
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
