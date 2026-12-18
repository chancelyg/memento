package app

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/chancelyg/memento/internal/auth"
	"github.com/chancelyg/memento/internal/config"
	"github.com/chancelyg/memento/internal/httpx"
)

func TestDiaryBoundaryAndETag(t *testing.T) {
	c := setup(t)
	c.login()
	path := "/private/diaries"
	_, e := c.a.DB.Exec("INSERT INTO diaries(content,create_date) VALUES('','2024-02-28'),('legacy','2024-02-28')")
	httpx.Check(e)
	payload := httpx.Marshal(httpx.Object{"content": "  闰日  "})
	w := c.send("POST", path, payload, "", "")
	if w.Code != 201 || w.Header().Get("ETag") != `"1"` || field(w.Body.String(), "create_date") != "2024-02-29" || field(w.Body.String(), "content") != "闰日" {
		t.Fatal("create")
	}
	for _, v := range []string{"1", `"0"`, `"01"`, `W/"1"`, `"1","2"`, `"9223372036854775808"`} {
		if c.send("PATCH", path+"/3", payload, "", v).Code != 400 {
			t.Error(v)
		}
	}
	if c.send("PATCH", path+"/3", payload, "", `"1"`).Header().Get("ETag") != `"2"` {
		t.Fatal("version")
	}
	c.expect("POST", path, httpx.Marshal(httpx.Object{"content": strings.Repeat("测", 10001)}), 400)
	c.expect("GET", path+"?start_date=2024-03-01&end_date=2024-02-29", "", 400)
	c.expect("GET", path+"?sort=bad", "", 400)
	c.expect("GET", path+"?start_date=2023-02-29", "", 400)
	_, e = c.a.DB.Exec("UPDATE diaries SET version=9223372036854775807 WHERE id=3")
	httpx.Check(e)
	c.expect("DELETE", path+"/3", "", 409)
	_, e = c.a.DB.Exec("UPDATE diaries SET deleted_at='old'")
	httpx.Check(e)
	before := time.Now().In(c.a.Config.Zone()).Format(time.DateOnly)
	today := field(c.expect("POST", path, payload, 201), "create_date")
	if today != before && today != time.Now().In(c.a.Config.Zone()).Format(time.DateOnly) {
		t.Fatal(today)
	}
}

func TestExpiredChallengesAndRevocation(t *testing.T) {
	c := setup(t)
	challenge := c.challenge()
	for i := 0; i < 5; i++ {
		c.expect("POST", "/session", httpx.Marshal(httpx.Object{"challenge": challenge, "code": "bad"}), 401)
	}
	good := auth.OTP(c.cfg().TOTP, time.Now().Unix()/30)
	c.expect("POST", "/session", httpx.Marshal(httpx.Object{"challenge": challenge, "code": good}), 401)
	another := c.challenge()
	_, e := c.a.DB.Exec("UPDATE challenges SET expires=0")
	httpx.Check(e)
	c.expect("POST", "/session", httpx.Marshal(httpx.Object{"challenge": another, "code": good}), 401)
	c.login()
	_, e = c.a.DB.Exec("UPDATE sessions SET expires=0")
	httpx.Check(e)
	c.expect("GET", "/session", "", 401)
}

func TestContentPromotion(t *testing.T) {
	git, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git not installed")
	}
	c := setup(t)
	src := t.TempDir()
	// Isolate Git and explicitly forbid network protocols. Only a disposable local repository is used.
	t.Setenv("GIT_ALLOW_PROTOCOL", "file")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "url.file://"+src+".insteadOf")
	t.Setenv("GIT_CONFIG_VALUE_0", "git@github.com:example/content.git")
	run := func(args ...string) string {
		cmd := exec.Command(git, args...)
		cmd.Dir = src
		b, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatal(args[0], err)
		}
		return strings.TrimSpace(string(b))
	}
	run("init", "-b", "main")
	httpx.Check(os.Mkdir(filepath.Join(src, "posts"), 0700))
	commit := func(body string) string {
		httpx.Check(os.WriteFile(filepath.Join(src, "posts", "one.md"), []byte(body), 0600))
		run("add", "posts")
		run("-c", "user.name=Test", "-c", "user.email=test@example.invalid", "commit", "-m", "test")
		return run("rev-parse", "HEAD")
	}
	c.set(func(s *config.Security) {
		s.Webhook, s.Repository, s.Branch = auth.Token(), "git@github.com:example/content.git", "main"
	})
	// The deploy key is written for the fetch only and removed afterwards.
	c.set(func(s *config.Security) { s.DeployKey = config.NewDeployKey() })
	deliver := func(rev string) int {
		b := fmt.Sprintf(`{"repository":{"full_name":"example/content"},"ref":"refs/heads/main","after":%q}`, rev)
		mac := hmac.New(sha256.New, []byte(c.cfg().Webhook))
		mac.Write([]byte(b))
		req := httptest.NewRequest("POST", "/hooks/github", strings.NewReader(b))
		req.Header.Set("X-Hub-Signature-256", "sha256="+hex.EncodeToString(mac.Sum(nil)))
		req.Header.Set("X-GitHub-Event", "push")
		w := httptest.NewRecorder()
		c.h.ServeHTTP(w, req)
		return w.Code
	}
	publish := func(rev string) int {
		code := deliver(rev)
		c.a.Content.Wait()
		return code
	}
	// An older article keeps the time of its own last commit.
	old := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	httpx.Check(os.WriteFile(filepath.Join(src, "posts", "two.md"), []byte("---\nslug: two\ntitle: Two\ndate: 2019-01-01\n---\nold"), 0600))
	run("add", "posts")
	t.Setenv("GIT_COMMITTER_DATE", old.Format(time.RFC3339))
	run("-c", "user.name=Test", "-c", "user.email=test@example.invalid", "commit", "-m", "old")
	t.Setenv("GIT_COMMITTER_DATE", "")
	first := commit("---\nslug: one\ntitle: First\ndate: 2024-02-01\n---\nhello")
	// A cache left by a release that fetched shallowly is deepened.
	cache := filepath.Join(c.a.Content.Dir, "knowledge.git")
	run("init", "--bare", "--quiet", cache)
	run("--git-dir", cache, "fetch", "--quiet", "--depth=1", "file://"+src, "+refs/heads/main:refs/heads/main")
	if publish(first) != 202 || c.a.Content.Current().Revision != first {
		t.Fatal("first promotion failed")
	}
	if publish(first) != 200 {
		t.Fatal("repeated delivery")
	}
	if publish(commit("bad")) != 202 || c.a.Content.Current().Revision != first {
		t.Fatal("failed refresh replaced last good index")
	}
	last := commit("---\nslug: one\ntitle: Updated\ndate: 2024-02-01\n---\nhello")
	if publish(last) != 202 || c.a.Content.Current().Revision != last {
		t.Fatal("second promotion failed")
	}
	if publish(first) != 202 || c.a.Content.Current().Revision != last {
		t.Fatal("stale delivery replaced the branch head")
	}
	if c.a.Content.Current().BySlug["one"].Title != "Updated" {
		t.Fatal("content")
	}
	idx := c.a.Content.Current()
	if !idx.BySlug["two"].Modified.Equal(old) || idx.BySlug["one"].Modified.Before(old.AddDate(1, 0, 0)) {
		t.Fatal("modification times", idx.BySlug["two"].Modified, idx.BySlug["one"].Modified)
	}
	if _, err := os.Stat(filepath.Join(cache, "shallow")); err == nil {
		t.Fatal("cache still shallow")
	}
	if keys, _ := filepath.Glob(filepath.Join(c.a.Content.Dir, ".deploy-key-*")); len(keys) != 0 {
		t.Fatal("deploy key left on disk")
	}
	entries, err := os.ReadDir(filepath.Join(c.a.Content.Dir, "site"))
	if err != nil || len(entries) > 3 {
		t.Fatal("old trees kept", len(entries))
	}
}
