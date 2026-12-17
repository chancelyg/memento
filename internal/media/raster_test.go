package media

import "testing"

func TestRaster(t *testing.T) {
	for input, want := range map[string]string{
		"GIF89a": "image/gif", "\x89PNG\r\n\x1a\n": "image/png", "\x00\x00\x00\x20ftypavif": "image/avif", "<svg></svg>": "", "<html>": "", "": ""} {
		if got := Raster([]byte(input)); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}
