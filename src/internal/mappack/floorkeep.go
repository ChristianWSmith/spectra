package mappack

import (
	"image"
	"math"

	"github.com/ChristianWSmith/spectra/internal/floors"
)

// The floor map's keeper: which parts of the world a radar can ever show.
// A lattice cell is kept unless every radar pixel within it, plus the margin
// the floor build reads, has alpha exactly 0 in every radar layer. Outside
// the radar image there are no pixels, so that counts as clear (no cull is
// never granted for it). The radar only speeds the build up; any input this
// cannot map exactly gets no keeper, so the floor map is built unculled.

// radarKeeper is one map's radar layers as summed-area tables of painted
// pixels (alpha != 0) over the decoded source images.
type radarKeeper struct {
	layers []keepLayer
}

// keepLayer is one radar image on the overview's world transform.
type keepLayer struct {
	posX, posY float64 // world XY of the image's top-left corner
	scale      float64 // world units per image pixel
	w, h       int     // image size in pixels
	sum        []int32 // (w+1) x (h+1) summed-area table of painted pixels
}

// loadFloorKeeper returns the map's keeper, or nil (build everything) when the
// install, the overview, any radar layer the overview declares, or the
// painted footprint cannot be read exactly: a missing or undecodable radar, or
// a fully transparent radar. The overview's rotate key is not used: the pack
// keeps only pos_x, pos_y and scale, and the app maps every radar with that
// unrotated transform, so the cull uses the same one.
func loadFloorKeeper(cs2Dir, mapName string) floors.Keeper {
	pak := resolvePak(cs2Dir)
	if pak == "" {
		return nil
	}
	v, err := openVPK(pak)
	if err != nil {
		return nil
	}
	defer v.close()
	ov, err := readOverview(v, mapName)
	if err != nil || ov == nil {
		return nil
	}
	raw, found, err := v.read(radarPrefix + mapName + radarSuffix)
	if err != nil || !found {
		return nil
	}
	primary, err := decodeVTex(raw)
	if err != nil {
		return nil
	}
	imgs := []*image.NRGBA{primary}
	for _, sec := range ov.Sections {
		if _, ok := packLayerFile(sec.Name); !ok {
			return nil
		}
		if sec.Name == "default" {
			continue
		}
		raw, found, err := v.read(radarPrefix + mapName + "_" + sec.Name + radarSuffix)
		if err != nil || !found {
			return nil
		}
		img, err := decodeVTex(raw)
		if err != nil {
			return nil
		}
		imgs = append(imgs, img)
	}
	return newRadarKeeper(imgs, ov)
}

// newRadarKeeper builds the keeper over the decoded source radars of one map
// (the primary and every section layer) on the overview's transform. It is
// nil when no layer paints a pixel: nothing is known to be clear then.
func newRadarKeeper(imgs []*image.NRGBA, ov *Overview) floors.Keeper {
	if len(imgs) == 0 {
		return nil
	}
	k := &radarKeeper{}
	painted := false
	for _, img := range imgs {
		l := newKeepLayer(img, ov)
		if l == nil {
			return nil
		}
		painted = painted || l.sum[len(l.sum)-1] > 0
		k.layers = append(k.layers, *l)
	}
	if !painted {
		return nil
	}
	return k
}

// newKeepLayer builds the painted-pixel table of one decoded radar. The
// logical radar is 1024 units wide, so an image W pixels wide has W/1024
// pixels per logical unit: one pixel spans scale*1024/W world units.
func newKeepLayer(img *image.NRGBA, ov *Overview) *keepLayer {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	if w <= 0 || h <= 0 {
		return nil
	}
	l := &keepLayer{
		posX:  ov.PosX,
		posY:  ov.PosY,
		scale: ov.Scale * logicalRadarWidth / float64(w),
		w:     w,
		h:     h,
		sum:   make([]int32, (w+1)*(h+1)),
	}
	tw := w + 1
	for y := 0; y < h; y++ {
		row := int32(0)
		for x := 0; x < w; x++ {
			if img.Pix[img.PixOffset(img.Rect.Min.X+x, img.Rect.Min.Y+y)+3] != 0 {
				row++
			}
			l.sum[(y+1)*tw+x+1] = l.sum[y*tw+x+1] + row
		}
	}
	return l
}

// logicalRadarWidth is the radar's logical width in world-transform units (the
// overview's scale is per logical unit).
const logicalRadarWidth = 1024

// Keeps reports whether the XY box holds a painted pixel of any layer. Pixels
// outside every image are clear.
func (k *radarKeeper) Keeps(x0, y0, x1, y1 float64) bool {
	for i := range k.layers {
		if k.layers[i].painted(x0, y0, x1, y1) {
			return true
		}
	}
	return false
}

// painted reports whether the box covers a painted pixel of this layer. The
// pixel columns and rows the box touches are taken inclusively (conservative:
// a box edge on a pixel boundary keeps that pixel).
func (l *keepLayer) painted(x0, y0, x1, y1 float64) bool {
	c0 := int(math.Floor((x0 - l.posX) / l.scale))
	c1 := int(math.Floor((x1 - l.posX) / l.scale))
	r0 := int(math.Floor((l.posY - y1) / l.scale))
	r1 := int(math.Floor((l.posY - y0) / l.scale))
	c0, r0 = max(c0, 0), max(r0, 0)
	c1, r1 = min(c1, l.w-1), min(r1, l.h-1)
	if c0 > c1 || r0 > r1 {
		return false
	}
	tw := l.w + 1
	n := l.sum[(r1+1)*tw+c1+1] - l.sum[r0*tw+c1+1] - l.sum[(r1+1)*tw+c0] + l.sum[r0*tw+c0]
	return n > 0
}
