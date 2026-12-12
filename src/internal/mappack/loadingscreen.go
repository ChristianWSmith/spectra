package mappack

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"math"
	"path/filepath"

	stddraw "image/draw"

	"golang.org/x/image/draw"
)

// The per-map loading screen: the game's slideshow
// (panorama/scripts/loadingscreen.vts_c) keys
// file://{images}/map_icons/screenshots/<tier>/<map><suffix>.png by map
// name, so every map's slide lives at loadingScreenPfx + tier + "/" +
// map + "_png.vtex_c" inside pak01_dir.vpk (verified against a real
// install — 1080p slides are 1920×1080 PNG_DXT5 textures, vtex.go).
// Extraction turns one into the map tile's background: the mutations
// below all happen HERE, and the shipped loading.png is the only
// artifact anyone ever reads — it is never used for anything else.
const (
	loadingScreenPfx = "panorama/images/map_icons/screenshots/"
	// packLoadingPNG is the tile background's file name inside the map's
	// pack dir (the /api/mappack whitelist in main.go serves it).
	packLoadingPNG = "loading.png"
)

// loadingTiers lists the screenshot tiers BEST-first: the 1080p slide
// when the install has it, then 720p and 360p for tier gaps (tiers do
// not cover the same map set — e.g. a map may exist only at 360p).
var loadingTiers = []string{"1080p", "720p", "360p"}

const (
	// loadingTileSize is the written tile's edge: the source slide is
	// cropped to a centered square and resampled down to this.
	loadingTileSize = 512
	// loadingDim multiplies RGB by this factor (alpha stays opaque) —
	// the tile is a BACKGROUND, so it ships dimmed rather than dimmed by
	// every consumer's CSS.
	loadingDim = 0.55
	// loadingBlurSigma is the Gaussian's sigma in DESTINATION pixels;
	// the kernel support is 3σ (the tail there is ~1e-2 of the peak and
	// the kernel is normalized, so truncation is invisible).
	loadingBlurSigma = 3.0
)

// loadingBlur is the Gaussian the tile is downscaled with: a *draw.Kernel
// (golang.org/x/image/draw's extension point, the same construction as
// lanczos3) drawn from the closed form. The scaler stretches the kernel
// to the source pixel size when it downscales (x/image/draw
// newDistrib: support ×= scale, argument /= scale), so σ stays in
// destination pixels and the pass IS the blur — one scale, no separate
// convolution.
var loadingBlur = &draw.Kernel{
	Support: 3 * loadingBlurSigma,
	At: func(t float64) float64 {
		return math.Exp(-t * t / (2 * loadingBlurSigma * loadingBlurSigma))
	},
}

// loadingTileFrom applies the tile's three mutations to a decoded slide:
// center-crop to a square (the 16:9 → 1:1 cut), Gaussian-downscale to
// loadingTileSize × loadingTileSize, then dim RGB by loadingDim with an
// opaque alpha. Pure Go, deterministic, offline.
func loadingTileFrom(src *image.NRGBA) *image.NRGBA {
	b := src.Bounds()
	side := b.Dx()
	if b.Dy() < side {
		side = b.Dy()
	}
	// Centered square crop into a fresh, contiguous NRGBA (the scaler's
	// fast paths want one) — stdlib sub-rect copy, no resampling here.
	sq := image.NewNRGBA(image.Rect(0, 0, side, side))
	origin := image.Pt(b.Min.X+(b.Dx()-side)/2, b.Min.Y+(b.Dy()-side)/2)
	stddraw.Draw(sq, sq.Bounds(), src, origin, stddraw.Src)

	dst := image.NewNRGBA(image.Rect(0, 0, loadingTileSize, loadingTileSize))
	loadingBlur.Scale(dst, dst.Bounds(), sq, sq.Bounds(), draw.Src, nil)

	for i := 0; i < len(dst.Pix); i += 4 {
		for c := 0; c < 3; c++ {
			v := float64(dst.Pix[i+c]) * loadingDim
			dst.Pix[i+c] = uint8(v + 0.5)
		}
		dst.Pix[i+3] = 255 // opaque: the tile is a background, not a mask
	}
	return dst
}

// extractLoadingScreen writes dir/loading.png for one map from the
// install's loading-screen slide, best-first across loadingTiers. It is
// BEST-EFFORT and returns a NOTE ("" on success) rather than an error:
// a missing or undecodable screenshot is a decorative file the tile can
// do without, and one such file must never fail the all-or-nothing run.
func extractLoadingScreen(v *vpk, mapName, dir string) string {
	var lastErr error
	for _, tier := range loadingTiers {
		raw, found, err := v.read(loadingScreenPfx + tier + "/" + mapName + "_png.vtex_c")
		if err != nil {
			lastErr = err
			continue
		}
		if !found {
			continue // this tier has no slide for the map — try the next
		}
		img, err := decodeVTex(raw)
		if err != nil {
			lastErr = err
			continue // undecodable tier treated as absent
		}
		var buf bytes.Buffer
		if err := png.Encode(&buf, loadingTileFrom(img)); err != nil {
			return fmt.Sprintf("%s: loading screen not written (%v)", mapName, err)
		}
		if err := writeFileAtomic(filepath.Join(dir, packLoadingPNG), buf.Bytes()); err != nil {
			return fmt.Sprintf("%s: loading screen not written (%v)", mapName, err)
		}
		return ""
	}
	if lastErr != nil {
		return fmt.Sprintf("%s: no readable loading screen in the CS2 install (%v)", mapName, lastErr)
	}
	return fmt.Sprintf("%s: no loading screen in the CS2 install (tile has no background)", mapName)
}
