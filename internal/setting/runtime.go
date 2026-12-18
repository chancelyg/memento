package setting

import (
	"database/sql"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/chancelyg/memento/internal/auth"
	"github.com/chancelyg/memento/internal/config"
	"github.com/chancelyg/memento/internal/httpx"
)

// Local reports whether v is served by this site: a root-relative path, or an
// absolute address under the configured site address.
func Local(v, origin string) bool {
	if strings.HasPrefix(v, "/") && !strings.HasPrefix(v, "//") && !strings.ContainsAny(v, "\\\r\n") {
		return true
	}
	return origin != "" && httpx.WebURL(v) && strings.HasPrefix(v, origin+"/")
}

var errMissing = errors.New("repository required")

// Runtime edits the deployment settings kept in the database. Secrets are
// generated here and returned once; only their digests or values are stored.
func (a *Service) Runtime(w http.ResponseWriter, r *http.Request) {
	if !a.Auth.Authorize(w, r, "") {
		return
	}
	out := httpx.Object{}
	var err error
	switch {
	case r.URL.Path == "/private/settings/runtime" && r.Method == "PUT":
		var req struct {
			Origin, Zone, Repository, Branch string
			TTL                              int
		}
		if !httpx.Decode(r, &req) {
			httpx.Fail(w, 400)
			return
		}
		err = a.Auth.Config.Update(func(c *config.Security, _ *sql.Tx) error {
			c.Origin = strings.TrimSuffix(strings.TrimSpace(req.Origin), "/")
			c.Zone = strings.TrimSpace(req.Zone)
			c.TTL = req.TTL
			repo, branch := strings.TrimSpace(req.Repository), strings.TrimSpace(req.Branch)
			if branch == "" {
				branch = "main"
			}
			if repo == "" {
				c.Repository, c.Branch, c.Webhook = "", "main", ""
				return nil
			}
			if repo != c.Repository || c.Webhook == "" {
				c.Webhook = auth.Token()
				out["webhook"] = c.Webhook
			}
			c.Repository, c.Branch = repo, branch
			return nil
		})
	case r.URL.Path == "/private/settings/webhook" && r.Method == "POST":
		err = a.Auth.Config.Update(func(c *config.Security, _ *sql.Tx) error {
			if c.Repository == "" {
				return errMissing
			}
			c.Webhook = auth.Token()
			out["webhook"] = c.Webhook
			return nil
		})
	case r.URL.Path == "/private/settings/deploy-key":
		var req struct{ Key string }
		if r.Method == "PUT" && !httpx.Decode(r, &req) {
			httpx.Fail(w, 400)
			return
		}
		err = a.Auth.Config.Update(func(c *config.Security, _ *sql.Tx) error {
			switch r.Method {
			case "PUT":
				c.DeployKey = strings.TrimSpace(req.Key) + "\n"
			case "POST":
				c.DeployKey = config.NewDeployKey()
			default:
				c.DeployKey = ""
			}
			return nil
		})
	case strings.HasPrefix(r.URL.Path, "/private/settings/keys/"):
		scope := chi.URLParam(r, "scope")
		if !slices.Contains(config.Scopes, scope) || r.Method != "POST" && r.Method != "DELETE" {
			httpx.Fail(w, 404)
			return
		}
		err = a.Auth.Config.Update(func(c *config.Security, _ *sql.Tx) error {
			if c.Keys == nil {
				c.Keys = map[string]string{}
			}
			if r.Method == "DELETE" {
				delete(c.Keys, scope)
				return nil
			}
			key := auth.Token()
			c.Keys[scope] = auth.Digest(key)
			out["key"] = key
			return nil
		})
	case r.URL.Path != "/private/settings/runtime" || r.Method != "GET":
		httpx.Fail(w, 405)
		return
	}
	if err != nil {
		httpx.Reply(w, 400, err.Error())
		return
	}
	c := a.Auth.Config.Get()
	keys := httpx.Object{}
	for _, scope := range config.Scopes {
		keys[scope] = c.Keys[scope] != ""
	}
	out["origin"], out["zone"], out["ttl"], out["repository"], out["branch"], out["keys"] = c.Origin, c.Zone, c.TTL, c.Repository, c.Branch, keys
	out["deploy_key"], _ = config.PublicKey(c.DeployKey)
	httpx.Reply(w, 200, out)
}
