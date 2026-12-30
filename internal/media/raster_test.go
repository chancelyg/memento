package media

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"
)

func TestRaster(t *testing.T) {
	for input, want := range map[string]string{
		"GIF89a": "image/gif", "\x89PNG\r\n\x1a\n": "image/png", "\x00\x00\x00\x20ftypavif": "image/avif", "<svg></svg>": "", "<html>": "", "": ""} {
		if got := Raster([]byte(input)); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

func TestSquare(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 600, 300))
	for y := 0; y < 300; y++ {
		for x := 0; x < 600; x++ {
			if x >= 150 && x < 450 {
				src.SetNRGBA(x, y, color.NRGBA{200, 10, 10, 255})
			}
		}
	}
	out := Square(src, 256)
	if out.Bounds().Dx() != 256 || out.Bounds().Dy() != 256 || out.NRGBAAt(0, 0) != (color.NRGBA{200, 10, 10, 255}) || out.NRGBAAt(255, 255) != (color.NRGBA{200, 10, 10, 255}) {
		t.Fatal(out.Bounds(), out.NRGBAAt(0, 0))
	}
	if small := Square(image.NewNRGBA(image.Rect(0, 0, 40, 64)), 256); small.Bounds().Dx() != 40 {
		t.Fatal("upscaled")
	}
}

func TestDecode(t *testing.T) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewGray(image.Rect(0, 0, 3, 2))); err != nil {
		t.Fatal(err)
	}
	if pic, format, err := Decode(buf.Bytes()); err != nil || format != "png" || pic.Bounds().Dx() != 3 {
		t.Fatal(format, err)
	}
	// The header alone claims 8192 pixels a side, so nothing is unpacked.
	header := "\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x20\x00\x00\x00\x20\x00\x08\x00\x00\x00\x00"
	header += string(binary.BigEndian.AppendUint32(nil, crc32.ChecksumIEEE([]byte(header[12:]))))
	for raw, want := range map[string]string{
		"": "JPEG 或 PNG", "GIF89a": "JPEG 或 PNG", header: "2000 万像素",
		buf.String()[:40]: "已损坏", strings.Repeat("x", MaxImage+1): "10 MiB",
	} {
		if _, _, err := Decode([]byte(raw)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("got %v, want %q", err, want)
		}
	}
}
