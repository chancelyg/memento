package content

import (
	"archive/tar"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/chancelyg/memento/internal/auth"
	"github.com/chancelyg/memento/internal/config"
	"github.com/chancelyg/memento/internal/httpx"
	"github.com/chancelyg/memento/internal/media"
)

// Published trees live in Dir/site/<revision>; the file Dir/site/current names
// the live one. A plain file, not a symlink, so it works on every platform.
// The database never stores article content.
type Service struct {
	Auth    *auth.Service
	Config  *config.Store
	Dir     string
	current atomic.Pointer[Index]
	about   atomic.Pointer[Article]
	// Published, when set, runs after a refresh switched the site.
	Published func()
	refresh   sync.Mutex
	pending   sync.WaitGroup
}

const maxTree = 1 << 30

var (
	errEmpty = errors.New("新版本没有任何文章，已拒绝替换现有站点")
	commitRE = regexp.MustCompile("^[0-9a-f]{40}$")
)

// Current returns the published index. Treat it as read-only.
func (a *Service) Current() *Index { return a.current.Load() }

func (a *Service) site() string { return filepath.Join(a.Dir, "site") }

// Load restores the last published tree. A missing or unreadable tree leaves
// the site empty until the next refresh instead of refusing to start.
func (a *Service) Load() error {
	a.current.Store(&Index{BySlug: map[string]*Article{}})
	b, err := os.ReadFile(filepath.Join(a.site(), "current"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	rev := strings.TrimSpace(string(b))
	if err != nil || rev == "" || rev != filepath.Base(rev) || strings.HasPrefix(rev, ".") {
		log.Printf("site/current is unreadable, refresh to republish: %v", err)
		return nil
	}
	root := filepath.Join(a.site(), rev)
	// Only diagrams rendered at publish time are shown; no network here.
	idx, err := parse(root, rev, &diagrams{root: root})
	if err != nil {
		log.Printf("published content %s is unreadable, refresh to republish: %v", rev, err)
		return nil
	}
	a.current.Store(idx)
	return nil
}

// Wait blocks until background refreshes started by webhooks finish.
func (a *Service) Wait() { a.pending.Wait() }

// limit counts the bytes written into a staged tree.
type limit struct{ left int64 }

func (l *limit) copy(dst *os.Root, name string, src io.Reader, size int64) error {
	if !fs.ValidPath(name) {
		return fmt.Errorf("无效路径：%s", name)
	}
	if size > media.MaxImage || size > l.left {
		return fmt.Errorf("文件过大：%s", name)
	}
	l.left -= size
	if err := dst.MkdirAll(path.Dir(name), 0700); err != nil {
		return err
	}
	f, err := dst.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, io.LimitReader(src, size))
	return errors.Join(err, f.Close())
}

func wanted(name string) bool {
	kind, file, _ := strings.Cut(name, "/")
	if kind == retired {
		return strings.HasSuffix(file, ".md") && !strings.Contains(file, "/")
	}
	for _, k := range Kinds {
		if kind == k && !strings.Contains("/"+name+"/", "/.git/") {
			return true
		}
	}
	return false
}

// copyLocal stages Dir/content and returns a revision derived from its files.
func copyLocal(src string, dst *os.Root) (string, error) {
	sum := sha256.New()
	lim := &limit{maxTree}
	from, err := os.OpenRoot(src)
	if err != nil {
		return "", fmt.Errorf("内容目录不可用：%w", err)
	}
	defer from.Close()
	err = fs.WalkDir(from.FS(), ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || name == "." || d.IsDir() {
			return err
		}
		if !d.Type().IsRegular() || !wanted(name) {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		f, err := from.Open(name)
		if err != nil {
			return err
		}
		defer f.Close()
		fmt.Fprintf(sum, "%s\x00%d\x00", name, info.Size())
		if err = lim.copy(dst, name, io.TeeReader(f, sum), info.Size()); err != nil {
			return err
		}
		// The published copy keeps the source's modification time.
		return dst.Chtimes(name, info.ModTime(), info.ModTime())
	})
	return hex.EncodeToString(sum.Sum(nil)), err
}

// extract stages a git archive. Each file gets the time of the last commit
// that changed it, from changed, or else the archive's commit time.
func extract(r io.Reader, dst *os.Root, changed map[string]time.Time) error {
	lim := &limit{maxTree}
	tr := tar.NewReader(r)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if h.Typeflag != tar.TypeReg || !wanted(h.Name) {
			continue
		}
		if err = lim.copy(dst, h.Name, tr, h.Size); err != nil {
			return err
		}
		t, ok := changed[h.Name]
		if !ok {
			t = h.ModTime
		}
		if err = dst.Chtimes(h.Name, t, t); err != nil {
			return err
		}
	}
}

// lastChanged maps each content file to the time of the last commit on rev
// that touched it. It needs the full history, not a shallow clone.
func lastChanged(out string) map[string]time.Time {
	changed := map[string]time.Time{}
	var t time.Time
	for _, line := range strings.Split(out, "\n") {
		if stamp, ok := strings.CutPrefix(line, "\x01"); ok {
			n, err := strconv.ParseInt(stamp, 10, 64)
			if err != nil {
				t = time.Time{}
				continue
			}
			t = time.Unix(n, 0)
		} else if line != "" && !t.IsZero() {
			if _, seen := changed[line]; !seen {
				changed[line] = t
			}
		}
	}
	return changed
}

// quote makes s a single word for the shell that runs GIT_SSH_COMMAND.
func quote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// fetch updates the local Git cache and stages the branch head.
func (a *Service) fetch(cfg config.Security, expected string, dst *os.Root) (string, error) {
	if !config.ValidRepo(cfg) {
		return "", errors.New("仓库或分支设置无效")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	dir := filepath.Join(a.Dir, "knowledge.git")
	// Never wait for a password prompt; a missing credential is an error.
	env := append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	// A crash may have left a key file behind; refreshes are serialised.
	stale, _ := filepath.Glob(filepath.Join(a.Dir, ".deploy-key-*"))
	for _, f := range stale {
		os.Remove(f)
	}
	if cfg.DeployKey != "" && config.SSHRepo(cfg.Repository) {
		key, err := os.CreateTemp(a.Dir, ".deploy-key-")
		if err != nil {
			return "", err
		}
		defer os.Remove(key.Name())
		_, err = key.WriteString(strings.TrimSpace(cfg.DeployKey) + "\n")
		if err = errors.Join(err, key.Close()); err != nil {
			return "", err
		}
		// The first connection records the host key; later ones must match it.
		hosts := filepath.Join(a.Dir, "known_hosts")
		env = append(env, "GIT_SSH_COMMAND=ssh -F "+quote(os.DevNull)+" -o BatchMode=yes -o IdentitiesOnly=yes -o StrictHostKeyChecking=accept-new -o UserKnownHostsFile="+quote(hosts)+" -i "+quote(key.Name()))
	}
	git := func(args ...string) *exec.Cmd {
		cmd := exec.CommandContext(ctx, "git", append([]string{"--git-dir", dir}, args...)...)
		cmd.Env = env
		return cmd
	}
	run := func(args ...string) (string, error) {
		out, err := git(args...).CombinedOutput()
		if err != nil {
			return "", fmt.Errorf("git %s：%s", args[0], strings.TrimSpace(string(out)))
		}
		return strings.TrimSpace(string(out)), nil
	}
	if _, err := os.Stat(dir); errors.Is(err, fs.ErrNotExist) {
		if _, err = run("init", "--bare", "--quiet"); err != nil {
			return "", err
		}
	}
	ref := "refs/heads/" + cfg.Branch
	// Full history gives each article the time of its own last commit. A
	// cache made by an older release is shallow and is deepened once.
	fetch := []string{"fetch", "--quiet", "--no-tags"}
	if _, err := os.Stat(filepath.Join(dir, "shallow")); err == nil {
		fetch = append(fetch, "--unshallow")
	}
	if _, err := run(append(fetch, cfg.Repository, "+"+ref+":"+ref)...); err != nil {
		return "", err
	}
	rev, err := run("rev-parse", ref+"^{commit}")
	if err != nil {
		return "", err
	}
	if expected != "" && rev != expected {
		return "", fmt.Errorf("分支已前进到 %s，跳过过期的推送 %s", rev[:12], expected[:12])
	}
	if a.Current().Revision == rev {
		return rev, nil
	}
	history, err := run(append([]string{"-c", "core.quotePath=false", "log", "--format=%x01%ct", "--name-only", "--no-renames", rev, "--"}, Kinds...)...)
	if err != nil {
		return "", err
	}
	cmd := git("archive", "--format=tar", rev)
	out, err := cmd.StdoutPipe()
	if err != nil {
		return "", err
	}
	if err = cmd.Start(); err != nil {
		return "", err
	}
	err = extract(out, dst, lastChanged(history))
	io.Copy(io.Discard, out)
	return rev, errors.Join(err, cmd.Wait())
}

// Update stages the configured source, validates it and switches the site to
// it. On any failure the previous tree keeps serving.
func (a *Service) Update(expected string) error {
	a.refresh.Lock()
	defer a.refresh.Unlock()
	site := a.site()
	if err := os.MkdirAll(site, 0700); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(site, ".stage-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	dst, err := os.OpenRoot(stage)
	if err != nil {
		return err
	}
	defer dst.Close()
	cfg := a.Config.Get()
	var rev string
	if cfg.Repository == "" {
		rev, err = copyLocal(filepath.Join(a.Dir, "content"), dst)
	} else {
		rev, err = a.fetch(cfg, expected, dst)
	}
	if err != nil || rev == a.Current().Revision {
		return err
	}
	d := &diagrams{root: stage, previous: a.Current().Root, server: cfg.PlantUML, client: &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	next, err := parse(stage, rev, d)
	if err != nil {
		return err
	}
	if p := next.BySlug[AboutSlug]; p != nil && a.About() != nil {
		return fmt.Errorf("%s：slug about 已用于后台的「关于」，请换一个", p.File)
	}
	if len(next.Posts) == 0 && len(a.Current().Posts) > 0 {
		return errEmpty
	}
	final := filepath.Join(site, rev)
	os.RemoveAll(final)
	if err = os.Rename(stage, final); err != nil {
		return err
	}
	next.Root = final
	pointer := filepath.Join(site, ".current")
	if err = os.WriteFile(pointer, []byte(rev+"\n"), 0600); err != nil {
		return err
	}
	if err = os.Rename(pointer, filepath.Join(site, "current")); err != nil {
		return err
	}
	previous := filepath.Base(a.Current().Root)
	a.current.Store(next)
	if a.Published != nil {
		a.Published()
	}
	// Keep the previous tree for requests still reading it.
	entries, _ := os.ReadDir(site)
	for _, e := range entries {
		if name := e.Name(); name != rev && name != previous && name != "current" {
			os.RemoveAll(filepath.Join(site, name))
		}
	}
	return nil
}

func (a *Service) Hook(w http.ResponseWriter, r *http.Request) {
	cfg := a.Config.Get()
	b, e := io.ReadAll(r.Body)
	if e != nil || cfg.Webhook == "" {
		httpx.Fail(w, 403)
		return
	}
	mac := hmac.New(sha256.New, []byte(cfg.Webhook))
	mac.Write(b)
	if !auth.Equal("sha256="+hex.EncodeToString(mac.Sum(nil)), r.Header.Get("X-Hub-Signature-256")) {
		httpx.Fail(w, 403)
		return
	}
	var p struct {
		Ref, After string
		Repository struct {
			Full string `json:"full_name"`
		}
	}
	if json.Unmarshal(b, &p) != nil || !strings.EqualFold(p.Repository.Full, config.RepoName(cfg.Repository)) {
		httpx.Fail(w, 400)
		return
	}
	event := r.Header.Get("X-GitHub-Event")
	a.hooked(cfg.Webhook)
	if event == "ping" {
		httpx.Reply(w, 200, true)
		return
	}
	if event != "push" || p.Ref != "refs/heads/"+cfg.Branch || !commitRE.MatchString(p.After) {
		httpx.Fail(w, 400)
		return
	}
	if a.Current().Revision == p.After {
		httpx.Reply(w, 200, true)
		return
	}
	// GitHub gives up after ten seconds; publish in the background.
	a.pending.Go(func() {
		if err := a.Update(p.After); err != nil {
			log.Printf("refresh %s failed: %v", p.After[:12], err)
		}
	})
	httpx.Reply(w, 202, true)
}

func (a *Service) Reload(w http.ResponseWriter, r *http.Request) {
	if !a.Auth.Authorize(w, r) {
		return
	}
	if err := a.Update(""); err != nil {
		httpx.Reply(w, 409, err.Error())
		return
	}
	httpx.Reply(w, 200, httpx.Object{"revision": a.Current().Revision, "count": len(a.Current().Posts), "ignored": a.Current().Ignored})
}

// hooked records a correctly signed delivery so the admin can show that
// GitHub reaches this site. It is written at most once a minute.
func (a *Service) hooked(secret string) {
	now := time.Now().Unix()
	if now-a.Config.Get().Hooked < 60 {
		return
	}
	err := a.Config.Update(func(c *config.Security, _ *sql.Tx) error {
		if c.Webhook == secret {
			c.Hooked = now
		}
		return nil
	})
	if err != nil {
		log.Printf("webhook delivery not recorded: %v", err)
	}
}
