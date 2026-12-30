package media

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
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

func injectExif(jpegBytes []byte, byteOrder string, orientation uint16) []byte {
	var bo binary.ByteOrder = binary.LittleEndian
	if byteOrder == "MM" {
		bo = binary.BigEndian
	}
	var tiff bytes.Buffer
	tiff.WriteString(byteOrder)
	binary.Write(&tiff, bo, uint16(42))
	binary.Write(&tiff, bo, uint32(8)) // IFD0 offset
	binary.Write(&tiff, bo, uint16(1)) // 1 entry
	binary.Write(&tiff, bo, uint16(0x0112))
	binary.Write(&tiff, bo, uint16(3)) // SHORT
	binary.Write(&tiff, bo, uint32(1)) // count
	binary.Write(&tiff, bo, orientation)
	binary.Write(&tiff, bo, uint16(0)) // padding
	binary.Write(&tiff, bo, uint32(0)) // next IFD

	payload := append([]byte("Exif\x00\x00"), tiff.Bytes()...)
	var out bytes.Buffer
	out.Write(jpegBytes[:2]) // SOI
	out.Write([]byte{0xff, 0xe1})
	binary.Write(&out, binary.BigEndian, uint16(len(payload)+2))
	out.Write(payload)
	out.Write(jpegBytes[2:])
	return out.Bytes()
}

func TestDimensions(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 120, 80))

	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatal(err)
	}
	if w, h := Dimensions(pngBuf.Bytes()); w != 120 || h != 80 {
		t.Fatalf("png: got %dx%d", w, h)
	}

	var gifBuf bytes.Buffer
	if err := gif.Encode(&gifBuf, img, nil); err != nil {
		t.Fatal(err)
	}
	if w, h := Dimensions(gifBuf.Bytes()); w != 120 || h != 80 {
		t.Fatalf("gif: got %dx%d", w, h)
	}

	var jpgBuf bytes.Buffer
	if err := jpeg.Encode(&jpgBuf, img, nil); err != nil {
		t.Fatal(err)
	}
	if w, h := Dimensions(jpgBuf.Bytes()); w != 120 || h != 80 {
		t.Fatalf("jpeg: got %dx%d", w, h)
	}
	if w, h := Dimensions(injectExif(jpgBuf.Bytes(), "II", 1)); w != 120 || h != 80 {
		t.Fatalf("jpeg exif 1: got %dx%d", w, h)
	}
	if w, h := Dimensions(injectExif(jpgBuf.Bytes(), "II", 6)); w != 80 || h != 120 {
		t.Fatalf("jpeg exif II 6: got %dx%d", w, h)
	}
	if w, h := Dimensions(injectExif(jpgBuf.Bytes(), "MM", 8)); w != 80 || h != 120 {
		t.Fatalf("jpeg exif MM 8: got %dx%d", w, h)
	}

	// WebP VP8 (lossy)
	vp8 := make([]byte, 30)
	copy(vp8[0:4], "RIFF")
	copy(vp8[8:12], "WEBP")
	copy(vp8[12:16], "VP8 ")
	vp8[23], vp8[24], vp8[25] = 0x9d, 0x01, 0x2a
	binary.LittleEndian.PutUint16(vp8[26:28], 640)
	binary.LittleEndian.PutUint16(vp8[28:30], 480)
	if w, h := Dimensions(vp8); w != 640 || h != 480 {
		t.Fatalf("webp vp8: got %dx%d", w, h)
	}

	// WebP VP8L (lossless)
	vp8l := make([]byte, 25)
	copy(vp8l[0:4], "RIFF")
	copy(vp8l[8:12], "WEBP")
	copy(vp8l[12:16], "VP8L")
	vp8l[20] = 0x2f
	bits := uint32(320-1) | (uint32(240-1) << 14)
	binary.LittleEndian.PutUint32(vp8l[21:25], bits)
	if w, h := Dimensions(vp8l); w != 320 || h != 240 {
		t.Fatalf("webp vp8l: got %dx%d", w, h)
	}

	// WebP VP8X (extended)
	vp8x := make([]byte, 30)
	copy(vp8x[0:4], "RIFF")
	copy(vp8x[8:12], "WEBP")
	copy(vp8x[12:16], "VP8X")
	wMinus1, hMinus1 := 1920-1, 1080-1
	vp8x[24], vp8x[25], vp8x[26] = byte(wMinus1), byte(wMinus1>>8), byte(wMinus1>>16)
	vp8x[27], vp8x[28], vp8x[29] = byte(hMinus1), byte(hMinus1>>8), byte(hMinus1>>16)
	if w, h := Dimensions(vp8x); w != 1920 || h != 1080 {
		t.Fatalf("webp vp8x: got %dx%d", w, h)
	}

	for _, bad := range [][]byte{nil, []byte("\x89PNG\r\n\x1a\n"), []byte("<svg></svg>"), []byte("RIFF0000WEBPVP8 ")} {
		if w, h := Dimensions(bad); w != 0 || h != 0 {
			t.Fatalf("bad input %q: got %dx%d", bad, w, h)
		}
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
