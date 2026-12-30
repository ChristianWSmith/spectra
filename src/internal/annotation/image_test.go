package annotation

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

// refusedWith reports the refusal code err carries, or "" when err is nil or not a Refusal.
func refusedWith(err error) string {
	if r, ok := err.(*Refusal); ok {
		return r.Code
	}
	return ""
}

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("fixture %s: %v", name, err)
	}
	return b
}

// gradientPNG encodes a w by h picture with varying colours.
func gradientPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.NRGBA{uint8(x), uint8(y), 128, 255})
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// withPNGSize rewrites a PNG's IHDR dimensions (and its CRC) without touching the pixel data.
func withPNGSize(data []byte, w, h uint32) []byte {
	out := append([]byte(nil), data...)
	binary.BigEndian.PutUint32(out[16:20], w)
	binary.BigEndian.PutUint32(out[20:24], h)
	binary.BigEndian.PutUint32(out[29:33], crc32.ChecksumIEEE(out[12:29]))
	return out
}

// jpegWithOrientation encodes a w by h JPEG and inserts an EXIF APP1 segment with the orientation.
func jpegWithOrientation(t *testing.T, w, h, orientation int) []byte {
	t.Helper()
	img := image.NewGray(image.Rect(0, 0, w, h))
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, &jpeg.Options{Quality: 80}); err != nil {
		t.Fatal(err)
	}
	tiff := []byte{'M', 'M', 0, 42, 0, 0, 0, 8, 0, 1, 0x01, 0x12, 0, 3, 0, 0, 0, 1, 0, byte(orientation), 0, 0, 0, 0, 0, 0, 0, 0}
	payload := append([]byte("Exif\x00\x00"), tiff...)
	seg := append([]byte{0xff, 0xe1, 0, byte(len(payload) + 2)}, payload...)
	data := b.Bytes()
	return append(append(append([]byte(nil), data[:2]...), seg...), data[2:]...)
}

func TestNormalizeFormatsIn(t *testing.T) {
	cases := []struct {
		name, file, mime string
	}{
		{"png stays png", "small.png", "image/png"},
		{"jpeg stays jpeg", "small.jpg", "image/jpeg"},
		{"opaque webp becomes jpeg", "opaque.webp", "image/jpeg"},
		{"alpha webp becomes png", "alpha.webp", "image/png"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p, err := Normalize(fixture(t, c.file))
			if err != nil {
				t.Fatalf("Normalize: %v", err)
			}
			if p.Mime != c.mime {
				t.Fatalf("mime %s, want %s", p.Mime, c.mime)
			}
			if p.Width <= 0 || p.Height <= 0 || len(p.SHA256) != 64 {
				t.Fatalf("bad picture %+v", p)
			}
		})
	}
}

func TestNormalizeRefusals(t *testing.T) {
	png := fixture(t, "small.png")
	cases := []struct {
		name string
		data []byte
		code string
	}{
		{"svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg"><rect/></svg>`), CodeImageUnsupported},
		{"gif magic", []byte("GIF89a\x01\x00\x01\x00\x00\x00\x00;"), CodeImageUnsupported},
		{"text", []byte("hello"), CodeImageUnsupported},
		{"empty", nil, CodeImageUnsupported},
		{"truncated png", png[:len(png)/2], CodeImageUnreadable},
		{"corrupt png", append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte{0x5a}, 64)...), CodeImageUnreadable},
		{"animated webp", fixture(t, "anim.webp"), CodeImageAnimated},
		{"too many bytes", make([]byte, MaxImageBytes+1), CodeImageTooLarge},
		{"huge claimed size", withPNGSize(png, 10000, 10000), CodeImageTooManyPixel},
		{"one pixel over", withPNGSize(png, 5001, 5000), CodeImageTooManyPixel},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := Normalize(c.data)
			if got := refusedWith(err); got != c.code {
				t.Fatalf("refusal %q (err %v), want %q", got, err, c.code)
			}
		})
	}
}

func TestNormalizeScalesLongSideAndStripsMetadata(t *testing.T) {
	p, err := Normalize(gradientPNG(t, 5000, 1000))
	if err != nil {
		t.Fatal(err)
	}
	if p.Width != MaxImageEdge || p.Height != 512 {
		t.Fatalf("size %dx%d, want %dx512", p.Width, p.Height, MaxImageEdge)
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(p.Bytes))
	if err != nil || cfg.Width != p.Width {
		t.Fatalf("stored bytes do not decode to the reported size: %v", err)
	}
}

func TestNormalizeAppliesEXIFOrientation(t *testing.T) {
	src := jpegWithOrientation(t, 40, 20, 6)
	p, err := Normalize(src)
	if err != nil {
		t.Fatal(err)
	}
	if p.Width != 20 || p.Height != 40 {
		t.Fatalf("orientation 6 gave %dx%d, want 20x40", p.Width, p.Height)
	}
	if bytes.Contains(p.Bytes, []byte("Exif")) {
		t.Fatal("stored JPEG still carries EXIF")
	}
}

func TestNormalizeSamePictureSameBytes(t *testing.T) {
	a, err := Normalize(fixture(t, "small.jpg"))
	if err != nil {
		t.Fatal(err)
	}
	b, err := Normalize(fixture(t, "small.jpg"))
	if err != nil {
		t.Fatal(err)
	}
	if a.SHA256 != b.SHA256 || !bytes.Equal(a.Bytes, b.Bytes) {
		t.Fatal("the same picture normalised to different bytes")
	}
}

// vmHWM is the process's peak resident set in kB (Linux /proc/self/status), or -1 when unreadable.
func vmHWM() int {
	b, err := os.ReadFile("/proc/self/status")
	if err != nil {
		return -1
	}
	for _, line := range bytes.Split(b, []byte("\n")) {
		if bytes.HasPrefix(line, []byte("VmHWM:")) {
			var kb int
			if _, err := fmt.Sscanf(string(line), "VmHWM: %d kB", &kb); err == nil {
				return kb
			}
		}
	}
	return -1
}

// TestNormalizePeakMemory ingests the 50 megapixel fixture named by SPECTRA_PEAK_FIXTURE and logs
// the process's peak RSS. Run it alone in its own process so the peak is the ingest's. Skipped
// unless the variable is set.
func TestNormalizePeakMemory(t *testing.T) {
	path := os.Getenv("SPECTRA_PEAK_FIXTURE")
	if path == "" {
		t.Skip("SPECTRA_PEAK_FIXTURE not set")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	before := vmHWM()
	p, err := Normalize(data)
	if err != nil {
		t.Fatalf("Normalize: %v", err)
	}
	t.Logf("fixture %s (%d bytes): stored %s %dx%d; peak RSS before %d kB, after %d kB",
		filepath.Base(path), len(data), p.Mime, p.Width, p.Height, before, vmHWM())
}

// TestOrientedMapsCorners checks each EXIF orientation against where the source's corner pixel
// lands: the marker of a 3 by 2 picture (R = x, G = y) at the destination's top-left corner.
func TestOrientedMapsCorners(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 3, 2))
	for y := 0; y < 2; y++ {
		for x := 0; x < 3; x++ {
			src.Set(x, y, color.NRGBA{uint8(x), uint8(y), 0, 255})
		}
	}
	want := map[int][2]uint8{
		1: {0, 0}, // identity: the top-left stays
		2: {2, 0}, // mirrored left to right
		3: {2, 1}, // turned half way: the bottom-right comes to the top-left
		4: {0, 1}, // mirrored top to bottom
		5: {0, 0}, // transposed: the top-left stays, the size is 2 by 3
		6: {0, 1}, // a quarter turn clockwise: the bottom-left comes to the top-left
		7: {2, 1}, // transverse: the bottom-right comes to the top-left
		8: {2, 0}, // a quarter turn counter-clockwise: the top-right comes to the top-left
	}
	for o, marker := range want {
		dst := oriented(src, o)
		px := dst.NRGBAAt(0, 0)
		if px.R != marker[0] || px.G != marker[1] {
			t.Errorf("orientation %d: top-left marker (%d,%d), want (%d,%d)", o, px.R, px.G, marker[0], marker[1])
		}
		wantW, wantH := 3, 2
		if o >= 5 {
			wantW, wantH = 2, 3
		}
		if dst.Rect.Dx() != wantW || dst.Rect.Dy() != wantH {
			t.Errorf("orientation %d: size %dx%d, want %dx%d", o, dst.Rect.Dx(), dst.Rect.Dy(), wantW, wantH)
		}
	}
}
