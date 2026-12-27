package raster

import (
	"bytes"
	"image"

	"github.com/gen2brain/webp"
)

// webpMethod is libwebp's speed setting (0 fast to 6 slow). On 20 dust2 tiles with the Go copy, 2 takes
// 38 ms a tile, 4 takes 100 ms; both give 42 KB, with a mean error of 0.96 and 0.56 of 255 levels.
const webpMethod = 2

// EncodeWebP returns img as lossy WebP at quality (0..100) with its alpha, the format the map tiles
// are stored in (quality 90). Pass an *image.NRGBA: the encoder takes an *image.RGBA's bytes as if they
// were not premultiplied. The encoder is libwebp without cgo: the system's library when there is one,
// otherwise a copy compiled to Go. So the bytes may differ between machines, the picture does not
// visibly.
func EncodeWebP(img image.Image, quality int) ([]byte, error) {
	var b bytes.Buffer
	if err := webp.Encode(&b, img, webp.Options{Quality: quality, Method: webpMethod}); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}
