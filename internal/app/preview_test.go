package app

import (
	"net/http"
	"os"
	"strings"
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
	for _, p := range []struct {
		body, source, created string
		private               bool
	}{
		{"吾生也有涯，而知也无涯。", "《庄子·养生主》", "2026-06-12T13:40:00.000Z", false},
		{"我步入丛林，因为我希望生活得有意义，希望活得深刻，汲取生命中所有的精华。", "梭罗《瓦尔登湖》 https://www.gutenberg.org/ebooks/205", "2026-06-12T04:05:00.000Z", false},
		{"把每天最清醒的两个小时留给最难的事，其余的时间怎么安排都不算浪费。", "", "2026-06-09T04:00:00.000Z", true},
		{"燕子去了，有再来的时候；杨柳枯了，有再青的时候；桃花谢了，有再开的时候。但是，聪明的，你告诉我，我们的日子为什么一去不复返呢？", "朱自清《匆匆》", "2026-05-28T04:00:00.000Z", false},
		{strings.Repeat("这是一段比较长的摘录，用来检查折叠和换行。", 20) + "\n\n第二段。", "https://example.org/a/very/long/path/that/needs/to/wrap/on/narrow/screens", "2026-05-03T04:00:00.000Z", false},
		{"**先问 Why，再看 What 和 How。**\n\n- **Why → What**：先明确结果。\n- **Why → How**：先确定路径。\n\n> 先理解问题，再接受方案。\n\n```sh\necho 慢就是快\n```\n\n| 问题 | 次序 |\n| --- | --- |\n| 决策 | 先 What |", "", "2026-04-18T06:20:00.000Z", false},
		{"慢就是**快**，见 [说明](https://example.org)。", "", "2026-04-18T04:00:00.000Z", false},
	} {
		_, err = c.a.DB.Exec("INSERT INTO phrases(body,source,private,created_at,updated_at) VALUES(?,?,?,?,?)", p.body, p.source, p.private, p.created, p.created)
		httpx.Check(err)
	}
	_, err = c.a.DB.Exec("INSERT INTO comments(slug,author,body,status,owner,created) VALUES('posts','访客','写得很清楚。','pending',0,'2026-06-12'),('posts','路人','请问有后续吗？','pending',0,'2026-06-13'),('posts','推广','低价代发，加好友详聊。','rejected',0,'2026-06-14'),('posts','群发',?,'rejected',0,'2026-06-15')", strings.Repeat("批量推广内容。", 30))
	httpx.Check(err)
	t.Fatal(http.ListenAndServe("127.0.0.1:28467", c.h))
}
