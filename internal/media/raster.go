package media

import (
	"net/http"
)

const MaxImage = 10 << 20

func Raster(b []byte) string {
	if len(b) > MaxImage {
		return ""
	}
	if len(b) >= 12 && string(b[4:8]) == "ftyp" && (string(b[8:12]) == "avif" || string(b[8:12]) == "avis") {
		return "image/avif"
	}
	switch typ := http.DetectContentType(b); typ {
	case "image/jpeg", "image/png", "image/gif", "image/bmp", "image/webp":
		return typ
	}
	return ""
}
