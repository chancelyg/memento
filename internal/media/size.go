package media

import (
	"bytes"
	"encoding/binary"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
)

// Dimensions returns the displayed pixel width and height of b, taking JPEG
// EXIF orientation into account. Unsupported or incomplete images return 0, 0.
func Dimensions(b []byte) (int, int) {
	if w, h := webpDimensions(b); w > 0 && h > 0 {
		return w, h
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return 0, 0
	}
	if format == "jpeg" {
		if o := jpegOrientation(b); o >= 5 && o <= 8 {
			return cfg.Height, cfg.Width
		}
	}
	return cfg.Width, cfg.Height
}

// webpDimensions parses VP8, VP8L and VP8X headers from a RIFF/WEBP container.
func webpDimensions(b []byte) (int, int) {
	if len(b) < 20 || string(b[0:4]) != "RIFF" || string(b[8:12]) != "WEBP" {
		return 0, 0
	}
	p := b[20:]
	switch string(b[12:16]) {
	case "VP8 ":
		if len(p) < 10 || p[3] != 0x9d || p[4] != 0x01 || p[5] != 0x2a {
			return 0, 0
		}
		w := int(binary.LittleEndian.Uint16(p[6:8]) & 0x3fff)
		h := int(binary.LittleEndian.Uint16(p[8:10]) & 0x3fff)
		return w, h
	case "VP8L":
		if len(p) < 5 || p[0] != 0x2f {
			return 0, 0
		}
		bits := binary.LittleEndian.Uint32(p[1:5])
		w := int(bits&0x3fff) + 1
		h := int((bits>>14)&0x3fff) + 1
		return w, h
	case "VP8X":
		if len(p) < 10 {
			return 0, 0
		}
		w := (int(p[4]) | int(p[5])<<8 | int(p[6])<<16) + 1
		h := (int(p[7]) | int(p[8])<<8 | int(p[9])<<16) + 1
		return w, h
	}
	return 0, 0
}

// jpegOrientation returns the EXIF Orientation tag (1..8) from a JPEG stream,
// or 0 when absent or unreadable.
func jpegOrientation(b []byte) int {
	if len(b) < 4 || b[0] != 0xff || b[1] != 0xd8 {
		return 0
	}
	i := 2
	for i < len(b) {
		for i < len(b) && b[i] != 0xff {
			i++
		}
		for i < len(b) && b[i] == 0xff {
			i++
		}
		if i >= len(b) {
			return 0
		}
		marker := b[i]
		i++
		if marker == 0xd9 || marker == 0xda {
			return 0
		}
		if marker == 0x01 || (marker >= 0xd0 && marker <= 0xd8) {
			continue
		}
		if i+2 > len(b) {
			return 0
		}
		segLen := int(binary.BigEndian.Uint16(b[i : i+2]))
		if segLen < 2 || i+segLen > len(b) {
			return 0
		}
		if marker == 0xe1 && segLen >= 16 && string(b[i+2:i+8]) == "Exif\x00\x00" {
			return tiffOrientation(b[i+8 : i+segLen])
		}
		i += segLen
	}
	return 0
}

func tiffOrientation(t []byte) int {
	if len(t) < 8 {
		return 0
	}
	var bo binary.ByteOrder
	switch string(t[:2]) {
	case "II":
		bo = binary.LittleEndian
	case "MM":
		bo = binary.BigEndian
	default:
		return 0
	}
	if bo.Uint16(t[2:4]) != 42 {
		return 0
	}
	off := int(bo.Uint32(t[4:8]))
	if off < 8 || off+2 > len(t) {
		return 0
	}
	count := int(bo.Uint16(t[off : off+2]))
	off += 2
	for range count {
		if off+12 > len(t) {
			return 0
		}
		if bo.Uint16(t[off:off+2]) == 0x0112 && bo.Uint16(t[off+2:off+4]) == 3 && bo.Uint32(t[off+4:off+8]) == 1 {
			return int(bo.Uint16(t[off+8 : off+10]))
		}
		off += 12
	}
	return 0
}
