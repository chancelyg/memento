package setting

import (
	"encoding/xml"
	"errors"
	"html"
	"html/template"
	"io"
	"net/url"
	"strings"
)

// Tracker is the one external script reference an analytics service asks a
// site to embed.
type Tracker struct {
	Src string
	// Origin is the other site the script comes from, empty for this one.
	Origin string
	attrs  [][2]string
}

var (
	errTracker    = errors.New("统计代码应为一个带 src 的 <script> 标签，或一个脚本地址；不支持内联代码")
	errTrackerSrc = errors.New("外站脚本地址应以 https:// 开头，本站脚本可填以 / 开头的路径")
)

// ParseTracker reads a pasted <script src> tag or a bare script address. The
// tag is taken apart rather than stored as markup to print, so nothing but a
// script reference can reach the page. base is this site's own address.
func ParseTracker(raw, base string) (Tracker, error) {
	var t Tracker
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return t, nil
	}
	if !strings.HasPrefix(raw, "<") {
		t.Src = raw
		err := t.locate(base)
		return t, err
	}
	d := xml.NewDecoder(strings.NewReader(raw))
	d.Strict = false // attributes such as defer have no value
	d.Entity = xml.HTMLEntity
	found := false
	for {
		token, err := d.RawToken()
		if err == io.EOF {
			break
		}
		if err != nil {
			return Tracker{}, errTracker
		}
		switch token := token.(type) {
		case xml.StartElement:
			if found || token.Name.Space != "" || !strings.EqualFold(token.Name.Local, "script") {
				return Tracker{}, errTracker
			}
			found = true
			for _, a := range token.Attr {
				name := strings.ToLower(a.Name.Local)
				switch {
				case a.Name.Space != "":
					return Tracker{}, errors.New("统计代码含不支持的属性：" + a.Name.Space + ":" + name)
				case name == "src":
					t.Src = strings.TrimSpace(a.Value)
				case name == "async" || name == "defer" || name == "charset" || name == "type" && a.Value != "module":
					// Tag always loads the script with async.
				case strings.HasPrefix(name, "data-") || name == "id" || name == "type" || name == "integrity" || name == "crossorigin" || name == "referrerpolicy":
					t.attrs = append(t.attrs, [2]string{name, a.Value})
				default:
					return Tracker{}, errors.New("统计代码含不支持的属性：" + name)
				}
			}
		case xml.CharData:
			if strings.TrimSpace(string(token)) != "" {
				return Tracker{}, errTracker
			}
		case xml.EndElement, xml.Comment:
		default:
			return Tracker{}, errTracker
		}
	}
	if !found || t.Src == "" {
		return Tracker{}, errTracker
	}
	err := t.locate(base)
	return t, err
}

func (t *Tracker) locate(base string) error {
	if Local(t.Src, base) {
		return nil
	}
	u, err := url.Parse(t.Src)
	// The host is copied into a response header, so it is limited to the
	// characters of a host name and port.
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || strings.Trim(strings.ToLower(u.Host), "abcdefghijklmnopqrstuvwxyz0123456789.-:") != "" {
		return errTrackerSrc
	}
	t.Origin = "https://" + u.Host
	return nil
}

// Tag renders the script. It is always async: a slow or unreachable service
// must not hold back the page's own scripts.
func (t Tracker) Tag() template.HTML {
	var b strings.Builder
	b.WriteString(`<script async src="` + html.EscapeString(t.Src) + `"`)
	for _, a := range t.attrs {
		b.WriteString(" " + a[0] + `="` + html.EscapeString(a[1]) + `"`)
	}
	b.WriteString("></script>")
	return template.HTML(b.String())
}
