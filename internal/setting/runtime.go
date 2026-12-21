package setting

import (
	"database/sql"
	"errors"
	"net/http"
	"strings"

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
	if !a.Auth.Authorize(w, r) {
		return
	}
	out := httpx.Object{}
	var err error
	switch {
	case r.URL.Path == "/private/settings/runtime" && r.Method == "PUT":
		// Each settings card sends only its own fields; absent ones keep
		// their value. Repository and branch belong together.
		var req struct {
			Origin, Zone, Repository, Branch, PlantUML *string
			TTL                                        *int
			PermitDays                                 *int `json:"permit_days"`
		}
		if !httpx.Decode(r, &req) || req.Branch != nil && req.Repository == nil {
			httpx.Fail(w, 400)
			return
		}
		err = a.Auth.Config.Update(func(c *config.Security, _ *sql.Tx) error {
			if req.Origin != nil {
				c.Origin = strings.TrimSuffix(strings.TrimSpace(*req.Origin), "/")
			}
			if req.Zone != nil {
				c.Zone = strings.TrimSpace(*req.Zone)
			}
			if req.TTL != nil {
				c.TTL = *req.TTL
			}
			if req.PermitDays != nil {
				c.PermitDays = *req.PermitDays
			}
			if req.PlantUML != nil {
				c.PlantUML = strings.TrimSuffix(strings.TrimSpace(*req.PlantUML), "/")
			}
			if req.Repository == nil {
				return nil
			}
			repo, branch := strings.TrimSpace(*req.Repository), "main"
			if req.Branch != nil && strings.TrimSpace(*req.Branch) != "" {
				branch = strings.TrimSpace(*req.Branch)
			}
			if repo == "" {
				c.Repository, c.Branch, c.Webhook, c.Hooked = "", "main", "", 0
				return nil
			}
			if repo != c.Repository || c.Webhook == "" {
				c.Webhook, c.Hooked = auth.Token(), 0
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
			c.Webhook, c.Hooked = auth.Token(), 0
			out["webhook"] = c.Webhook
			return nil
		})
	case r.URL.Path == "/private/settings/deploy-key" && r.Method == "POST":
		// The key is only ever generated here, so its private half never
		// passes through a browser.
		err = a.Auth.Config.Update(func(c *config.Security, _ *sql.Tx) error {
			c.DeployKey = config.NewDeployKey()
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
	out["origin"], out["zone"], out["ttl"], out["repository"], out["branch"], out["plantuml"] = c.Origin, c.Zone, c.TTL, c.Repository, c.Branch, c.PlantUML
	out["permit_days"] = c.PermitDays
	out["deploy_key"], _ = config.PublicKey(c.DeployKey)
	httpx.Reply(w, 200, out)
}
