package auth

import (
	"crypto/hmac"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base32"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/chancelyg/memento/internal/config"
	"github.com/chancelyg/memento/internal/httpx"
)

type Service struct {
	DB     *sql.DB
	Config *config.Store
}

// PasswordChange is the error returned while the initial password is unchanged.
const PasswordChange = "password_change_required"

func Token() string { return config.Token() }

func Digest(s string) string { x := sha256.Sum256([]byte(s)); return hex.EncodeToString(x[:]) }
func Equal(a, b string) bool { return a != "" && subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }

func (a *Service) Key(w http.ResponseWriter, r *http.Request, scope string) bool {
	if len(r.Header.Values("X-API-Key")) != 1 || !Equal(a.Config.Get().Keys[scope], Digest(r.Header.Get("X-API-Key"))) {
		httpx.Fail(w, 401)
		return false
	}
	return true
}

// sessionHash binds stored tokens to the credentials, so changing the username,
// password or TOTP secret invalidates every session and pending challenge.
func sessionHash(c config.Security, raw string) string {
	return Digest(httpx.Marshal([]string{c.Username, c.Hash, c.TOTP, raw}))
}

func (a *Service) CSRF(r *http.Request) string {
	c, e := r.Cookie("memento")
	if e != nil {
		return ""
	}
	var s string
	e = a.DB.QueryRow("SELECT csrf FROM sessions WHERE token=? AND expires>?", sessionHash(a.Config.Get(), c.Value), time.Now().Unix()).Scan(&s)
	if e == sql.ErrNoRows {
		return ""
	}
	httpx.Check(e)
	return s
}

// Origin accepts a browser write only when its Origin names the host the
// request was sent to. The reverse proxy must pass the original Host header.
func (a *Service) Origin(r *http.Request) bool {
	values := r.Header.Values("Origin")
	if len(values) != 1 {
		return false
	}
	u, e := url.Parse(values[0])
	return e == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" && values[0] == u.Scheme+"://"+u.Host && strings.EqualFold(u.Host, r.Host)
}

// Base is the absolute address used in links: the configured site address,
// or the address this request reached.
func (a *Service) Base(r *http.Request) string {
	if origin := a.Config.Get().Origin; origin != "" {
		return origin
	}
	scheme := "http"
	if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

func (a *Service) Authorize(w http.ResponseWriter, r *http.Request, scope string) bool {
	if strings.HasPrefix(r.URL.Path, "/api/") {
		return a.Key(w, r, scope)
	}
	csrf := a.CSRF(r)
	if csrf == "" {
		httpx.Fail(w, 401)
		return false
	}
	if r.Method != "GET" && (!a.Origin(r) || len(r.Header.Values("X-csrf-Token")) != 1 || !Equal(csrf, r.Header.Get("X-csrf-Token"))) {
		httpx.Fail(w, 403)
		return false
	}
	if a.Config.Get().MustChangePassword && strings.HasPrefix(r.URL.Path, "/private/") && r.URL.Path != "/private/account/password" {
		httpx.Reply(w, 403, PasswordChange)
		return false
	}
	return true
}

func (a *Service) Cookie(w http.ResponseWriter, r *http.Request, name, value string, age int) {
	http.SetCookie(w, &http.Cookie{Name: name, Value: value, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode, Secure: strings.HasPrefix(a.Base(r), "https:"), MaxAge: age})
}

func OTP(secret string, step int64) string {
	Key, err := base32.StdEncoding.DecodeString(secret)
	httpx.Check(err)
	h := hmac.New(sha1.New, Key)
	h.Write(binary.BigEndian.AppendUint64(nil, uint64(step)))
	b := h.Sum(nil)
	n := binary.BigEndian.Uint32(b[b[19]&15:]) & 0x7fffffff
	return fmt.Sprintf("%06d", n%1000000)
}

// matchOTP returns the accepted time step for code, or -1.
func matchOTP(secret, code string, now int64) int64 {
	step := int64(-1)
	for i := now/30 - 1; i <= now/30+1; i++ {
		if Equal(OTP(secret, i), code) {
			step = i
		}
	}
	return step
}

// consumeOTP records step so a code is never accepted twice.
func consumeOTP(tx *sql.Tx, step int64) bool {
	res, e := tx.Exec("UPDATE otp SET step=? WHERE step<?", step, step)
	httpx.Check(e)
	n, _ := res.RowsAffected()
	return step >= 0 && n == 1
}

// newSession stores a session for c inside tx. The caller sets the cookie
// only after the transaction commits.
func newSession(tx *sql.Tx, c config.Security, now int64) (token, csrf string) {
	_, e := tx.Exec("DELETE FROM sessions WHERE expires<=?", now)
	httpx.Check(e)
	token, csrf = Token(), Token()
	_, e = tx.Exec("INSERT INTO sessions VALUES(?,?,?)", sessionHash(c, token), csrf, now+int64(c.TTL*86400))
	httpx.Check(e)
	return token, csrf
}

func (a *Service) started(w http.ResponseWriter, r *http.Request, c config.Security, token, csrf string) {
	a.Cookie(w, r, "memento", token, c.TTL*86400)
	httpx.Reply(w, 200, httpx.Object{"username": c.Username, "csrf_token": csrf, "must_change_password": c.MustChangePassword, "totp": c.TOTP != ""})
}

func (a *Service) Session(w http.ResponseWriter, r *http.Request) {
	c := a.Config.Get()
	if r.Method != "POST" {
		if !a.Authorize(w, r, "") {
			return
		}
		if r.Method == "DELETE" {
			cookie, _ := r.Cookie("memento")
			_, e := a.DB.Exec("DELETE FROM sessions WHERE token=?", sessionHash(c, cookie.Value))
			httpx.Check(e)
			a.Cookie(w, r, "memento", "", -1)
			httpx.Reply(w, 204, nil)
			return
		}
		httpx.Reply(w, 200, httpx.Object{"username": c.Username, "csrf_token": a.CSRF(r), "must_change_password": c.MustChangePassword, "totp": c.TOTP != ""})
		return
	}
	if !a.Origin(r) {
		httpx.Fail(w, 403)
		return
	}
	var req struct{ Username, Password, Challenge, Code string }
	if !httpx.Decode(r, &req) {
		httpx.Fail(w, 400)
		return
	}
	now := time.Now().Unix()
	if req.Challenge == "" {
		if req.Code != "" || len(req.Password) > 72 || bcrypt.CompareHashAndPassword([]byte(c.Hash), []byte(req.Password)) != nil || !Equal(req.Username, c.Username) {
			httpx.Fail(w, 401)
			return
		}
		if c.TOTP == "" {
			tx, e := a.DB.Begin()
			httpx.Check(e)
			defer tx.Rollback()
			token, csrf := newSession(tx, c, now)
			httpx.Check(tx.Commit())
			a.started(w, r, c, token, csrf)
			return
		}
		v := Token()
		_, e := a.DB.Exec("DELETE FROM challenges WHERE expires<=?", now)
		httpx.Check(e)
		res, e := a.DB.Exec("INSERT INTO challenges(token,expires) SELECT ?,? WHERE (SELECT count(*) FROM challenges)<64", sessionHash(c, v), now+300)
		httpx.Check(e)
		if n, _ := res.RowsAffected(); n == 0 {
			httpx.Fail(w, 429)
			return
		}
		httpx.Reply(w, 200, httpx.Object{"requires_totp": true, "challenge": v})
		return
	}
	if req.Username != "" || req.Password != "" || c.TOTP == "" {
		httpx.Fail(w, 400)
		return
	}
	tx, e := a.DB.Begin()
	httpx.Check(e)
	defer tx.Rollback()
	hash := sessionHash(c, req.Challenge)
	res, e := tx.Exec("UPDATE challenges SET attempts=attempts+1 WHERE token=? AND expires>? AND attempts<5", hash, now)
	httpx.Check(e)
	if n, _ := res.RowsAffected(); n == 0 {
		httpx.Fail(w, 401)
		return
	}
	if !consumeOTP(tx, matchOTP(c.TOTP, req.Code, now)) {
		httpx.Check(tx.Commit())
		httpx.Fail(w, 401)
		return
	}
	_, e = tx.Exec("DELETE FROM challenges WHERE token=?", hash)
	httpx.Check(e)
	token, csrf := newSession(tx, c, now)
	httpx.Check(tx.Commit())
	a.started(w, r, c, token, csrf)
}
