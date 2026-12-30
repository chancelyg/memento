package setting

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/chancelyg/memento/internal/httpx"
	"github.com/chancelyg/memento/internal/media"
)

// IconPath is where an uploaded site icon is served.
const IconPath = "/media/icon.png"

// Icon serves the uploaded site icon and lets the owner replace or remove it.
// An upload becomes a 256px square PNG and is set as the site's icon.
func (a *Service) Icon(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		var b []byte
		var rev string
		err := a.DB.QueryRow("SELECT revision,image FROM site_icon WHERE id=1").Scan(&rev, &b)
		if err == sql.ErrNoRows {
			httpx.Fail(w, 404)
			return
		}
		httpx.Check(err)
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("ETag", `"`+rev+`"`)
		if r.URL.Query().Get("v") == rev {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "public, no-cache")
		}
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(b))
		return
	}
	if !a.Auth.Authorize(w, r) {
		return
	}
	var data []byte
	var rev string
	if r.Method == http.MethodPut {
		raw, err := io.ReadAll(r.Body)
		if err != nil || len(raw) > media.MaxImage {
			httpx.Fail(w, 413)
			return
		}
		cfg, format, err := image.DecodeConfig(bytes.NewReader(raw))
		if err != nil || (format != "jpeg" && format != "png") || cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > 20000000 {
			httpx.Reply(w, 400, "请选择 PNG 或 JPEG 图片")
			return
		}
		pic, _, err := image.Decode(bytes.NewReader(raw))
		if err != nil {
			httpx.Reply(w, 400, "请选择 PNG 或 JPEG 图片")
			return
		}
		var buf bytes.Buffer
		httpx.Check(png.Encode(&buf, media.Square(pic, 256)))
		data = buf.Bytes()
		rev = fmt.Sprintf("%x", sha256.Sum256(data))[:16]
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	tx, err := a.DB.Begin()
	httpx.Check(err)
	defer tx.Rollback()
	var raw string
	httpx.Check(tx.QueryRow("SELECT site FROM config").Scan(&raw))
	var s Site
	httpx.Check(json.Unmarshal([]byte(raw), &s))
	if data != nil {
		_, err = tx.Exec("INSERT OR REPLACE INTO site_icon(id,revision,image) VALUES(1,?,?)", rev, data)
		s.Icon = IconPath + "?v=" + rev
	} else {
		_, err = tx.Exec("DELETE FROM site_icon WHERE id=1")
		if strings.HasPrefix(s.Icon, IconPath) {
			s.Icon = ""
		}
	}
	httpx.Check(err)
	_, err = tx.Exec("UPDATE config SET site=?", httpx.Marshal(s))
	httpx.Check(err)
	httpx.Check(tx.Commit())
	a.site.Store(&s)
	httpx.Reply(w, 200, httpx.Object{"icon": s.Icon})
}
