package app

import (
	"net/http"
	"os"
	"testing"

	"github.com/chancelyg/memento/internal/config"
	"github.com/chancelyg/memento/internal/httpx"
	"github.com/chancelyg/memento/internal/setting"
)

// Opt-in ephemeral fixture server. Never load or mutate a user's database.
func TestPreview(t *testing.T) {
	if os.Getenv("MEMENTO_TEST_PREVIEW") != "yes" {
		t.Skip("browser fixture")
	}
	c := setup(t)
	c.content()
	// Sign in with admin / test; the fixture has no TOTP.
	c.set(func(s *config.Security) { s.TOTP = "" })
	_, err := c.a.DB.Exec("UPDATE config SET site=?", httpx.Marshal(setting.Site{Name: "Memento", Nickname: "示例作者", Welcome: "你好，这里是示例站点。", Slogan: "记录技术实践与日常见闻。"}))
	httpx.Check(err)
	_, err = c.a.DB.Exec("INSERT INTO diaries(content,create_date) VALUES('六月的日记','2026-06-12'),('闰日','2024-02-29')")
	httpx.Check(err)
	t.Fatal(http.ListenAndServe("127.0.0.1:28467", c.h))
}
