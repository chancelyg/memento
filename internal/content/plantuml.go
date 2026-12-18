package content

import (
	"bytes"
	"compress/flate"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// diagramDir holds rendered diagrams inside a published tree. Sources only
// supply the content directories, so it cannot collide with them.
const diagramDir = ".plantuml"

const maxDiagram = 2 << 20

// diagrams turns PlantUML sources into SVG files of the tree being built.
// Without a server it only reuses files already in the tree, so restoring a
// site at startup never touches the network.
type diagrams struct {
	root     string // tree being built
	previous string // live tree, reused as a cache
	server   string // PlantUML server; "" renders nothing new
	client   *http.Client
	down     bool // the server failed once; skip it for the rest of this build
}

// plantumlAlphabet is PlantUML's base64 variant.
const plantumlAlphabet = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz-_"

// encodePlantUML deflates src and encodes it the way PlantUML URLs expect.
func encodePlantUML(src string) string {
	var buf bytes.Buffer
	w, _ := flate.NewWriter(&buf, flate.BestCompression)
	w.Write([]byte(src))
	w.Close()
	b := buf.Bytes()
	var out strings.Builder
	for i := 0; i < len(b); i += 3 {
		var c [3]byte
		copy(c[:], b[i:min(i+3, len(b))])
		for _, v := range []byte{c[0] >> 2, (c[0]&3)<<4 | c[1]>>4, (c[1]&15)<<2 | c[2]>>6, c[2] & 63} {
			out.WriteByte(plantumlAlphabet[v])
		}
	}
	return out.String()
}

// svg reports whether b looks like an SVG document.
func svg(b []byte) bool {
	head := strings.TrimSpace(string(b[:min(len(b), 512)]))
	return (strings.HasPrefix(head, "<?xml") || strings.HasPrefix(head, "<svg")) && bytes.Contains(b, []byte("<svg")) && bytes.Contains(b, []byte("</svg>"))
}

// render returns the tree path of the SVG for src, or "" when there is none;
// the caller then keeps the code block.
func (d *diagrams) render(src string) string {
	if d == nil {
		return ""
	}
	sum := sha256.Sum256([]byte(src))
	file := diagramDir + "/" + hex.EncodeToString(sum[:16]) + ".svg"
	if b, err := readFile(d.root, file); err == nil && svg(b) {
		return file
	}
	if d.server == "" {
		return ""
	}
	b, err := readFile(d.previous, file)
	if err != nil || !svg(b) {
		if d.down {
			return ""
		}
		if b, err = d.fetch(src); err != nil {
			log.Printf("PlantUML diagram not rendered, keeping the code: %v", err)
			return ""
		}
	}
	if err = os.MkdirAll(filepath.Join(d.root, diagramDir), 0700); err != nil {
		return ""
	}
	if err = os.WriteFile(filepath.Join(d.root, file), b, 0600); err != nil {
		return ""
	}
	return file
}

func readFile(root, file string) ([]byte, error) {
	if root == "" {
		return nil, os.ErrNotExist
	}
	f, err := os.OpenInRoot(root, file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, maxDiagram))
}

func (d *diagrams) fetch(src string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", d.server+"/svg/"+encodePlantUML(src), nil)
	if err != nil {
		return nil, err
	}
	res, err := d.client.Do(req)
	if err != nil {
		// An unreachable server would cost the timeout for every diagram.
		d.down = true
		return nil, err
	}
	defer res.Body.Close()
	// PlantUML answers a syntax error with an error picture and status 400.
	if res.StatusCode != 200 {
		if res.StatusCode >= 500 {
			d.down = true
		}
		return nil, errors.New(res.Status)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, maxDiagram+1))
	if err != nil {
		return nil, err
	}
	if len(b) > maxDiagram || !svg(b) {
		return nil, errors.New("response is not an SVG within 2 MiB")
	}
	return b, nil
}
