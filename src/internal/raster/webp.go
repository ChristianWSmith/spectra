package raster

import (
	"bytes"
	"image"

	"github.com/gen2brain/webp"
)

// EncodeWebP returns img as lossy WebP at quality (0..100) with its alpha, the format the map tiles
// are stored in (quality 90). The encoder is libwebp compiled to pure Go (no cgo), so it builds the
// same on Linux and Windows. It takes about 25 ms per 512 x 512 tile on one thread.
func EncodeWebP(img image.Image, quality int) ([]byte, error) {
	var b bytes.Buffer
	if err := webp.Encode(&b, img, webp.Options{Quality: quality}); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}
