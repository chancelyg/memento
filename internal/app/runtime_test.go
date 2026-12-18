package app

import (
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
	if cfg := c.cfg(); cfg.TOTP != "" || cfg.Origin != "" || len(cfg.Keys) != 0 || !cfg.MustChangePassword {
		t.Fatal("unexpected defaults")
	}
	res := c.send("POST", "/session", httpx.Marshal(httpx.Object{"username": "admin", "password": password}), "", "")
	c.adopt(res)
	if field(res.Body.String(), "must_change_password") != "true" {
		t.Fatal("change not requested")
	}
	if body := c.expect("GET", "/private/diaries", "", 403); !strings.Contains(body, auth.PasswordChange) {
		t.Fatal(body)
	}
	if loc := c.send("GET", "/admin", "", "", "").Header().Get("Location"); loc != "/profile" {
		t.Fatal("admin page not redirected", loc)
	}
	c.expect("GET", "/profile", "", 200)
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
	proposal := c.expect("POST", "/private/account/totp", "", 200)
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
	c.adopt(c.send("PUT", "/private/account/username", `{"current":"test","username":"writer"}`, "", ""))
	if c.cfg().Username != "writer" || c.send("PUT", "/private/account/username", `{"current":"test","username":" "}`, "", "").Code != 400 {
		t.Fatal("username")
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

	verify := func(key string) int { return c.send("GET", "/api/auth/verify", "", key, "").Code }
	key := field(c.expect("POST", "/private/settings/keys/favorites", "", 200), "key")
	if verify("favorites") != 401 || verify(key) != 200 {
		t.Fatal("key not rotated")
	}
	c.expect("DELETE", "/private/settings/keys/favorites", "", 200)
	if verify(key) != 401 {
		t.Fatal("key not revoked")
	}
	c.expect("POST", "/private/settings/keys/admin", "", 404)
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
	if cfg.TOTP != "" || !cfg.MustChangePassword || cfg.Keys["site"] != auth.Digest("site") {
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
	c.expect("PUT", path, `{"key":"not a key"}`, 400)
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
	c.expect("DELETE", path, "", 200)
	if c.cfg().DeployKey != "" {
		t.Fatal("not deleted")
	}
	if field(c.expect("PUT", path, httpx.Marshal(httpx.Object{"key": private}), 200), "deploy_key") != public {
		t.Fatal("pasted key")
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
