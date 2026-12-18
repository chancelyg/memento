package content

import (
	"bytes"
	"compress/flate"
	"io"
	"strings"
	"testing"
)

func decodePlantUML(s string) string {
	var b []byte
	for i := 0; i < len(s); i += 4 {
		var v [4]byte
		for j := range v {
			v[j] = byte(strings.IndexByte(plantumlAlphabet, s[i+j]))
		}
		b = append(b, v[0]<<2|v[1]>>4, v[1]<<4|v[2]>>2, v[2]<<6|v[3])
	}
	out, _ := io.ReadAll(flate.NewReader(bytes.NewReader(b)))
	return string(out)
}

func TestEncodePlantUML(t *testing.T) {
	// The example from PlantUML's text encoding documentation checks the alphabet.
	if got := decodePlantUML("SyfFKj2rKt3CoKnELR1Io4ZDoSa70000"); got != "Bob -> Alice : hello" {
		t.Fatalf("%q", got)
	}
	for _, src := range []string{"Bob -> Alice : hello", "@startuml\nA -> B : 你好\n@enduml\n", "x"} {
		if got := decodePlantUML(encodePlantUML(src)); got != src {
			t.Fatalf("%q -> %q", src, got)
		}
	}
}
