package app

import (
	"bytes"
	"compress/flate"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"

	"golang.org/x/crypto/bcrypt"

	"github.com/chancelyg/memento/internal/httpx"
)

// plantumlSource decodes the diagram text from a PlantUML URL.
func plantumlSource(s string) string {
	const alphabet = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz-_"
	var b []byte
	for i := 0; i+4 <= len(s); i += 4 {
		var v [4]byte
		for j := range v {
			v[j] = byte(strings.IndexByte(alphabet, s[i+j]))
		}
		b = append(b, v[0]<<2|v[1]>>4, v[1]<<4|v[2]>>2, v[2]<<6|v[3])
	}
	out, _ := io.ReadAll(flate.NewReader(bytes.NewReader(b)))
	return string(out)
}

func TestPlantUML(t *testing.T) {
	c := setup(t)
	c.content()
	var calls atomic.Int32
	var sent atomic.Value
	sent.Store("")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		src := plantumlSource(strings.TrimPrefix(r.URL.Path, "/plantuml/svg/"))
		sent.Store(sent.Load().(string) + src)
		// A syntax error comes back as an error picture with status 400.
		if strings.Contains(src, "broken") {
			w.WriteHeader(400)
		}
		io.WriteString(w, `<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg"><text>diagram</text></svg>`)
	}))
	defer server.Close()
	dir := filepath.Join(c.a.Content.Dir, "content", "notes")
	write := func(name, meta, body string) {
		httpx.Check(os.WriteFile(filepath.Join(dir, name+".md"), []byte("---\nslug: "+name+"\ntitle: "+name+"\ndate: 2026-06-12\n"+meta+"---\n"+body), 0600))
	}
	diagram := "~~~plantuml\n@startuml\nA -> B\n@enduml\n~~~\n"
	write("uml", "", "text\n\n"+diagram)
	httpx.Check(c.a.Content.Update(""))
	c.login()
	if body := c.expect("GET", "/p/uml", "", 200); !strings.Contains(body, `language-plantuml`) || calls.Load() != 0 {
		t.Fatal("rendered without a server")
	}

	runtime := func(plantuml string, status int) {
		c.expect("PUT", "/private/settings/runtime", `{"origin":"","zone":"UTC","ttl":7,"repository":"","branch":"","plantuml":"`+plantuml+`"}`, status)
	}
	for _, bad := range []string{"ftp://x", "https://u:p@x", "https://x/?a=1", "x"} {
		runtime(bad, 400)
	}
	runtime(server.URL+"/plantuml/", 200)
	if c.cfg().PlantUML != server.URL+"/plantuml" || !strings.Contains(c.expect("GET", "/admin", "", 200), server.URL+"/plantuml") {
		t.Fatal(c.cfg().PlantUML)
	}

	hash, err := bcrypt.GenerateFromPassword([]byte("pw"), 10)
	httpx.Check(err)
	write("broken", "", "~~~puml\nbroken\n~~~\n")
	write("secret", "password_hash: "+string(hash)+"\n", "~~~plantuml\nsecret diagram\n~~~\n")
	httpx.Check(c.a.Content.Update(""))
	body := c.expect("GET", "/p/uml", "", 200)
	src := regexp.MustCompile(`<img src="(/media/uml/\.plantuml/[0-9a-f]{32}\.svg)" alt="PlantUML 图">`).FindStringSubmatch(body)
	if src == nil || strings.Contains(body, "language-plantuml") || !strings.Contains(sent.Load().(string), "A -> B") {
		t.Fatal("not rendered", body)
	}
	res := c.send("GET", src[1], "", "", "")
	if res.Code != 200 || res.Header().Get("Content-Type") != "image/svg+xml" || !strings.Contains(res.Header().Get("Content-Security-Policy"), "sandbox") || !strings.Contains(res.Body.String(), "<svg") {
		t.Fatal("diagram not served", res.Code, res.Header())
	}
	// Only the article that references a diagram serves it.
	c.expect("GET", strings.Replace(src[1], "/uml/", "/broken/", 1), "", 404)
	if !strings.Contains(c.expect("GET", "/p/broken", "", 200), "language-puml") {
		t.Fatal("failed diagram not kept as code")
	}
	// Protected articles are never sent.
	if strings.Contains(sent.Load().(string), "secret") || strings.Contains(c.expect("GET", "/p/secret", "", 200), ".plantuml/") {
		t.Fatal("protected article sent")
	}

	// Unchanged diagrams are reused; with the server gone new ones stay code.
	server.Close()
	before := calls.Load()
	write("uml", "", "text changed\n\n"+diagram+"\n~~~plantuml\nnew\n~~~\n")
	httpx.Check(c.a.Content.Update(""))
	body = c.expect("GET", "/p/uml", "", 200)
	if !strings.Contains(body, src[1]) || !strings.Contains(body, "language-plantuml") || calls.Load() != before {
		t.Fatal("cache or fallback", body)
	}
	// A restart restores the rendered diagram without the server.
	httpx.Check(c.a.Content.Load())
	if !strings.Contains(c.expect("GET", "/p/uml", "", 200), src[1]) || c.send("GET", src[1], "", "", "").Code != 200 {
		t.Fatal("diagram lost on restart")
	}
}
