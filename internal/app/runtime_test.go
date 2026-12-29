package app

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/chancelyg/memento/internal/auth"
	"github.com/chancelyg/memento/internal/config"
	"github.com/chancelyg/memento/internal/database"
	"github.com/chancelyg/memento/internal/httpx"
)

// adopt keeps the session a credential change signed this browser into.
func (c *client) adopt(res *httptest.ResponseRecorder) {
	c.t.Helper()
	if res.Code != 200 {
		c.t.Fatalf("got %d: %s", res.Code, res.Body.String())
	}
	c.cookie = res.Result().Cookies()[0]
	c.csrf = field(res.Body.String(), "csrf_token")
}

func TestFirstRunRequiresPasswordChange(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	password, err := initialize(dir)
	if err != nil || len(password) != 20 {
		t.Fatal("initialize", err)
	}
	if _, err = initialize(dir); err == nil {
		t.Fatal("initialize replaced an existing database")
	}
	a, err := openApp(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer a.DB.Close()
	c := &client{t: t, a: a, h: a.Router()}
	if cfg := c.cfg(); cfg.TOTP != "" || cfg.Origin != "" || len(c.a.Auth.Keys()) != 0 || !cfg.MustChangePassword {
		t.Fatal("unexpected defaults")
	}
	res := c.send("POST", "/session", httpx.Marshal(httpx.Object{"username": "admin", "password": password}), "", "")
	c.adopt(res)
	if field(res.Body.String(), "must_change_password") != "true" {
		t.Fatal("change not requested")
	}
	c.expect("POST", "/private/keys", `{"name":"x","days":0}`, 403)
	if body := c.expect("GET", "/private/diaries", "", 403); !strings.Contains(body, auth.PasswordChange) {
		t.Fatal(body)
	}
	if loc := c.send("GET", "/profile", "", "", "").Header().Get("Location"); loc != "/admin" {
		t.Fatal("profile page not redirected", loc)
	}
	if page := c.expect("GET", "/admin", "", 200); !strings.Contains(page, `id="account-password"`) || strings.Contains(page, `id="tabs"`) {
		t.Fatal("must-change page shows more than the password")
	}
	if page := c.expect("GET", "/", "", 200); !strings.Contains(page, "设置新密码") || strings.Contains(page, `href="/diary"`) || strings.Contains(page, "/admin#") {
		t.Fatal("must-change menu")
	}
	change := func(current, next string) *httptest.ResponseRecorder {
		return c.send("PUT", "/private/account/password", httpx.Marshal(httpx.Object{"current": current, "password": next}), "", "")
	}
	for _, bad := range [][2]string{{"wrong", "long enough"}, {password, "short"}, {password, password}} {
		if change(bad[0], bad[1]).Code != 400 {
			t.Fatal("accepted", bad)
		}
	}
	old := c.cookie
	c.adopt(change(password, "a new password"))
	c.expect("GET", "/private/diaries", "", 200)
	c.cookie = old
	c.expect("GET", "/session", "", 401)
}

func TestOptionalTOTP(t *testing.T) {
	c := setup(t)
	c.login()
	reset := func() { _, e := c.a.DB.Exec("UPDATE otp SET step=-1"); httpx.Check(e) }
	code := func(secret string) string { return auth.OTP(secret, time.Now().Unix()/30) }
	// Reuse the exact step the login consumed; the wall clock may have moved on.
	var used int64
	httpx.Check(c.a.DB.QueryRow("SELECT step FROM otp").Scan(&used))
	off := httpx.Marshal(httpx.Object{"current": "test", "code": auth.OTP(c.cfg().TOTP, used)})
	if c.send("DELETE", "/private/account/totp", off, "", "").Code != 400 {
		t.Fatal("reused code disabled TOTP")
	}
	reset()
	c.adopt(c.send("DELETE", "/private/account/totp", off, "", ""))
	c.cookie = nil
	res := c.send("POST", "/session", `{"username":"admin","password":"test"}`, "", "")
	c.adopt(res)
	if field(res.Body.String(), "totp") != "false" {
		t.Fatal("TOTP still on")
	}
	// A proposal needs the current password first.
	c.expect("POST", "/private/account/totp", `{"current":"wrong"}`, 400)
	proposal := c.expect("POST", "/private/account/totp", `{"current":"test"}`, 200)
	secret := field(proposal, "secret")
	if !strings.HasPrefix(field(proposal, "qr"), "data:image/png;base64,") || !strings.HasPrefix(field(proposal, "uri"), "otpauth://totp/") {
		t.Fatal(proposal)
	}
	if c.cfg().TOTP != "" {
		t.Fatal("proposal was stored")
	}
	if c.send("PUT", "/private/account/totp", httpx.Marshal(httpx.Object{"current": "test", "secret": secret, "code": "000000"}), "", "").Code != 400 {
		t.Fatal("wrong code enabled TOTP")
	}
	c.adopt(c.send("PUT", "/private/account/totp", httpx.Marshal(httpx.Object{"current": "test", "secret": secret, "code": code(secret)}), "", ""))
	if c.cfg().TOTP != secret {
		t.Fatal("TOTP not stored")
	}
	reset()
	c.cookie = nil
	c.login()
	// Verifying the password changes nothing and keeps the session.
	c.expect("POST", "/private/account/verify", `{"current":"wrong"}`, 400)
	c.expect("POST", "/private/account/verify", `{"current":"test"}`, 200)
	c.expect("GET", "/private/settings/runtime", "", 200)
	c.adopt(c.send("PUT", "/private/account/login", `{"current":"test","username":"writer","password":""}`, "", ""))
	if c.cfg().Username != "writer" || c.send("PUT", "/private/account/login", `{"current":"test","username":" "}`, "", "").Code != 400 {
		t.Fatal("username")
	}
	// A short password rejects the whole change, login name included.
	c.expect("PUT", "/private/account/login", `{"current":"test","username":"other","password":"short"}`, 400)
	c.adopt(c.send("PUT", "/private/account/login", `{"current":"test","username":"author","password":"a new password"}`, "", ""))
	c.cookie = nil
	if cfg := c.cfg(); cfg.Username != "author" || c.send("POST", "/session", `{"username":"author","password":"a new password"}`, "", "").Code != 200 {
		t.Fatal("login change", cfg.Username)
	}
}

func TestOriginMustMatchHost(t *testing.T) {
	c := setup(t)
	login := `{"username":"admin","password":"test"}`
	for _, other := range []string{"http://example.com:8080", "http://other.example", "null", "http://example.com/"} {
		r := httptest.NewRequest("POST", "/session", strings.NewReader(login))
		r.Header.Set("Origin", other)
		w := httptest.NewRecorder()
		c.h.ServeHTTP(w, r)
		if w.Code != 403 {
			t.Fatal("accepted origin", other)
		}
	}
	r := httptest.NewRequest("POST", "/session", strings.NewReader(login))
	r.Host = "example.com:8080"
	r.Header.Set("Origin", "https://example.com:8080")
	w := httptest.NewRecorder()
	c.h.ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatal("same host refused", w.Code)
	}
}

func TestRuntimeSettings(t *testing.T) {
	c := setup(t)
	c.login()
	put := func(body string) *httptest.ResponseRecorder {
		return c.send("PUT", "/private/settings/runtime", body, "", "")
	}
	for _, bad := range []string{
		`{"origin":"ftp://x","zone":"UTC","ttl":7,"repository":"","branch":""}`,
		`{"origin":"","zone":"Mars/Base","ttl":7,"repository":"","branch":""}`,
		`{"origin":"","zone":"UTC","ttl":0,"repository":"","branch":""}`,
		`{"origin":"","zone":"UTC","ttl":7,"repository":"owner/notes","branch":""}`,
	} {
		if put(bad).Code != 400 {
			t.Fatal("accepted", bad)
		}
	}
	res := put(`{"origin":"https://blog.example/","zone":"Pacific/Kiritimati","ttl":30,"repository":"https://git.example/owner/notes.git","branch":""}`)
	webhook := field(res.Body.String(), "webhook")
	cfg := c.cfg()
	if res.Code != 200 || cfg.Origin != "https://blog.example" || cfg.TTL != 30 || cfg.Branch != "main" || cfg.Webhook != webhook || len(webhook) != 64 {
		t.Fatal(res.Body.String())
	}
	if c.a.Config.Zone().String() != "Pacific/Kiritimati" {
		t.Fatal("zone not applied")
	}
	if !strings.Contains(c.expect("GET", "/rss.xml", "", 200), "https://blog.example/") {
		t.Fatal("site address not used")
	}
	if strings.Contains(put(`{"origin":"","zone":"UTC","ttl":7,"repository":"https://git.example/owner/notes.git","branch":"dev"}`).Body.String(), "webhook") || c.cfg().Webhook != webhook {
		t.Fatal("same repository rotated the webhook")
	}
	if field(c.expect("POST", "/private/settings/webhook", "", 200), "webhook") == webhook {
		t.Fatal("webhook not rotated")
	}
	put(`{"origin":"","zone":"UTC","ttl":7,"repository":"","branch":""}`)
	if cfg = c.cfg(); cfg.Repository != "" || cfg.Webhook != "" {
		t.Fatal("repository not cleared")
	}
	c.expect("POST", "/private/settings/webhook", "", 400)

	c.expect("GET", "/admin", "", 200)
}

func TestAbsoluteLinksFollowRequest(t *testing.T) {
	c := setup(t)
	c.content()
	r := httptest.NewRequest("GET", "/rss.xml", nil)
	r.Header.Set("X-Forwarded-Proto", "https")
	w := httptest.NewRecorder()
	c.h.ServeHTTP(w, r)
	if !strings.Contains(w.Body.String(), "<link>https://example.com/p/") {
		t.Fatal(w.Body.String())
	}
	c.login()
	c.expect("PUT", "/private/settings/site", `{"icon":"/media/home.jpg"}`, 200)
	c.expect("PUT", "/private/settings/site", `{"icon":"//evil.example/x.png"}`, 400)
	c.expect("PUT", "/private/settings/site", `{"icon":"https://evil.example/x.png"}`, 400)
}

func TestEnvironmentAndStartupChecks(t *testing.T) {
	work := t.TempDir()
	t.Chdir(work)
	t.Setenv("MEMENTO_LISTEN", "")
	t.Setenv("MEMENTO_DATA", "from-system")
	httpx.Check(os.WriteFile(".env", []byte("# comment\nMEMENTO_DATA=from-file\nexport MEMENTO_LISTEN=\"0.0.0.0:9000\"\n"), 0600))
	os.Unsetenv("MEMENTO_LISTEN")
	httpx.Check(loadEnv(".env"))
	if env("MEMENTO_DATA", "") != "from-system" || env("MEMENTO_LISTEN", "") != "0.0.0.0:9000" || env("MEMENTO_MISSING", "x") != "x" {
		t.Fatal("environment precedence")
	}
	httpx.Check(os.WriteFile(".env", []byte("not a pair\n"), 0600))
	if loadEnv(".env") == nil {
		t.Fatal("accepted malformed .env")
	}
	httpx.Check(os.Remove(".env"))

	dir := filepath.Join(work, "site")
	t.Setenv("MEMENTO_DATA", dir)
	if Run([]string{"refresh"}) == nil || database.Exists(dir) {
		t.Fatal("refresh created a site")
	}

	if _, err := initialize(dir); err != nil {
		t.Fatal(err)
	}
	db, err := database.Open(dir, false)
	httpx.Check(err)
	_, err = db.Exec("PRAGMA foreign_keys=OFF; INSERT INTO comments(slug,parent,author,body,status,owner,created) VALUES('x',99,'a','b','approved',0,'now')")
	httpx.Check(err)
	httpx.Check(db.Close())
	if _, err = openApp(dir); err == nil || !strings.Contains(err.Error(), "foreign key") {
		t.Fatal("dangling reference accepted", err)
	}
	db, err = database.Open(dir, true)
	if err == nil {
		db.Close()
		t.Fatal("create replaced a database")
	}
}

func TestSecretBackfillAndReset(t *testing.T) {
	c := setup(t)
	_, err := c.a.DB.Exec(`UPDATE config SET security=json_remove(security,'$.Secret')`)
	httpx.Check(err)
	store, err := config.Load(c.a.DB)
	if err != nil || len(store.Get().Secret) != 64 {
		t.Fatal("secret not backfilled", err)
	}
	c.login()
	httpx.Check(c.a.DB.Close())
	t.Setenv("MEMENTO_DATA", c.a.Content.Dir)
	t.Chdir(t.TempDir())
	if err = Run([]string{"reset-admin"}); err != nil {
		t.Fatal(err)
	}
	a, err := openApp(c.a.Content.Dir)
	httpx.Check(err)
	defer a.DB.Close()
	cfg := a.Config.Get()
	var keys int
	httpx.Check(a.DB.QueryRow("SELECT count(*) FROM api_keys").Scan(&keys))
	if cfg.TOTP != "" || !cfg.MustChangePassword || keys != 5 {
		t.Fatal("reset-admin")
	}
	var sessions int
	httpx.Check(a.DB.QueryRow("SELECT count(*) FROM sessions").Scan(&sessions))
	if sessions != 0 {
		t.Fatal("sessions kept")
	}
}

func TestDeployKey(t *testing.T) {
	c := setup(t)
	c.login()
	const path = "/private/settings/deploy-key"
	if field(c.expect("GET", "/private/settings/runtime", "", 200), "deploy_key") != "" {
		t.Fatal("key before setup")
	}
	// Keys are only generated here; none can be pasted or removed.
	c.expect("PUT", path, `{"key":"not a key"}`, 405)
	c.expect("DELETE", path, "", 405)
	public := field(c.expect("POST", path, "", 200), "deploy_key")
	if !strings.HasPrefix(public, "ssh-ed25519 ") || c.cfg().DeployKey == "" {
		t.Fatal("generated key", public)
	}
	private := c.cfg().DeployKey
	// html/template writes "+" as "&#43;".
	shown := map[string]string{
		c.expect("GET", "/private/settings/runtime", "", 200): strings.Fields(public)[1],
		c.expect("GET", "/admin", "", 200):                    strings.ReplaceAll(strings.Fields(public)[1], "+", "&#43;"),
	}
	for body, want := range shown {
		if strings.Contains(body, strings.Split(private, "\n")[1]) || !strings.Contains(body, want) {
			t.Fatal("private key exposed or public key missing")
		}
	}
	if again := field(c.expect("POST", path, "", 200), "deploy_key"); again == public || c.cfg().DeployKey == private {
		t.Fatal("key not replaced")
	}
}

func TestRepositoryURLs(t *testing.T) {
	for url, name := range map[string]string{
		"https://github.com/owner/repo.git":         "owner/repo",
		"https://git.example:8443/group/repo":       "group/repo",
		"git@github.com:owner/repo.git":             "owner/repo",
		"ssh://git@git.example:2222/owner/repo.git": "owner/repo",
	} {
		if !config.ValidRepo(config.Security{Repository: url, Branch: "main"}) || config.RepoName(url) != name {
			t.Error("rejected", url)
		}
	}
	for _, url := range []string{"owner/repo", "file:///tmp/repo", "ext::sh -c id", "http://github.com/o/r", "https://user:token@github.com/o/r", "-oProxyCommand=x@h:p", "git@-h:o/r", "https://github.com/o/r?x=1", "/srv/repo.git"} {
		if config.ValidRepo(config.Security{Repository: url, Branch: "main"}) {
			t.Error("accepted", url)
		}
	}
}

func TestAPIKeys(t *testing.T) {
	c := setup(t)
	verify := func(key string) int { return c.send("GET", "/api/auth/verify", "", key, "").Code }
	c.expect("POST", "/private/keys", `{"name":"x","days":30}`, 401)
	c.login()
	for _, bad := range []string{`{"name":"x","days":7}`, `{"name":" ","days":30}`, `{"name":"x"}`, `{"name":"` + strings.Repeat("长", 41) + `","days":0}`} {
		c.expect("POST", "/private/keys", bad, 400)
	}
	created := map[int]string{}
	for _, days := range []int{30, 90, 180, 0} {
		res := c.expect("POST", "/private/keys", fmt.Sprintf(`{"name":"工具 %d","days":%d}`, days, days), 201)
		created[days] = field(res, "key")
		if !strings.HasPrefix(created[days], "memento_") || len(created[days]) != 72 || verify(created[days]) != 200 {
			t.Fatal("new key", res)
		}
	}
	// Every key reaches every API, but never a session-only page.
	for _, ep := range [][2]string{{"GET", "/api/diaries"}, {"GET", "/api/settings/site"}, {"GET", "/api/comments/pending"}} {
		if c.send(ep[0], ep[1], "", created[0], "").Code != 200 {
			t.Fatal(ep)
		}
	}
	var list []map[string]any
	var raw struct{ Data json.RawMessage }
	httpx.Check(json.Unmarshal([]byte(c.expect("GET", "/private/keys", "", 200)), &raw))
	httpx.Check(json.Unmarshal(raw.Data, &list))
	if len(list) != 9 || list[0]["name"] != "工具 0" || list[0]["expires"].(float64) != 0 || strings.Contains(string(raw.Data), created[0]) {
		t.Fatal(string(raw.Data))
	}
	days := (list[3]["expires"].(float64) - list[3]["created"].(float64)) / 86400
	if list[3]["name"] != "工具 30" || days < 29 || days > 31 {
		t.Fatal("expiry", days)
	}
	// An expired key is listed but refused.
	_, err := c.a.DB.Exec("UPDATE api_keys SET expires=? WHERE id=?", time.Now().Unix()-1, list[3]["id"])
	httpx.Check(err)
	if verify(created[30]) != 401 || !strings.Contains(c.expect("GET", "/admin", "", 200), "已过期") {
		t.Fatal("expired key")
	}
	// The digest alone, a key without the prefix, or two keys are refused.
	for _, bad := range []string{strings.TrimPrefix(created[90], "memento_"), auth.Digest(created[90]), "memento_"} {
		if verify(bad) != 401 {
			t.Fatal("accepted", bad)
		}
	}
	r := httptest.NewRequest("GET", "/api/auth/verify", nil)
	r.Header.Add("X-API-Key", created[90])
	r.Header.Add("X-API-Key", created[180])
	w := httptest.NewRecorder()
	c.h.ServeHTTP(w, r)
	if w.Code != 401 {
		t.Fatal("two keys")
	}
	c.expect("DELETE", fmt.Sprintf("/private/keys/%v", list[2]["id"]), "", 204)
	c.expect("DELETE", fmt.Sprintf("/private/keys/%v", list[2]["id"]), "", 404)
	c.expect("PUT", fmt.Sprintf("/private/keys/%v", list[1]["id"]), `{"name":"y"}`, 405)
	if verify(created[90]) != 401 || verify(created[180]) != 200 {
		t.Fatal("delete")
	}
	c.cookie = nil
	if c.send("POST", "/private/keys", `{"name":"x","days":0}`, created[180], "").Code != 401 {
		t.Fatal("key managed keys")
	}
}

func TestSettingsCards(t *testing.T) {
	c := setup(t)
	c.login()
	// Each card sends only its own fields; the others keep their values.
	c.expect("PUT", "/private/settings/runtime", `{"origin":"https://blog.example","zone":"UTC","ttl":7,"repository":"https://git.example/o/r.git","branch":"dev","plantuml":""}`, 200)
	c.expect("PUT", "/private/settings/runtime", `{"ttl":30}`, 200)
	c.expect("PUT", "/private/settings/runtime", `{"permit_days":15}`, 200)
	c.expect("PUT", "/private/settings/runtime", `{"permit_days":2}`, 400)
	c.expect("PUT", "/private/settings/runtime", `{"plantuml":"https://uml.example/plantuml"}`, 200)
	c.expect("PUT", "/private/settings/runtime", `{"branch":"main"}`, 400)
	cfg := c.cfg()
	if cfg.TTL != 30 || cfg.PermitDays != 15 || cfg.Origin != "https://blog.example" || cfg.Zone != "UTC" || cfg.Repository != "https://git.example/o/r.git" || cfg.Branch != "dev" || cfg.PlantUML != "https://uml.example/plantuml" || cfg.Webhook == "" {
		t.Fatalf("%+v", cfg)
	}
	admin := c.expect("GET", "/admin", "", 200)
	for _, want := range []string{`id="panel-review"`, `id="panel-navigation"`, "https://blog.example/hooks/github", "访问统计", `id="deploy-key"`, `<option value="15" selected>15 天</option>`} {
		if !strings.Contains(admin, want) {
			t.Fatal("admin lacks", want)
		}
	}
	_, articles, _ := strings.Cut(admin, `<section id="panel-publish"`)
	articles, _, _ = strings.Cut(articles, `<section id="panel-`)
	if !strings.Contains(articles, `name="permit_days"`) || strings.Count(admin, `name="permit_days"`) != 1 {
		t.Fatal("reading permit is not an article setting")
	}
	if loc := c.send("GET", "/profile", "", "", "").Header().Get("Location"); loc != "/admin#site" {
		t.Fatal("old profile address", loc)
	}
	if strings.Contains(admin, `href="/diary" aria-controls`) || !strings.Contains(admin, `id="panel-login"`) || !strings.Contains(admin, `value="30"`) || !strings.Contains(admin, `name="nickname"`) {
		t.Fatal("settings placement")
	}
}

func TestSiteIcon(t *testing.T) {
	c := setup(t)
	var buf bytes.Buffer
	httpx.Check(png.Encode(&buf, image.NewNRGBA(image.Rect(0, 0, 900, 600))))
	c.expect("PUT", "/private/settings/icon", buf.String(), 401)
	c.login()
	c.expect("PUT", "/private/settings/icon", "<svg/>", 400)
	icon := field(c.expect("PUT", "/private/settings/icon", buf.String(), 200), "icon")
	if !strings.HasPrefix(icon, "/media/icon.png?v=") || c.a.Settings.Site().Icon != icon {
		t.Fatal("icon not set", icon)
	}
	res := c.send("GET", "/media/icon.png", "", "", "")
	pic, err := png.Decode(res.Body)
	if res.Code != 200 || res.Header().Get("Content-Type") != "image/png" || err != nil || pic.Bounds().Dx() != 256 || pic.Bounds().Dy() != 256 {
		t.Fatal("icon not served", res.Code, err)
	}
	if !strings.Contains(c.expect("GET", "/", "", 200), `rel="icon" href="`+icon+`"`) {
		t.Fatal("icon not linked")
	}
	c.expect("DELETE", "/private/settings/icon", "", 200)
	c.expect("GET", "/media/icon.png", "", 404)
	if c.a.Settings.Site().Icon != "" {
		t.Fatal("icon kept")
	}
}
