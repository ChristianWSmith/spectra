package radartiles

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"math"
	"math/bits"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/ChristianWSmith/spectra/internal/orthodraw"
	"github.com/ChristianWSmith/spectra/internal/raster"
)

// Port of tiles.py: the whole map is decided once (geometry pieces, uncut, first shoot for the used
// materials, decide, ground colours, the border), then every block of BlockSize px at the chosen units
// per px is drawn 2x larger with a margin of 70 units, scaled down and cut into 512 px tiles. The
// coarser levels are made from four tiles each until one tile is left.

// Tile geometry (tiles.py TILE, BLOCK, SS, MARGIN).
const (
	TileSize    = 512
	BlockSize   = 1024
	Supersample = 2
	Margin      = 70.0 // units around a block: reach of the soft shadows and of the wall band
	decideK     = 4    // px per radar px of the whole-map decision
	quality     = 90   // WebP quality of the tiles
)

// MaterialSource gives the material table and textures for the materials that are used (the caller
// loads them; this package reads no files). used is per material. The textures are given one at a time
// (see orthodraw.TextureSource).
type MaterialSource func(used []bool) ([]orthodraw.Material, orthodraw.TextureSource, error)

// Map is one map level decided once: what every block is drawn with.
type Map struct {
	In     *Input
	Walk   *Walk
	Geo    orthodraw.Geometry
	Pieces *Pieces
	Things []bool
	Dec    *Decision
	Level  *Level   // the final heights and the scene of the materials in use
	Seen   []uint8  // ground colours, RGB, 512 x 512 (1/8 of the whole map), for holes without geometry
	Shown  []bool   // the whole map at decideK px per radar px: where something is drawn
	Zones  []Region // the zones, decided once on the whole map (nil: none)
	Top    float32  // the highest seen height, for the light of the nothing-seen pixels
	Scale  float64  // units per radar px
	detail float64  // the finest units per px Render is asked for (0: any); the textures keep the levels for it
}

// NewMapAt decides a level for renders at detail units per px or coarser (0: any), with every texture
// level kept. leafy and needed are per material: leafy ones are split apart as plants, needed ones are
// always loaded (the research program's holes and clear materials). The collision solids in in and the
// walkable grid in w come from BuildWalk. ctx is checked between the steps. Give the finest units per px
// that Render will be asked for, so that the textures are read with only the mip levels such renders
// sample, and the peak of the decision is low. Render refuses a finer one.
func NewMapAt(ctx context.Context, detail float64, in *Input, w *Walk, geo orthodraw.Geometry, leafy, needed []bool, mats MaterialSource, zones []Zone, areas [][][3]float64) (*Map, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	nm := 0
	for _, m := range geo.Mat {
		nm = max(nm, int(m)+1)
	}
	dummy := make([]orthodraw.Material, nm)
	for i := range dummy {
		dummy[i] = orthodraw.Material{Color: -1, Color2: -1, Mask: -1, Paint: -1, R: 1, G: 1, B: 1, Amount: 1}
	}
	s0, err := orthodraw.NewScene(geo, dummy, nil)
	if err != nil {
		return nil, err
	}
	full := Box{0, 0, 1024, 1024}
	cl := BuildClimb(in, w, Around) // once: the masks below change only the walls
	h0, err := BuildHeightsFrom(cl, w, nil)
	if err != nil {
		return nil, err
	}
	pc := SplitPieces(geo, leafy)
	wk := &Work{} // the buffers of the shots of NewMap; dropped at its end
	lv0 := &Level{In: in, W: w, H: h0, S: s0, Work: wk}
	free1, openTop := Uncut(lv0, pc, nil, nil)
	things := Standing(pc, w, h0)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	h1, err := BuildHeightsFrom(cl, w, &Mask{W: decideK * 1024, H: decideK * 1024, Pix: free1})
	if err != nil {
		return nil, err
	}
	gaps, _ := Uncut(&Level{In: in, W: w, H: h1, S: s0, Work: wk}, pc, things, openTop) // the last use of the open-cut heights
	free := make([]bool, len(free1))
	for i := range free {
		free[i] = free1[i] || gaps[i]
	}
	h2, err := BuildHeightsFrom(cl, w, &Mask{W: decideK * 1024, H: decideK * 1024, Pix: free})
	if err != nil {
		return nil, err
	}
	first := &Level{In: in, W: w, H: h2, S: s0, Work: wk}
	q0 := first.ShootGeometry(full, decideK) // only its IDs are read
	used := make([]bool, nm)
	copy(used, needed)
	for _, id := range q0.ID {
		if id >= 0 {
			used[geo.Mat[id]] = true
		}
	}
	mm, src, err := mats(used)
	if err != nil {
		return nil, err
	}
	// the whole-map shoot at in.Scale/decideK and the renders at detail/Supersample are the finest views
	sceneUpp := 0.0
	if detail > 0 {
		sceneUpp = min(detail/Supersample, in.Scale/decideK)
	}
	sc, err := orthodraw.NewSceneAt(geo, mm, src, sceneUpp)
	if err != nil {
		return nil, err
	}
	lv := &Level{In: in, W: w, H: h2, S: sc, Work: wk}
	q := lv.Shoot(full, decideK, nil)
	sc.ReleaseView() // the whole-map setups are not kept: every block builds its own
	wk.dropShot()
	s := in.Scale
	dec := Decide(q, pc, things, gaps, s/decideK, decideK)
	seen := groundColours(q)
	wk.dropBlur()
	edge := Apply(q, pc, dec, full, decideK, s/decideK)
	dec.Gap = slices.Clone(edge.Slit) // the plan of the small gaps, for the blocks' edges
	wk.dropApply()
	top := float32(math.Inf(-1))
	for i := range edge.Shown {
		if edge.Shown[i] && !edge.Cap[i] && q.Z[i] > top {
			top = q.Z[i]
		}
	}
	lv.Work = nil // the map shoots with its own buffers, made by Render
	return &Map{In: in, Walk: w, Geo: geo, Pieces: pc, Things: things, Dec: dec, Level: lv, Seen: seen,
		Shown: slices.Clone(edge.Shown), Top: top, Scale: s, detail: detail, Zones: DecideZones(in, q, edge, zones, areas)}, nil
}

// groundColours is the colour of the ground around every place (tiles.py ground()): the blurred
// colour of the ground, every pixel painted from it, sampled at 1/8 of the whole map.
func groundColours(q *Shot) []uint8 {
	g := make([]bool, q.W*q.H)
	for i := range g {
		g[i] = q.Dist[i] == 0 && q.ID[i] >= 0 && math.Abs(float64(q.Over[i])) < Step
	}
	// every pixel is a hole painted from the ground: only the pixels sampled below are needed, so
	// the blur is read at their cells and the shot is not copied
	got, sw := groundBlur(q, g, q.work)
	const f = 8
	sh8 := q.H / f
	out := make([]uint8, 0, (q.W/f)*(q.H/f)*3)
	for y := 0; y < q.H; y += f {
		for x := 0; x < q.W; x += f {
			c := min(y/f, sh8-1)*sw + min(x/f, sw-1)
			for k := range got {
				out = append(out, uint8(min(max(got[k][c], 0), 255)))
			}
		}
	}
	return out
}

// Sink receives one tile: level 0 is the finest; x, y index the 512 px tiles of that level, and im
// is RGBA (straight alpha). Tiles with nothing drawn are not sent.
type Sink func(level, x, y int, im *image.NRGBA) error

// Progress is told after every block: done and total blocks.
type Progress func(done, total int)

// IndexVersion is the tile index's format: the "version" key of index.json. It is 1 at the baseline.
// Raise it only AFTER the first release, when the index layout changes in a way an older reader must
// refuse; the tile images do not depend on it. An index without the key reads as 1; any other number is
// an unusable set (CheckIndexVersion), refused by every reader with a reason, never rebuilt over.
const IndexVersion = 1

// ErrIndexVersion is the reason a set of another index format is unusable. Readers show it, never a guess.
var ErrIndexVersion = errors.New("tile set was written by a different version of Spectra, so it is not used")

// CheckIndexVersion refuses an index.json whose "version" is another number. A missing key reads as
// IndexVersion; a document that does not decode is left to the typed reader to report.
func CheckIndexVersion(raw []byte) error {
	var v struct {
		Version *int `json:"version"`
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil
	}
	if v.Version != nil && *v.Version != IndexVersion {
		return ErrIndexVersion
	}
	return nil
}

// Index is the index.json document of a set (the frontend loader's contract). Width and Height are the
// frame at level 0 in px: 1024 frame px at Upp units per px.
type Index struct {
	Version int        `json:"version,omitempty"`
	Tile    int        `json:"tile"`
	Upp     float64    `json:"upp"`
	Width   int        `json:"width"`
	Height  int        `json:"height"`
	Levels  int        `json:"levels"`
	Have    [][]string `json:"have"`
	// Source is what the tiles show: RadarSource for the game's own radar image upscaled (WriteRadarSet),
	// "" for a map drawn from its geometry (omitted from the document, so drawn sets are unchanged).
	Source string `json:"source,omitempty"`
	// SourceUpp is the detail of the radar image itself, before it is upscaled: the game units per px of
	// its own pixels (map scale * 1024 / the image's width). Zero for a set that is not a radar image.
	// A high-res render is only offered at a resolution finer than this (mappack.RenderAllowed).
	SourceUpp float64 `json:"sourceUpp,omitempty"`
}

// Render draws the map at upp units per px (level 0), sends every tile to sink and returns the index.
// It runs on one goroutine. A cancelled ctx stops it between blocks and tiles.
func (m *Map) Render(ctx context.Context, upp float64, sink Sink, progress Progress) (*Index, error) {
	if !(upp > 0) {
		return nil, errors.New("radartiles: units per px must be positive")
	}
	if m.detail > 0 && upp < m.detail*(1-1e-9) {
		return nil, fmt.Errorf("radartiles: %g units per px is finer than the map was decided for (%g)", upp, m.detail)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	defer m.Level.S.ReleaseView()
	m.Level.Work = &Work{} // the buffers of this render: every block reuses them
	defer func() { m.Level.Work = nil }()
	k := m.Scale / upp
	N := int(math.Ceil(1024*k/TileSize)) * TileSize
	mg := int(math.Ceil(Margin/upp/8)) * 8
	have, levels, err := renderGrid(ctx, N,
		func(bx, by int) bool { return m.blockShown(bx, by, k) },
		func(bx, by int) (*image.NRGBA, error) { return m.drawBlock(bx, by, k, upp, mg) },
		sink, progress)
	if err != nil {
		return nil, err
	}
	w := int(math.Round(1024 * m.Scale / upp))
	return &Index{Version: IndexVersion, Tile: TileSize, Upp: upp, Width: w, Height: w, Levels: levels, Have: have}, nil
}

// renderGrid is the tile pipeline of a set: the n px square at level 0 (n a multiple of TileSize) is
// drawn block by block (BlockSize px, the blocks shown reports), every block is cut into its tiles at
// the levels below one tile per block, and the coarser levels are made from the blocks' halves until one
// tile is left. draw returns the block's BlockSize square (straight alpha). It returns the tile names per
// level (sorted) and the number of levels.
func renderGrid(ctx context.Context, n int, shown func(bx, by int) bool, draw func(bx, by int) (*image.NRGBA, error), sink Sink, progress Progress) (have [][]string, levels int, err error) {
	total := 0
	for by := 0; by < n; by += BlockSize {
		for bx := 0; bx < n; bx += BlockSize {
			if shown(bx, by) {
				total++
			}
		}
	}
	low := map[[2]int]*image.NRGBA{}
	lowLevel := bits.Len(BlockSize/TileSize) - 1 // the level of one tile per block: 2 for 2048 px, 1 for 1024
	out := &tileOut{sink: sink}
	done := 0
	for by := 0; by < n; by += BlockSize {
		for bx := 0; bx < n; bx += BlockSize {
			if err := ctx.Err(); err != nil {
				return nil, 0, err
			}
			if !shown(bx, by) {
				continue
			}
			im, err := draw(bx, by)
			if err != nil {
				return nil, 0, err
			}
			// the block's tiles at every level below the one tile of the block (lowLevel)
			cur := im
			for level := 0; level < lowLevel; level++ {
				if level > 0 {
					cur = halfNRGBA(cur)
				}
				for y := 0; y < BlockSize>>level; y += TileSize {
					for x := 0; x < BlockSize>>level; x += TileSize {
						if err := out.emit(level, (bx>>level+x)/TileSize, (by>>level+y)/TileSize, subImage(cur, x, y, TileSize)); err != nil {
							return nil, 0, err
						}
					}
				}
			}
			low[[2]int{bx / BlockSize, by / BlockSize}] = halfNRGBA(cur)
			done++
			if progress != nil {
				progress(done, total)
			}
		}
	}
	for level := lowLevel; len(low) > 0; level++ {
		for _, p := range sortedKeys(low) {
			if err := out.emit(level, p[0], p[1], low[p]); err != nil {
				return nil, 0, err
			}
		}
		if len(low) == 1 && low[[2]int{0, 0}] != nil {
			break
		}
		low = coarser(low)
	}
	levels = max(out.levels, 1)
	for len(out.have) < levels {
		out.have = append(out.have, []string{})
	}
	for _, list := range out.have {
		sortTiles(list)
	}
	return out.have, levels, nil
}

// sortedKeys is the keys of low in order of y, then x: map iteration order is random, and the tiles
// and index.json must come out the same on every run.
func sortedKeys(low map[[2]int]*image.NRGBA) [][2]int {
	keys := make([][2]int, 0, len(low))
	for p := range low {
		keys = append(keys, p)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i][1] != keys[j][1] {
			return keys[i][1] < keys[j][1]
		}
		return keys[i][0] < keys[j][0]
	})
	return keys
}

// sortTiles orders the "x_y" names of one level by y, then x (numerically, not as text).
func sortTiles(names []string) {
	pos := func(s string) (x, y int) {
		a, b, _ := strings.Cut(s, "_")
		x, _ = strconv.Atoi(a)
		y, _ = strconv.Atoi(b)
		return x, y
	}
	sort.Slice(names, func(i, j int) bool {
		xi, yi := pos(names[i])
		xj, yj := pos(names[j])
		if yi != yj {
			return yi < yj
		}
		return xi < xj
	})
}

// coarser makes the next level: four tiles of a level are one tile of the level above, halved.
func coarser(low map[[2]int]*image.NRGBA) map[[2]int]*image.NRGBA {
	up := map[[2]int]*image.NRGBA{}
	for p, im := range low {
		q := [2]int{p[0] / 2, p[1] / 2}
		t := up[q]
		if t == nil {
			t = image.NewNRGBA(image.Rect(0, 0, 2*TileSize, 2*TileSize))
			up[q] = t
		}
		putSub(t, im, (p[0]%2)*TileSize, (p[1]%2)*TileSize)
	}
	out := make(map[[2]int]*image.NRGBA, len(up))
	for q, t := range up {
		out[q] = halfNRGBA(t)
	}
	return out
}

// tileOut sends the tiles that have something drawn and keeps the list for index.json.
type tileOut struct {
	sink   Sink
	have   [][]string
	levels int
}

func (o *tileOut) emit(level, x, y int, im *image.NRGBA) error {
	if !nonEmpty(im) {
		return nil
	}
	for len(o.have) <= level {
		o.have = append(o.have, []string{})
	}
	o.have[level] = append(o.have[level], fmt.Sprintf("%d_%d", x, y))
	o.levels = max(o.levels, level+1)
	return o.sink(level, x, y, im)
}

// blockShown reports whether a block (level-0 px from bx, by) covers something drawn (tiles.py:
// the margin of two px is looked at too).
func (m *Map) blockShown(bx, by int, k float64) bool {
	r := func(v float64) int { return int(math.Min(math.Max(v/k*decideK, 0), decideK*1024-1)) }
	y0, y1 := r(float64(by-2)), r(float64(by+BlockSize+2))
	x0, x1 := r(float64(bx-2)), r(float64(bx+BlockSize+2))
	for y := y0; y <= y1; y++ {
		for x := x0; x <= x1; x++ {
			if m.Shown[y*decideK*1024+x] {
				return true
			}
		}
	}
	return false
}

// drawBlock draws one block with its margin and returns the BlockSize square, RGBA.
func (m *Map) drawBlock(bx, by int, k, upp float64, mg int) (*image.NRGBA, error) {
	n := BlockSize + 2*mg
	box := Box{X: float64(bx-mg) / k, Y: float64(by-mg) / k, W: float64(n) / k, H: float64(n) / k}
	ks := k * Supersample
	f := decideK / ks / 8
	fill := func(sh *Shot, hole, ground []bool, floor []float32) {
		for i, h := range hole {
			if !h {
				continue
			}
			y, x := i/sh.W, i%sh.W
			sy := clampInt(int(float64(((by-mg)*Supersample+y))*f), 0, 511)
			sx := clampInt(int(float64(((bx-mg)*Supersample+x))*f), 0, 511)
			g := (sy*512 + sx) * 3
			sh.RGB[3*i], sh.RGB[3*i+1], sh.RGB[3*i+2] = m.Seen[g], m.Seen[g+1], m.Seen[g+2]
			sh.Z[i], sh.NZ[i] = floor[i], 1
		}
	}
	q := m.Level.Shoot(box, ks, fill)
	edge := Apply(q, m.Pieces, m.Dec, box, ks, upp/Supersample)
	wk := m.Level.Work
	var free []bool
	if len(m.Zones) > 0 {
		wk.free = fit(wk.free, len(edge.Shown))
		free = wk.free
		for i := range free {
			free[i] = edge.Shown[i] && !edge.Cap[i] && q.Over[i] <= Step && !edge.Thing[i]
		}
	}
	// Dist, Over and the base of the shot are not read past this point: Light takes their memory for
	// its height, occlusion and wall arrays, so the block holds three float arrays fewer
	wk.ortho.Lend(wk.dist, wk.over, wk.base)
	rgb := orthodraw.Light(orthodraw.Relief{W: q.W, H: q.H, Z: q.Z, NZ: q.NZ, Cap: edge.Cap, RGB: q.RGB,
		Upp: upp / Supersample, Top: m.Top, HasTop: true}, &wk.ortho)
	// the per-pixel arrays of the shot are not needed past this point: let them go before the
	// scaling, so the peak is the block's colours and not all of its arrays at once
	shown := edge.Shown
	q.Z, q.NZ, q.ID, q.Over, q.Dist, q.Inside, q.Near, q.RGB = nil, nil, nil, nil, nil, nil, nil, nil
	edge.Thing = nil
	if free != nil {
		DrawZones(rgb, q.W, q.H, box, ks, upp/Supersample, free, m.Zones)
	}
	rgba := orthodraw.Shrink(rgb, shown, q.W, q.H, n, n, &wk.ortho)
	im := &image.NRGBA{Pix: rgba, Stride: 4 * n, Rect: image.Rect(0, 0, n, n)}
	return subImage(im, mg, mg, BlockSize), nil
}

// subImage copies the size x size square at (x, y) into a new image.
func subImage(src *image.NRGBA, x, y, size int) *image.NRGBA {
	out := image.NewNRGBA(image.Rect(0, 0, size, size))
	for r := 0; r < size; r++ {
		copy(out.Pix[r*out.Stride:(r+1)*out.Stride], src.Pix[(y+r)*src.Stride+4*x:(y+r)*src.Stride+4*(x+size)])
	}
	return out
}

// putSub copies src into dst at (x, y).
func putSub(dst, src *image.NRGBA, x, y int) {
	w := src.Rect.Dx()
	for r := 0; r < src.Rect.Dy(); r++ {
		copy(dst.Pix[(y+r)*dst.Stride+4*x:(y+r)*dst.Stride+4*(x+w)], src.Pix[r*src.Stride:r*src.Stride+4*w])
	}
}

// halfNRGBA is orthodraw.Half of an image with even sides.
func halfNRGBA(im *image.NRGBA) *image.NRGBA {
	w, h := im.Rect.Dx(), im.Rect.Dy()
	out := image.NewNRGBA(image.Rect(0, 0, w/2, h/2))
	copy(out.Pix, orthodraw.Half(im.Pix, w, h))
	return out
}

// nonEmpty reports whether anything is drawn in the image (alpha somewhere).
func nonEmpty(im *image.NRGBA) bool {
	for i := 3; i < len(im.Pix); i += 4 {
		if im.Pix[i] != 0 {
			return true
		}
	}
	return false
}

// WriteSet renders the map at upp units per px into dir: <dir>/<level>/<x>_<y>.webp for every tile
// with something drawn, then <dir>/index.json last, so a run that is cut short leaves no usable set.
// The directory is created when missing; existing tiles of other runs are not removed.
func (m *Map) WriteSet(ctx context.Context, dir string, upp float64, progress Progress) (*Index, error) {
	idx, err := m.Render(ctx, upp, fileSink(dir), progress)
	if err != nil {
		return nil, err
	}
	return idx, writeIndex(dir, idx)
}

// fileSink writes every tile into dir as <level>/<x>_<y>.webp (the WebP tiles of a set).
func fileSink(dir string) Sink {
	return func(level, x, y int, im *image.NRGBA) error {
		b, err := raster.EncodeWebP(im, quality)
		if err != nil {
			return err
		}
		d := filepath.Join(dir, strconv.Itoa(level))
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(d, fmt.Sprintf("%d_%d.webp", x, y)), b, 0o644)
	}
}

// writeIndex writes dir/index.json, the last file of a set.
func writeIndex(dir string, idx *Index) error {
	idx.Version = IndexVersion
	b, err := json.Marshal(idx)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "index.json"), b, 0o644)
}
