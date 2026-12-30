package media

import (
	"bytes"
	"errors"
	"image"
	_ "image/jpeg" // registers the decoders Decode accepts
	_ "image/png"
)

// maxPixels bounds the pictures decoded on the server, so that a small file
// cannot unpack into an image too large for memory.
const maxPixels = 20_000_000

// ErrLarge refuses a picture above MaxImage. Refusals are worded for the
// owner, who sees them as they are.
var ErrLarge = errors.New("图片超过 10 MiB")

// Check reports why b cannot be stored as it is.
func Check(b []byte) error {
	if len(b) > MaxImage {
		return ErrLarge
	}
	if Raster(b) == "" {
		return errors.New("只支持 JPEG、PNG、GIF、WebP、AVIF 或 BMP 图片")
	}
	return nil
}

// Decode reads a JPEG or PNG upload and names its format.
func Decode(b []byte) (image.Image, string, error) {
	if len(b) > MaxImage {
		return nil, "", ErrLarge
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil || format != "jpeg" && format != "png" {
		return nil, "", errors.New("只支持 JPEG 或 PNG 图片")
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > maxPixels {
		return nil, "", errors.New("图片超过 2000 万像素")
	}
	pic, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, "", errors.New("图片已损坏，无法读取")
	}
	return pic, format, nil
}
