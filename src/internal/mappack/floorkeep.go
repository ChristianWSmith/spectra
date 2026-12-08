package mappack

import (
	"image"
	"math"

	"github.com/ChristianWSmith/spectra/internal/floors"
)

// The floor map's keeper: which parts of the world a radar can ever show.
// A lattice cell is culled only when every pixel within it, plus the margin
// the floor build reads, is outside. A pixel is outside when its alpha is
// exactly 0 in every radar layer and it is reachable from the image border
// through such pixels in four directions (so a diagonal-only gap does not
// leak). Clear pixels beyond the image count as outside. Enclosed clear
// pixels, and any pixel painted in some layer, are kept. The radar only speeds
// the build up; layers that cannot be merged pixel for pixel get no keeper,
// so the floor map is built unculled.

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

// radarKeeper is one map's radar layers merged into a single grid on the
// overview's transform, as a summed-area table of the kept pixels.
type radarKeeper struct {
	layer keepLayer
}

// keepLayer is the merged radar on the overview's world transform.
type keepLayer struct {
	posX, posY float64 // world XY of the image's top-left corner
	scale      float64 // world units per image pixel
	w, h       int     // image size in pixels
	sum        []int32 // (w+1) x (h+1) summed-area table of kept pixels
}

// newRadarKeeper builds the keeper over the decoded source radars of one map
// (the primary and every section layer) on the overview's transform. It is
// nil when there is no layer, the layers differ in size (they cannot be merged
// pixel for pixel), or no layer paints a pixel: nothing is known to be
// outside then.
func newRadarKeeper(imgs []*image.NRGBA, ov *Overview) floors.Keeper {
	if len(imgs) == 0 {
		return nil
	}
	w, h := imgs[0].Bounds().Dx(), imgs[0].Bounds().Dy()
	if w <= 0 || h <= 0 {
		return nil
	}
	for _, img := range imgs[1:] {
		if img.Bounds().Dx() != w || img.Bounds().Dy() != h {
			return nil
		}
	}
	paint := make([]bool, w*h)
	painted := false
	for _, img := range imgs {
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				if img.Pix[img.PixOffset(img.Rect.Min.X+x, img.Rect.Min.Y+y)+3] != 0 {
					paint[y*w+x] = true
					painted = true
				}
			}
		}
	}
	if !painted {
		return nil
	}
	return &radarKeeper{layer: newKeepLayer(keptPixels(paint, w, h), w, h, ov)}
}

// keptPixels marks every painted pixel and every clear pixel the flood from
// the image border cannot reach. The flood moves in four directions only, so
// two clear pixels that touch only diagonally are not connected.
func keptPixels(paint []bool, w, h int) []bool {
	outside := make([]bool, w*h)
	queue := make([]int, 0, w*h)
	push := func(i int) {
		if !paint[i] && !outside[i] {
			outside[i] = true
			queue = append(queue, i)
		}
	}
	for x := 0; x < w; x++ {
		push(x)
		push((h-1)*w + x)
	}
	for y := 0; y < h; y++ {
		push(y * w)
		push(y*w + w - 1)
	}
	for len(queue) > 0 {
		i := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		x, y := i%w, i/w
		if x > 0 {
			push(i - 1)
		}
		if x < w-1 {
			push(i + 1)
		}
		if y > 0 {
			push(i - w)
		}
		if y < h-1 {
			push(i + w)
		}
	}
	kept := make([]bool, w*h)
	for i := range kept {
		kept[i] = !outside[i]
	}
	return kept
}

// newKeepLayer builds the kept-pixel table of the merged radar. The logical
// radar is 1024 units wide, so an image W pixels wide has W/1024 pixels per
// logical unit: one pixel spans scale*1024/W world units.
func newKeepLayer(kept []bool, w, h int, ov *Overview) keepLayer {
	l := keepLayer{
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
			if kept[y*w+x] {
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

// Keeps reports whether the XY box holds a kept pixel. The pixel columns and
// rows the box touches are taken inclusively (conservative: a box edge on a
// pixel boundary keeps that pixel). Pixels beyond the image are outside.
func (k *radarKeeper) Keeps(x0, y0, x1, y1 float64) bool {
	l := &k.layer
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
