package annotation

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"image"
	"image/jpeg"
	"image/png"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

// This file is a note's picture pipeline: the bytes a user adds are checked, decoded and
// re-encoded here, and only the re-encoded bytes are stored. Re-encoding drops every
// metadata chunk, so the stored file carries none of the source's EXIF, GPS or text.

// MaxImageBytes is the largest input the pipeline reads.
const MaxImageBytes = 20 << 20

// MaxImagePixels is the largest input (width times height) decoded. Measured: a 50 megapixel
// input peaked at about 0.6 to 0.9 GB resident (image_test.go), so the limit is half that. It is checked from the
// header before any pixel is decoded.
const MaxImagePixels = 25_000_000

// MaxImageEdge is the longest side of a stored picture; larger inputs are scaled down to it.
const MaxImageEdge = 2560

// jpegQuality is the fixed quality of every stored JPEG.
const jpegQuality = 90

// Picture is a normalised image ready to store: its bytes, the SHA-256 of those bytes (hex),
// its mime type and its size.
type Picture struct {
	Bytes  []byte
	SHA256 string
	Mime   string
	Width  int
	Height int
}

// Source formats the sniffer recognises. A file is never trusted by its name or its claimed type.
type sourceFormat int

const (
	formatNone sourceFormat = iota
	formatPNG
	formatJPEG
	formatWebP
)

// sniff reports the format the magic bytes name. Anything else (SVG, GIF, text) is formatNone.
func sniff(data []byte) sourceFormat {
	switch {
	case bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")):
		return formatPNG
	case bytes.HasPrefix(data, []byte{0xff, 0xd8, 0xff}):
		return formatJPEG
	case len(data) >= 12 && string(data[0:4]) == "RIFF" && string(data[8:12]) == "WEBP":
		return formatWebP
	}
	return formatNone
}

// webpAnimated reports whether a WebP file is animated: its VP8X chunk sets the animation flag.
func webpAnimated(data []byte) bool {
	return len(data) >= 21 && string(data[12:16]) == "VP8X" && data[20]&0x02 != 0
}

// Normalize checks data as a PNG, JPEG or WebP picture and returns the stored form. The input
// is refused by size, by pixel count (from the header, before any decode), by magic bytes, when
// animated, or when it does not decode.
func Normalize(data []byte) (Picture, error) {
	if len(data) > MaxImageBytes {
		return Picture{}, &Refusal{Code: CodeImageTooLarge}
	}
	format := sniff(data)
	if format == formatNone {
		return Picture{}, &Refusal{Code: CodeImageUnsupported}
	}
	if format == formatWebP && webpAnimated(data) {
		return Picture{}, &Refusal{Code: CodeImageAnimated}
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return Picture{}, &Refusal{Code: CodeImageUnreadable}
	}
	if cfg.Width <= 0 || cfg.Height <= 0 {
		return Picture{}, &Refusal{Code: CodeImageUnreadable}
	}
	if int64(cfg.Width)*int64(cfg.Height) > MaxImagePixels {
		return Picture{}, &Refusal{Code: CodeImageTooManyPixel}
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return Picture{}, &Refusal{Code: CodeImageUnreadable}
	}
	orientation := 1
	if format == formatJPEG {
		orientation = jpegOrientation(data)
	}
	dst := fitWithin(src, MaxImageEdge)
	if orientation != 1 {
		dst = oriented(dst, orientation)
	}
	usePNG := format == formatPNG || (format == formatWebP && hasTransparency(dst))
	var out bytes.Buffer
	mime := "image/jpeg"
	if usePNG {
		mime = "image/png"
		err = png.Encode(&out, dst)
	} else {
		err = jpeg.Encode(&out, dst, &jpeg.Options{Quality: jpegQuality})
	}
	if err != nil {
		return Picture{}, &Refusal{Code: CodeImageUnreadable}
	}
	b := dst.Bounds()
	return Picture{Bytes: out.Bytes(), SHA256: sha256Hex(out.Bytes()), Mime: mime, Width: b.Dx(), Height: b.Dy()}, nil
}

// fitWithin scales src so its longer side is at most edge, keeping the aspect ratio. A smaller
// picture is copied as it is. The result is always an *image.NRGBA, so the encoders see one type.
func fitWithin(src image.Image, edge int) *image.NRGBA {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	nw, nh := w, h
	if w > edge || h > edge {
		if w >= h {
			nw, nh = edge, max(1, h*edge/w)
		} else {
			nw, nh = max(1, w*edge/h), edge
		}
	}
	dst := image.NewNRGBA(image.Rect(0, 0, nw, nh))
	// The scaler's working buffer is proportional to (destination width) times (source rows it
	// reads), so the scale runs in bands of destination rows: a full-height pass needs gigabytes
	// for a 50 megapixel source (measured in image_test.go).
	for y0 := 0; y0 < nh; y0 += scaleBand {
		y1 := min(nh, y0+scaleBand)
		sy0, sy1 := b.Min.Y+y0*h/nh, b.Min.Y+y1*h/nh
		if y1 == nh {
			sy1 = b.Max.Y
		}
		draw.CatmullRom.Scale(dst, image.Rect(0, y0, nw, y1), src, image.Rect(b.Min.X, sy0, b.Max.X, sy1), draw.Src, nil)
	}
	return dst
}

// scaleBand is the destination rows one scale call writes.
const scaleBand = 64

// hasTransparency reports whether any pixel of img is not fully opaque.
func hasTransparency(img *image.NRGBA) bool {
	for i := 3; i < len(img.Pix); i += 4 {
		if img.Pix[i] != 0xff {
			return true
		}
	}
	return false
}

// oriented returns src turned or mirrored as an EXIF orientation (2 to 8) says, so the stored
// pixels are upright. Orientation 1, and any value outside 2 to 8, is the identity.
func oriented(src *image.NRGBA, orientation int) *image.NRGBA {
	w, h := src.Rect.Dx(), src.Rect.Dy()
	dw, dh := w, h
	if orientation >= 5 {
		dw, dh = h, w
	}
	dst := image.NewNRGBA(image.Rect(0, 0, dw, dh))
	for dy := 0; dy < dh; dy++ {
		for dx := 0; dx < dw; dx++ {
			var sx, sy int
			switch orientation {
			case 2:
				sx, sy = w-1-dx, dy
			case 3:
				sx, sy = w-1-dx, h-1-dy
			case 4:
				sx, sy = dx, h-1-dy
			case 5:
				sx, sy = dy, dx
			case 6:
				sx, sy = dy, h-1-dx
			case 7:
				sx, sy = w-1-dy, h-1-dx
			case 8:
				sx, sy = w-1-dy, dx
			default:
				sx, sy = dx, dy
			}
			si := sy*src.Stride + sx*4
			di := dy*dst.Stride + dx*4
			copy(dst.Pix[di:di+4], src.Pix[si:si+4])
		}
	}
	return dst
}

// jpegOrientation reads the EXIF orientation (tag 0x0112) of a JPEG's APP1 segment. It returns 1
// (upright) when there is none or it cannot be read.
func jpegOrientation(data []byte) int {
	i := 2
	for i+4 <= len(data) && data[i] == 0xff {
		marker := data[i+1]
		if marker == 0xda || marker == 0xd9 {
			break
		}
		size := int(binary.BigEndian.Uint16(data[i+2 : i+4]))
		if size < 2 || i+2+size > len(data) {
			break
		}
		seg := data[i+4 : i+2+size]
		if marker == 0xe1 && bytes.HasPrefix(seg, []byte("Exif\x00\x00")) {
			return tiffOrientation(seg[6:])
		}
		i += 2 + size
	}
	return 1
}

// tiffOrientation reads IFD0 of an EXIF TIFF block and returns its orientation value, 1 when absent.
func tiffOrientation(tiff []byte) int {
	if len(tiff) < 8 {
		return 1
	}
	var order binary.ByteOrder
	switch string(tiff[0:2]) {
	case "II":
		order = binary.LittleEndian
	case "MM":
		order = binary.BigEndian
	default:
		return 1
	}
	off := int(order.Uint32(tiff[4:8]))
	if off < 0 || off+2 > len(tiff) {
		return 1
	}
	n := int(order.Uint16(tiff[off : off+2]))
	for e := 0; e < n; e++ {
		at := off + 2 + e*12
		if at+12 > len(tiff) {
			break
		}
		if order.Uint16(tiff[at:at+2]) == 0x0112 {
			v := int(order.Uint16(tiff[at+8 : at+10]))
			if v >= 1 && v <= 8 {
				return v
			}
			return 1
		}
	}
	return 1
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
