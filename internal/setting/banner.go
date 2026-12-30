package setting

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"time"

	"github.com/chancelyg/memento/internal/httpx"
	"github.com/chancelyg/memento/internal/media"
)

// BannerVersion is the uploaded homepage photo's revision, or "" without one.
func (a *Service) BannerVersion() string {
	var rev string
	err := a.DB.QueryRow("SELECT revision FROM site_banner WHERE id=1").Scan(&rev)
	if err == sql.ErrNoRows {
		return ""
	}
	httpx.Check(err)
	return rev
}

func (a *Service) Banner(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		var b []byte
		var rev string
		err := a.DB.QueryRow("SELECT revision,image FROM site_banner WHERE id=1").Scan(&rev, &b)
		if err == sql.ErrNoRows {
			httpx.Fail(w, 404)
			return
		}
		httpx.Check(err)
		w.Header().Set("Content-Type", media.Raster(b))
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
	if r.Method == http.MethodDelete {
		_, err := a.DB.Exec("DELETE FROM site_banner WHERE id=1")
		httpx.Check(err)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	raw, err := io.ReadAll(r.Body)
	if err != nil || len(raw) > media.MaxImage {
		httpx.Fail(w, 413)
		return
	}
	Config, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || (format != "jpeg" && format != "png") || Config.Width <= 0 || Config.Height <= 0 || int64(Config.Width)*int64(Config.Height) > 20000000 {
		httpx.Fail(w, 400)
		return
	}
	// Re-encode locally: never serve EXIF, embedded GPS or trailing data.
	pic, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		httpx.Fail(w, 400)
		return
	}
	var buf bytes.Buffer
	if format == "png" {
		err = png.Encode(&buf, pic)
	} else {
		err = jpeg.Encode(&buf, pic, &jpeg.Options{Quality: 90})
	}
	if err != nil || buf.Len() > media.MaxImage {
		httpx.Fail(w, 400)
		return
	}
	rev := fmt.Sprintf("%x", sha256.Sum256(buf.Bytes()))
	_, err = a.DB.Exec("INSERT OR REPLACE INTO site_banner(id,revision,image) VALUES(1,?,?)", rev, buf.Bytes())
	httpx.Check(err)
	w.WriteHeader(http.StatusNoContent)
}
