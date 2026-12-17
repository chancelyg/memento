package auth

import (
	"crypto/rand"
	"database/sql"
	"encoding/base32"
	"encoding/base64"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
	"rsc.io/qr"

	"github.com/chancelyg/memento/internal/config"
	"github.com/chancelyg/memento/internal/httpx"
)

var errRejected = errors.New("rejected")

// RandomPassword returns a password that is easy to copy from a log line.
func RandomPassword() string {
	const alphabet = "abcdefghijkmnpqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	b := make([]byte, 20)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	for i := range b {
		b[i] = alphabet[int(b[i])%len(alphabet)]
	}
	return string(b)
}

func NewTOTP() string {
	b := make([]byte, 20)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base32.StdEncoding.EncodeToString(b)
}

// Account changes the administrator's own credentials. Every change revokes
// all sessions and signs the current browser in again.
func (a *Service) Account(w http.ResponseWriter, r *http.Request) {
	if !a.Authorize(w, r, "") {
		return
	}
	route := strings.TrimPrefix(r.URL.Path, "/private/account/")
	if route == "totp" && r.Method == "POST" {
		// A proposal only: nothing is stored until a code from it is confirmed.
		c := a.Config.Get()
		secret := NewTOTP()
		uri := "otpauth://totp/" + url.PathEscape("Memento:"+c.Username) + "?" + url.Values{"secret": {strings.TrimRight(secret, "=")}, "issuer": {"Memento"}}.Encode()
		code, err := qr.Encode(uri, qr.M)
		httpx.Check(err)
		httpx.Reply(w, 200, httpx.Object{"secret": secret, "uri": uri, "qr": "data:image/png;base64," + base64.StdEncoding.EncodeToString(code.PNG())})
		return
	}
	var req struct{ Current, Password, Username, Secret, Code string }
	if !httpx.Decode(r, &req) {
		httpx.Fail(w, 400)
		return
	}
	now := time.Now().Unix()
	var token, csrf string
	err := a.Config.Update(func(c *config.Security, tx *sql.Tx) error {
		if len(req.Current) > 72 || bcrypt.CompareHashAndPassword([]byte(c.Hash), []byte(req.Current)) != nil {
			return errRejected
		}
		switch {
		case route == "password" && r.Method == "PUT":
			if len(req.Password) < 8 || len(req.Password) > 72 || req.Password == req.Current {
				return errRejected
			}
			hash, e := bcrypt.GenerateFromPassword([]byte(req.Password), 12)
			httpx.Check(e)
			c.Hash = string(hash)
			c.MustChangePassword = false
		case route == "username" && r.Method == "PUT":
			c.Username = req.Username
		case route == "totp" && r.Method == "PUT":
			step := int64(-1)
			if config.ValidTOTP(req.Secret) {
				step = matchOTP(req.Secret, req.Code, now)
			}
			if step < 0 {
				return errRejected
			}
			// A new secret has no used codes yet; record this one so the
			// next login needs a later code.
			if _, e := tx.Exec("UPDATE otp SET step=max(step,?)", step); e != nil {
				return e
			}
			c.TOTP = req.Secret
		case route == "totp" && r.Method == "DELETE":
			if c.TOTP == "" || !consumeOTP(tx, matchOTP(c.TOTP, req.Code, now)) {
				return errRejected
			}
			c.TOTP = ""
		default:
			return errRejected
		}
		if _, e := tx.Exec("DELETE FROM sessions;DELETE FROM challenges"); e != nil {
			return e
		}
		token, csrf = newSession(tx, *c, now)
		return nil
	})
	if err == errRejected {
		httpx.Fail(w, 400)
		return
	}
	if err != nil {
		httpx.Reply(w, 400, err.Error())
		return
	}
	a.started(w, r, a.Config.Get(), token, csrf)
}
