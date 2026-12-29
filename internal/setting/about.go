package setting

import (
	"encoding/json"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/chancelyg/memento/internal/content"
	"github.com/chancelyg/memento/internal/httpx"
)

// maxAbout bounds the about page, in characters, like a diary entry.
const maxAbout = 10000

// SyncAbout publishes the stored about page. While the owner has never saved
// one, it first takes over pages/about.md as older releases published it.
// It runs at startup and after each refresh.
func (a *Service) SyncAbout() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	var raw []byte
	if err := a.DB.QueryRow("SELECT site FROM config").Scan(&raw); err != nil {
		return err
	}
	var s Site
	if err := json.Unmarshal(raw, &s); err != nil {
		return err
	}
	if s.About == nil {
		old := a.Content.RetiredAbout()
		if old == nil {
			return nil
		}
		body := strings.TrimSpace(old.Body)
		page, err := content.About(body, old.Revised())
		if err != nil {
			log.Printf("%s was not taken over, write the about page in the admin: %v", old.File, err)
			return nil
		}
		s.About, s.AboutDate = &body, page.Date
		if _, err = a.DB.Exec("UPDATE config SET site=?", httpx.Marshal(s)); err != nil {
			return err
		}
		a.site.Store(&s)
		log.Printf("%s was taken over as the about page; edit it in the admin from now on", old.File)
	}
	if *s.About == "" {
		a.Content.SetAbout(nil)
		return nil
	}
	page, err := content.About(*s.About, s.AboutDate)
	if err != nil {
		// Keep the site up; the text is still there to edit.
		log.Printf("about page not shown: %v", err)
		return nil
	}
	a.Content.SetAbout(page)
	return nil
}

// About saves the about page, or only renders it under /preview.
func (a *Service) About(w http.ResponseWriter, r *http.Request) {
	if !a.Auth.Authorize(w, r) {
		return
	}
	var req struct{ Body string }
	if !httpx.Decode(r, &req) {
		httpx.Reply(w, 400, "内容无法读取，或超过 1 万字")
		return
	}
	body := strings.TrimSpace(strings.ReplaceAll(req.Body, "\r\n", "\n"))
	if len([]rune(body)) > maxAbout {
		httpx.Reply(w, 400, "内容不能超过 1 万字")
		return
	}
	date := time.Now().In(a.Auth.Config.Zone()).Format(time.DateOnly)
	page, err := content.About(body, date)
	if err != nil {
		httpx.Reply(w, 400, err.Error())
		return
	}
	if strings.HasSuffix(r.URL.Path, "/preview") {
		httpx.Reply(w, 200, httpx.Object{"html": page.HTML})
		return
	}
	if other := a.Content.Current().BySlug[content.AboutSlug]; other != nil && body != "" {
		httpx.Reply(w, 400, "slug about 已被文章 "+other.File+" 使用，请先修改那篇文章的 slug")
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	tx, err := a.DB.Begin()
	httpx.Check(err)
	defer tx.Rollback()
	var raw []byte
	httpx.Check(tx.QueryRow("SELECT site FROM config").Scan(&raw))
	var s Site
	httpx.Check(json.Unmarshal(raw, &s))
	s.About, s.AboutDate = &body, date
	_, err = tx.Exec("UPDATE config SET site=?", httpx.Marshal(s))
	httpx.Check(err)
	httpx.Check(tx.Commit())
	a.site.Store(&s)
	if body == "" {
		page = nil
	}
	a.Content.SetAbout(page)
	w.WriteHeader(http.StatusNoContent)
}
