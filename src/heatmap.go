package main

import (
	"fmt"
	"math"
	"slices"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// Heatmap rastering: every heatmap kind (presence, the kill/death/damage
// events, the per-grenade throw/detonation events, and the signed kd
// combine) plots world points into the SAME
// fixed grid, so the shared arithmetic lives here — sampled extents →
// ±heatmapPad bounds → per-axis cell sizes → per-sample delta splat →
// separable Gaussian convolution → max cell. Each sample deposits its
// weight at its cell, then one horizontal and one vertical pass of the
// precomputed 1D taps spread it (the 2D kernel is separable, so this is
// identical to splatting the full 2D kernel per sample at a fraction of
// the cost — resolution stays affordable, which is what lets the grid
// track the renderer's display resolution). The presence kind weighs
// each kept point by the frame dwell (dt), the event kinds by 1; the kd
// kind differences the kills and deaths rasters (GetHeatmapKD below).
// Everything else is identical.

// heatmapGridSide is the raster resolution per axis (128×128): the
// renderer interpolates between cell centers, and 128 cells across the
// padded map span puts a 3σ blob (900u) on ~18 cells — enough that the
// interpolated field reads as a continuous glow instead of the blocky
// upscale a coarser grid forces. Cells also halve vs a 64-side grid, so
// the kd combine's resample steps and the wire payload stay small
// (~16k cells).
const heatmapGridSide = 128

// heatmapSigmaWorld is the kernel standard deviation in world units — the
// "radiation" distance. 150u reads as a soft blob on the radar (a player
// is ~48u wide; the 3σ reach of 450u is about half a bomb site), so a
// handful of nearby events merge into one glow while lone samples stay
// faint. The sigma is honored in world units at every extent — it is
// scaled into cell space uncapped (the convolution cost is per grid, not
// per sample, so a tiny extent needs no tap-count cap).
const heatmapSigmaWorld = 150.0

// heatmapKernelSigmas is the kernel radius in standard deviations.
const heatmapKernelSigmas = 3.0

// heatmapKernelReach is the full kernel reach (3σ). It doubles as the
// padding around the sampled extents, so a point at the very edge of the
// extent still paints a whole blob instead of a clipped half — every
// in-extent kernel fits entirely inside the padded grid.
const heatmapKernelReach = heatmapKernelSigmas * heatmapSigmaWorld // 450

// heatmapPad is the world-unit padding added around the sampled extents
// (= the kernel reach, so blobs never clip at the raster border).
const heatmapPad = heatmapKernelReach

// grenadeHeatmapSpec binds one per-grenade heatmap kind to its
// population: the events.kind every sample comes from and the stored
// utility kind the event's weapon must normalize to.
type grenadeHeatmapSpec struct {
	eventKind string // models.EventGrenadeThrow | models.EventGrenade
	utilKind  string // models.UtilityWeaponKind output — the stored kind
}

// grenadeHeatmapKinds is THE registry of the per-grenade heatmap kinds,
// one pair per grenade type: "<util>_thrown" plots where grenades were
// thrown (events.grenade_throw — pos_* is the projectile's position when
// it spawned, i.e. the throw origin) and "<util>_det" plots where they
// detonated (events.grenade — pos_* is the blast position). Both flavors
// read the SAME stored columns (events.pos_x/pos_y), so this adds no
// schema and no extract change; a row with a NULL position is skipped
// like every other event kind (no guessed fallback).
//
// The util half is the stored utility vocabulary — the image of
// models.utilityWeaponKinds (internal/models/weapons.go), the ONE
// weapon→kind projection every layer shares: "molotov" covers Molotov AND
// Incendiary Grenade (both teams' flames pair as one kind), so those two
// grenade types share ONE heatmap pair and no second normalization table
// exists here. The set is pinned to that canonical map by
// TestGrenadeHeatmapKindsMatchCanonicalUtilitySet.
var grenadeHeatmapKinds = map[string]grenadeHeatmapSpec{
	"he_thrown":      {eventKind: models.EventGrenadeThrow, utilKind: "he"},
	"he_det":         {eventKind: models.EventGrenade, utilKind: "he"},
	"flash_thrown":   {eventKind: models.EventGrenadeThrow, utilKind: "flash"},
	"flash_det":      {eventKind: models.EventGrenade, utilKind: "flash"},
	"smoke_thrown":   {eventKind: models.EventGrenadeThrow, utilKind: "smoke"},
	"smoke_det":      {eventKind: models.EventGrenade, utilKind: "smoke"},
	"molotov_thrown": {eventKind: models.EventGrenadeThrow, utilKind: "molotov"},
	"molotov_det":    {eventKind: models.EventGrenade, utilKind: "molotov"},
	"decoy_thrown":   {eventKind: models.EventGrenadeThrow, utilKind: "decoy"},
	"decoy_det":      {eventKind: models.EventGrenade, utilKind: "decoy"},
}

// heatmapRaster is one bounds→cells mapping: the padded bounds, the cell
// sizes (floored at one world unit so a tiny extent still fills the
// grid), the precomputed separable kernel taps for this cell size, the
// row-major heatmapGridSide² delta buffer (add) and the convolved result
// (grid).
// DATA-BOUNDARY-EXCEPTION-6 — The presence/heatmap raster buckets raw import facts into cells in the service — never stored, never freshness-tracked, shared with no other surface; declared in PRODUCT.md carve-out 1 (service bucketing).
type heatmapRaster struct {
	minX, minY float64
	maxX, maxY float64
	cellW      float64
	cellH      float64
	kX         []float64 // 1D x taps — center tap = 1 (peak-normalized)
	kY         []float64 // 1D y taps
	deltas     []float64
	cells      []float64
	rendered   bool
}

// newHeatmapRaster derives the raster from the already-filtered sampled
// extents of the points that will be plotted (the caller owns the
// filtering; an empty extent set is an early return, not a raster).
func newHeatmapRaster(minX, minY, maxX, maxY float64) heatmapRaster {
	minX, minY, maxX, maxY = minX-heatmapPad, minY-heatmapPad, maxX+heatmapPad, maxY+heatmapPad
	cellW := (maxX - minX) / heatmapGridSide
	cellH := (maxY - minY) / heatmapGridSide
	if cellW <= 0 {
		cellW = 1
	}
	if cellH <= 0 {
		cellH = 1
	}
	g := heatmapRaster{
		minX: minX, minY: minY, maxX: maxX, maxY: maxY,
		cellW: cellW, cellH: cellH,
		deltas: make([]float64, heatmapGridSide*heatmapGridSide),
		cells:  make([]float64, heatmapGridSide*heatmapGridSide),
	}
	g.buildKernel()
	return g
}

// gaussianTap is one separable kernel weight: a Gaussian (σ in cell
// space) windowed by (1−u²)² with u = |offset| / (3σ) — the window is 1
// (and flat) at the center and exactly 0 at the 3σ reach, so a splat
// ends in transparency instead of the hard ring an abruptly truncated
// Gaussian would leave (the renderer's √ intensity curve amplifies a
// bare e^−4.5 ≈ 1%-of-peak cutoff to a clearly visible edge).
func gaussianTap(offset int, sigmaCells float64) float64 {
	u := math.Abs(float64(offset)) / (heatmapKernelSigmas * sigmaCells)
	if u >= 1 {
		return 0
	}
	w := math.Exp(-0.5 * float64(offset*offset) / (sigmaCells * sigmaCells))
	t := 1 - u*u
	return w * t * t
}

// buildKernel precomputes the separable Gaussian taps for the raster's
// per-axis cell sizes (the 2D kernel is kX·kY). Weights are
// peak-normalized (the center tap is gaussianTap(0) = 1): an isolated
// sample still reads as ~1 in its cell — the legend's count/dwell-seconds
// scale is unchanged — while the mass spreads across the blob instead of
// piling into one cell. The sigma is the world-unit target scaled into
// cell space (uncapped — see heatmapSigmaWorld); taps run to the 3σ
// reach, which equals heatmapPad in world units.
func (g *heatmapRaster) buildKernel() {
	build := func(sigmaCells float64) []float64 {
		r := int(math.Ceil(heatmapKernelSigmas * sigmaCells))
		k := make([]float64, 2*r+1)
		for d := -r; d <= r; d++ {
			k[d+r] = gaussianTap(d, sigmaCells)
		}
		return k
	}
	g.kX = build(heatmapSigmaWorld / g.cellW)
	g.kY = build(heatmapSigmaWorld / g.cellH)
}

// add deposits the weight of the world point (x, y) at its cell and
// reports whether the point landed inside the grid (points outside the
// padded bounds are dropped, mirroring the previous behavior of both
// kinds; the pad ≥ kernel reach keeps every in-extent blob whole). The
// blob itself is painted once, in convolve.
func (g *heatmapRaster) add(x, y, weight float64) bool {
	cx := int((x - g.minX) / g.cellW)
	cy := int((y - g.minY) / g.cellH)
	if cx < 0 || cx >= heatmapGridSide || cy < 0 || cy >= heatmapGridSide {
		return false
	}
	g.deltas[cy*heatmapGridSide+cx] += weight
	return true
}

// convolve spreads the accumulated deltas through the separable kernel —
// a horizontal pass with kX, then a vertical pass with kY (taps are
// clipped at the raster border, exactly as the per-sample splat did).
// It runs once, at grid time.
func (g *heatmapRaster) convolve() {
	side := heatmapGridSide
	rx := (len(g.kX) - 1) / 2
	ry := (len(g.kY) - 1) / 2
	tmp := make([]float64, side*side)
	for r := 0; r < side; r++ {
		row := r * side
		for c := 0; c < side; c++ {
			var sum float64
			for dx := -rx; dx <= rx; dx++ {
				if tx := c + dx; tx >= 0 && tx < side {
					sum += g.kX[dx+rx] * g.deltas[row+tx]
				}
			}
			tmp[row+c] = sum
		}
	}
	for r := 0; r < side; r++ {
		row := r * side
		for c := 0; c < side; c++ {
			var sum float64
			for dy := -ry; dy <= ry; dy++ {
				if ty := r + dy; ty >= 0 && ty < side {
					sum += g.kY[dy+ry] * tmp[ty*side+c]
				}
			}
			g.cells[row+c] = sum
		}
	}
	g.rendered = true
}

// grid renders the raster as the wire HeatmapGrid (kind and Samples are the
// caller's: presence counts the points it actually accumulated, events
// report the pre-raster sample count). It is the terminal operation: the
// first call convolves the deltas into cells. Pad carries this raster's
// kernel reach to the client — the region drill's expansion (HeatmapGrid.Pad
// in analyticservice.go).
func (g *heatmapRaster) grid(kind string, samples int) HeatmapGrid {
	if !g.rendered {
		g.convolve()
	}
	return HeatmapGrid{
		Kind: kind, W: heatmapGridSide, H: heatmapGridSide,
		MinX: g.minX, MinY: g.minY, MaxX: g.maxX, MaxY: g.maxY,
		Max: maxCell(g.cells), Samples: samples, Pad: heatmapPad, Cells: g.cells,
	}
}

// maxCell returns the largest value in a raster.
func maxCell(cells []float64) float64 {
	m := 0.0
	for _, v := range cells {
		if v > m {
			m = v
		}
	}
	return m
}

// maxAbsCell returns the largest magnitude in a (signed) raster — the kd
// grid's normalization radius: cells are signed, so the renderer
// normalizes by |v|max (see signedIntensity in lib/heatramp.js).
func maxAbsCell(cells []float64) float64 {
	m := 0.0
	for _, v := range cells {
		if a := math.Abs(v); a > m {
			m = a
		}
	}
	return m
}

// GetHeatmapKD is the signed "kd" heatmap: +1 at each kill position and
// −1 at each death position (a signed density field; cells read as net
// kills / net deaths at the kernel's peak-normalized scale). It reuses
// heatmapEvents (analyticservice.go) for BOTH populations — the same
// round/player/team filtering and attacker/victim position sourcing as
// the kills and deaths kinds — so the filter semantics cannot drift from
// those kinds; it lives beside the raster math here as a sibling of
// GetHeatmap rather than a case in its kind switch.
//
// The two populations rasterize over their own sampled bounds, so the
// combine differences them on the union of those bounds (each output
// cell samples the kills field minus the deaths field at its center).
func (s *AnalyticsService) GetHeatmapKD(matchID int64, f HeatmapFilter) (HeatmapGrid, error) {
	// Team filters resolve sides from the extractor's exact per-round
	// freeze-end samples (same helper GetHeatmap uses; sides are never
	// guessed from final sides here).
	exact, err := s.st.GetRoundPlayerSides(matchID)
	if err != nil {
		return HeatmapGrid{}, err
	}
	sideAt := func(steamID string, round int) string { return exact[round][steamID] }
	kills, err := s.heatmapEvents(matchID, "kills", f, sideAt)
	if err != nil {
		return HeatmapGrid{}, err
	}
	deaths, err := s.heatmapEvents(matchID, "deaths", f, sideAt)
	if err != nil {
		return HeatmapGrid{}, err
	}
	return combineSignedHeatmaps(kills, deaths), nil
}

// combineSignedHeatmaps differences two same-resolution rasters over the
// union of their world bounds. Each output cell samples the kills field
// minus the deaths field at the cell center (bilinear — both fields
// already carry the same world-unit kernel, so they subtract directly).
// Output cells hold net kills (positive) / net deaths (negative); Samples
// is the signed point count and Max the largest magnitude (maxAbsCell).
func combineSignedHeatmaps(kills, deaths HeatmapGrid) HeatmapGrid {
	kOK, dOK := heatmapHasSignal(kills), heatmapHasSignal(deaths)
	if !kOK && !dOK {
		return HeatmapGrid{Kind: "kd", W: heatmapGridSide, H: heatmapGridSide,
			Pad: heatmapPad, Cells: make([]float64, heatmapGridSide*heatmapGridSide)}
	}
	minX, minY := math.Inf(1), math.Inf(1)
	maxX, maxY := math.Inf(-1), math.Inf(-1)
	for _, side := range []struct {
		ok bool
		g  HeatmapGrid
	}{{kOK, kills}, {dOK, deaths}} {
		if !side.ok {
			continue
		}
		minX, minY = math.Min(minX, side.g.MinX), math.Min(minY, side.g.MinY)
		maxX, maxY = math.Max(maxX, side.g.MaxX), math.Max(maxY, side.g.MaxY)
	}
	cellW := (maxX - minX) / heatmapGridSide
	cellH := (maxY - minY) / heatmapGridSide
	cells := make([]float64, heatmapGridSide*heatmapGridSide)
	for r := 0; r < heatmapGridSide; r++ {
		y := minY + (float64(r)+0.5)*cellH
		for c := 0; c < heatmapGridSide; c++ {
			x := minX + (float64(c)+0.5)*cellW
			v := 0.0
			if kOK {
				v += sampleHeatmapCell(kills, x, y)
			}
			if dOK {
				v -= sampleHeatmapCell(deaths, x, y)
			}
			cells[r*heatmapGridSide+c] = v
		}
	}
	samples := 0
	if kOK {
		samples += kills.Samples
	}
	if dOK {
		samples += deaths.Samples
	}
	return HeatmapGrid{Kind: "kd", W: heatmapGridSide, H: heatmapGridSide,
		MinX: minX, MinY: minY, MaxX: maxX, MaxY: maxY,
		Max: maxAbsCell(cells), Samples: samples, Pad: heatmapPad, Cells: cells}
}

// heatmapHasSignal reports whether a raster carries data (the empty
// early-return has zero bounds and Max; a real raster's peak-normalized
// kernel always leaves a positive Max).
func heatmapHasSignal(g HeatmapGrid) bool { return g.Max > 0 }

// sampleHeatmapCell reads the field at the world point (x, y) by
// bilinear interpolation between the four surrounding cell centers —
// the smooth resample the signed combine needs: nearest-neighbour
// sampling left center-to-center steps in the union-bounds raster, and
// the renderer's interpolation could not smooth steps baked into the
// data. Cell centers sit at (i+0.5); points outside the raster (or a
// degenerate grid) read 0 — the union bounds extend past each
// population's own bounds — and cells beyond the border extend the edge
// value (constant extension, matching "the cell containing the point"
// within half a cell of the border).
func sampleHeatmapCell(g HeatmapGrid, x, y float64) float64 {
	if g.W <= 0 || g.H <= 0 || len(g.Cells) < g.W*g.H {
		return 0
	}
	cw := (g.MaxX - g.MinX) / float64(g.W)
	ch := (g.MaxY - g.MinY) / float64(g.H)
	if !(cw > 0) || !(ch > 0) {
		return 0
	}
	if x < g.MinX || x >= g.MaxX || y < g.MinY || y >= g.MaxY {
		return 0
	}
	u := (x-g.MinX)/cw - 0.5
	v := (y-g.MinY)/ch - 0.5
	i0, j0 := int(math.Floor(u)), int(math.Floor(v))
	fx, fy := u-float64(i0), v-float64(j0)
	read := func(i, j int) float64 {
		if i < 0 {
			i = 0
		} else if i >= g.W {
			i = g.W - 1
		}
		if j < 0 {
			j = 0
		} else if j >= g.H {
			j = g.H - 1
		}
		return g.Cells[j*g.W+i]
	}
	top := read(i0, j0) + (read(i0+1, j0)-read(i0, j0))*fx
	bot := read(i0, j0+1) + (read(i0+1, j0+1)-read(i0, j0+1))*fx
	return top + (bot-top)*fy
}

// heatPoint is one plotted sample of the general heatmap input. Every source
// yields these: the presence dwell, the event kinds, and any later source of
// raw positional facts is an ordinary producer. The source
// owns the population rules (which samples exist and their weights); the
// rasterizer owns the generic filters (round range, player list, team side,
// z band) and the bucketing.
type heatPoint struct {
	X, Y    float64 // world position
	Z       float64 // world Z, read only when HasZ
	HasZ    bool
	Weight  float64 // deposit weight: presence dwell seconds, events 1
	Layer   int     // output grid index (the position of the kind in rasterPoints' kinds)
	MatchID int64   // the match whose side lookup a team filter reads
	Round   int     // round number, for the round range and the side lookup
	Subject string  // steam id the player and team filters read ("" = none)
}

// heatStream walks a source's points batch by batch and must be re-walkable:
// the rasterizer calls it twice. extent=true walks the points that set the
// raster's bounds; extent=false walks the points that deposit. A source may
// walk fewer points in the extent walk (presence derives its bounds from every
// 8th frame and deposits every counted frame). The source reuses its batch
// buffer, so visit must not retain the slice.
type heatStream func(extent bool, visit func(batch []heatPoint) error) error

// heatPointBatch is the number of points a source hands over per visit.
const heatPointBatch = 4096

// heatFinite reports whether v is a usable plotted coordinate or weight.
func heatFinite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

// admit is the generic filter every heatmap kind shares: the round range
// (RoundFrom >= 0 is a lower bound, RoundTo 0 is open), the player list, the
// team side at the point's own round (a point with no subject or no stored
// side is dropped under a team filter), and the z band (zInBand: a missing Z
// follows IncludeUnknownZ). A non-finite position or weight never plots.
func (p heatPoint) admit(f HeatmapFilter, sideAt func(matchID int64, steamID string, round int) string) bool {
	if !heatFinite(p.X) || !heatFinite(p.Y) || !heatFinite(p.Weight) {
		return false
	}
	if f.RoundFrom >= 0 && p.Round < f.RoundFrom {
		return false
	}
	if f.RoundTo > 0 && p.Round > f.RoundTo {
		return false
	}
	if !f.admitsPlayer(p.Subject) {
		return false
	}
	if f.Team != "" && (p.Subject == "" || sideAt(p.MatchID, p.Subject, p.Round) != f.Team) {
		return false
	}
	return f.zInBand(p.Z, p.HasZ)
}

// rasterPoints rasters a point stream into one grid per kinds entry: layer i
// deposits into grid i, which carries Kind kinds[i]. The bounds of each layer
// come from the admitted points of the extent walk; a layer with no admitted
// extent point is the empty grid. The deposit walk adds each admitted point
// to its layer in the order the source yields them, so the grid is a pure
// function of the walk's order. Samples counts the deposits that landed in the
// grid. Memory is the layers' rasters plus the source's one batch.
func rasterPoints(stream heatStream, kinds []string, f HeatmapFilter,
	sideAt func(matchID int64, steamID string, round int) string) ([]HeatmapGrid, error) {
	type extent struct {
		minX, minY, maxX, maxY float64
		n                      int
	}
	ext := make([]extent, len(kinds))
	for i := range ext {
		ext[i] = extent{minX: math.Inf(1), minY: math.Inf(1), maxX: math.Inf(-1), maxY: math.Inf(-1)}
	}
	if err := stream(true, func(batch []heatPoint) error {
		for _, p := range batch {
			if !p.admit(f, sideAt) {
				continue
			}
			e := &ext[p.Layer]
			e.minX, e.minY = math.Min(e.minX, p.X), math.Min(e.minY, p.Y)
			e.maxX, e.maxY = math.Max(e.maxX, p.X), math.Max(e.maxY, p.Y)
			e.n++
		}
		return nil
	}); err != nil {
		return nil, err
	}

	rasters := make([]*heatmapRaster, len(kinds))
	for i, e := range ext {
		if e.n > 0 {
			g := newHeatmapRaster(e.minX, e.minY, e.maxX, e.maxY)
			rasters[i] = &g
		}
	}
	samples := make([]int, len(kinds))
	deposit := func(batch []heatPoint) error {
		for _, p := range batch {
			g := rasters[p.Layer]
			if g == nil || !p.admit(f, sideAt) {
				continue
			}
			if g.add(p.X, p.Y, p.Weight) {
				samples[p.Layer]++
			}
		}
		return nil
	}
	// With no admitted extent point in any layer there is nothing to deposit, and
	// the second walk may be costly (pooled presence reloads every sidecar).
	if slices.ContainsFunc(rasters, func(g *heatmapRaster) bool { return g != nil }) {
		if err := stream(false, deposit); err != nil {
			return nil, err
		}
	}

	out := make([]HeatmapGrid, len(kinds))
	for i, kind := range kinds {
		if rasters[i] == nil {
			out[i] = HeatmapGrid{Kind: kind, W: heatmapGridSide, H: heatmapGridSide,
				Pad: heatmapPad, Cells: make([]float64, heatmapGridSide*heatmapGridSide)}
			continue
		}
		out[i] = rasters[i].grid(kind, samples[i])
	}
	return out, nil
}

// eventRowStream visits one match set's event rows batch by batch (the store's
// ForEachEventsForMatches, or one match's rows in a test). The event source
// reads it twice (once per walk of rasterPoints), so every walk must yield the
// same rows in the same order. No walk holds more than one batch in the raster.
type eventRowStream func(visit func([]store.MatchEventRow) error) error

// eventHeatStream turns an event row stream into the point stream of the event
// kinds: layer i is kinds[i], and each row yields one point per kind whose
// population admits it (eventHeatPoint). Both walks yield the same points.
func eventHeatStream(rows eventRowStream, kinds []string) heatStream {
	return func(_ bool, visit func([]heatPoint) error) error {
		var buf []heatPoint
		return rows(func(batch []store.MatchEventRow) error {
			buf = buf[:0]
			for _, mr := range batch {
				for i, kind := range kinds {
					if p, ok := eventHeatPoint(mr, kind); ok {
						p.Layer = i
						buf = append(buf, p)
					}
				}
			}
			return visit(buf)
		})
	}
}

// eventSample is the one admit rule for an event heatmap kind: the plotted
// point of one event row under the kind's round, grenade-type, player, team
// and z-band filters, or ok=false when the row is dropped. sideAt resolves a
// party's side in the row's own match (a team filter drops a party with no
// stored side, so sides are never guessed).
func eventSample(mr store.MatchEventRow, kind string, f HeatmapFilter,
	sideAt func(matchID int64, steamID string, round int) string) (x, y float64, ok bool) {
	_, x, y, ok = admitEventPoint(mr, kind, f, sideAt)
	return x, y, ok
}

// admitEventPoint is eventSample with the admitted row handed back too: the
// event heatmap's point and the list read (GetMapHeatmapEvents) share this
// one rule, so a listed row is exactly one the raster deposits. ok=false
// returns a zero row.
func admitEventPoint(mr store.MatchEventRow, kind string, f HeatmapFilter,
	sideAt func(matchID int64, steamID string, round int) string) (row models.EventRow, x, y float64, ok bool) {
	p, ok := eventHeatPoint(mr, kind)
	if !ok || !p.admit(f, sideAt) {
		return models.EventRow{}, 0, 0, false
	}
	return mr.Row, p.X, p.Y, true
}

// eventHeatPoint is the population of an event heatmap kind: the point one row
// plots, before any filter, or ok=false when the row is not part of the kind.
// A grenade kind keeps only rows whose weapon normalizes to its utility kind
// (models.UtilityWeaponKind, the canonical Molotov ≡ Incendiary projection). The
// subject is the party the filters read: the attacker for kills and for the
// grenade kinds (both flavors filter on the thrower), the victim for deaths and
// damage. A kill plots the attacker's position and falls back to the victim's
// when the attacker position is NULL; every other row plots its pos_*, and a
// NULL pos_* drops the row. The z is that same position's z.
func eventHeatPoint(mr store.MatchEventRow, kind string) (heatPoint, bool) {
	_, utilKind := eventHeatmapKind(kind)
	e := mr.Row
	if utilKind != "" && models.UtilityWeaponKind(e.Weapon) != utilKind {
		return heatPoint{}, false
	}
	party := e.Victim
	if kind == "kills" || utilKind != "" {
		party = e.Attacker
	}
	px, py, pz := e.PosX, e.PosY, e.PosZ
	if kind == "kills" && e.AttackerPosX != nil && e.AttackerPosY != nil {
		px, py, pz = e.AttackerPosX, e.AttackerPosY, e.AttackerPosZ
	}
	if px == nil || py == nil {
		return heatPoint{}, false
	}
	p := heatPoint{X: *px, Y: *py, Weight: 1, MatchID: mr.MatchID, Round: e.Round, Subject: party}
	if pz != nil {
		p.Z, p.HasZ = *pz, true
	}
	return p, true
}

// rasterEventStream rasters one or more event heatmap kinds over a streamed
// match set, one grid per kind in kinds order (rasterPoints over
// eventHeatStream). A kind with no admitted point yields the empty grid, not
// an error.
func rasterEventStream(stream eventRowStream, kinds []string, f HeatmapFilter,
	sideAt func(matchID int64, steamID string, round int) string) ([]HeatmapGrid, error) {
	return rasterPoints(eventHeatStream(stream, kinds), kinds, f, sideAt)
}

// emptyHeatGrid is the grid of a kind with no plotted point: the bounds are
// zero, the cells are all zero, and the pad is the kernel reach as usual.
func emptyHeatGrid(kind string) HeatmapGrid {
	return HeatmapGrid{Kind: kind, W: heatmapGridSide, H: heatmapGridSide,
		Pad: heatmapPad, Cells: make([]float64, heatmapGridSide*heatmapGridSide)}
}

// validHeatmapKind rejects a kind no match-set heatmap rasters: presence, comms,
// the event kinds, the signed kd combine, and the per-grenade kinds.
func validHeatmapKind(kind string) error {
	switch kind {
	case "presence", heatmapKindComms, "kills", "deaths", "damage", "kd":
		return nil
	}
	if _, ok := grenadeHeatmapKinds[kind]; !ok {
		return fmt.Errorf("unknown heatmap type %q", kind)
	}
	return nil
}

// matchSetHeatmap rasters one heatmap kind over a set of matches into ONE
// shared raster — the pooled core of the career heatmap (the matches a profile
// scope selects) and the map heatmap (every ready match on a map). Presence
// pools every match's sidecar on the shared raster (presenceRaster; a match
// with no sidecar contributes nothing). Events stream the match set's rows in
// batches (rasterEventStream); the store filter's player is f.SteamID, the same
// selector the admit rule applies. A team filter resolves each row's side in
// its own match, since round numbers repeat across matches. kd is the signed
// combine of the kills and deaths rasters. An empty match set is the empty grid.
func matchSetHeatmap(st *store.Store, matchIDs []int64, kind string, f HeatmapFilter) (HeatmapGrid, error) {
	if err := validHeatmapKind(kind); err != nil {
		return HeatmapGrid{}, err
	}
	if kind == heatmapKindComms {
		// A match whose voice is not present has no talk to plot (its status says
		// why, on the match view); it adds nothing to the pool and is not loaded.
		srcs := make([]presenceSource, 0, len(matchIDs))
		for _, id := range matchIDs {
			v, err := st.MatchVoice(id)
			if err != nil {
				return HeatmapGrid{}, err
			}
			if v.Status != models.VoicePresent {
				continue
			}
			src, err := presenceSourceFor(st, id)
			if err != nil {
				return HeatmapGrid{}, err
			}
			srcs = append(srcs, src)
		}
		return sidecarRaster(commsKind(nil), srcs, f, nil, true)
	}
	if kind == "presence" {
		srcs := make([]presenceSource, 0, len(matchIDs))
		for _, id := range matchIDs {
			src, err := presenceSourceFor(st, id)
			if err != nil {
				return HeatmapGrid{}, err
			}
			srcs = append(srcs, src)
		}
		return presenceRaster(srcs, f, nil, true)
	}
	// A grenade kind plots the GrenadeLinks and Utility rows: a match whose stamps are not
	// current under the live fingerprints is excluded whole, exactly as heatEventList excludes
	// it, so the raster and the event list agree about which matches are behind.
	if _, _, ok := grenadeUtilKind(kind); ok {
		var err error
		if matchIDs, err = heatGrenadeCurrent(st, matchIDs); err != nil {
			return HeatmapGrid{}, err
		}
	}
	sides := map[int64]map[int]map[string]string{}
	if f.Team != "" {
		for _, id := range matchIDs {
			exact, err := st.GetRoundPlayerSides(id)
			if err != nil {
				return HeatmapGrid{}, err
			}
			sides[id] = exact
		}
	}
	sideAt := func(matchID int64, steamID string, round int) string { return sides[matchID][round][steamID] }

	kinds := []string{kind}
	eventKind, _ := eventHeatmapKind(kind)
	if kind == "kd" {
		// kd reads the kill events once; both halves rasterize from those rows.
		kinds = []string{"kills", "deaths"}
		eventKind, _ = eventHeatmapKind("kills")
	}
	stream := func(visit func([]store.MatchEventRow) error) error {
		return st.ForEachEventsForMatches(models.EventFilter{Kind: eventKind, SteamID: f.SteamID}, matchIDs, visit)
	}
	grids, err := rasterEventStream(stream, kinds, f, sideAt)
	if err != nil {
		return HeatmapGrid{}, err
	}
	if kind == "kd" {
		return combineSignedHeatmaps(grids[0], grids[1]), nil
	}
	return grids[0], nil
}
