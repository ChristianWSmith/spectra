package mappack

// `cs2find marchzones --zoneprov` — the click-to-provenance dump (owner
// ruling, 2026-12-07): one zoneprov_<map>.json beside the zone files
// carrying, per generated region, EVERY assumption that made it exist, so
// the owner can find the faulty assumptions still carried by the march:
//
//   - the region's id (elevzone.ContentID — the same name zones_*.json
//     and the eval tables speak), geometry, band and thresholds;
//   - its ClusterRadius merge group (the input boxes the stage-4c
//     clustering fused into it) and its extent-share state (0.25 rule);
//   - for each covered cell: the raw stage-1 surface stack (z, face
//     normal / floor angle vs WalkableNormalZ, hull-vs-mesh provenance,
//     still-counted flag, stage-2 clearance probe [z+18, z+54]
//     standability), the level-cluster membership (which surfaces chained
//     at DefaultGap — the island), and per pair the full justification:
//     same-band check, midpoint reference_z / above / below derivation
//     with Headroom and ZQuantum, mask keep at alpha 128;
//   - the REACH CHAIN of every island a covered cell's level belongs to:
//     its seed origin (cell-bottom or ladder-touch) and the jump path
//     back to it — each edge's d / rise against the 250/65 envelope.
//
// The dump's header prints every assumption's CURRENT VALUE (the
// constants below are read from elevzone at build time, never copied), so
// the breakdown is self-contained. Report-only: nothing here feeds the
// zone march itself.

import (
	"math"

	"github.com/ChristianWSmith/spectra/internal/elevzone"
)

// provAssumptions is the dump header — every constant the pipeline
// judged with, read from the one canonical home of each value.
type provAssumptions struct {
	WalkableNormalZ    float64    `json:"walkable_normal_z"` // floor-angle cosine floor (0.7 ≈ 45.6°)
	DefaultGap         int        `json:"default_gap"`       // level-chaining gap (65)
	Headroom           float64    `json:"headroom"`          // threshold headroom (8)
	ZQuantum           float64    `json:"z_quantum"`         // threshold quantization (1)
	MaskAlphaThreshold int        `json:"mask_alpha_threshold"`
	ClusterRadius      float64    `json:"cluster_radius"`   // stage-4c merge radius (32)
	ExtentShareMax     float64    `json:"extent_share_max"` // extent-span rule (0.25)
	JumpDist           float64    `json:"jump_dist"`        // long-jump horizontal bound (250)
	JumpRise           float64    `json:"jump_rise"`        // stationary crouch-jump rise (65)
	NormalJumpRise     float64    `json:"normal_jump_rise"` // moving-jump rise (56)
	StepHeight         float64    `json:"step_height"`      // clearance probe floor offset (18)
	CrouchHeight       float64    `json:"crouch_height"`    // clearance probe ceiling (54)
	PlayerWidth        float64    `json:"player_width"`     // hull width (32)
	CellSize           float64    `json:"cell_size"`        // lattice (16)
	SeedModel          string     `json:"seed_model"`       // the cull's seeding rule, verbatim
	Gap                int        `json:"gap"`              // the evaluated gap of this dump
	KeptCells          int        `json:"kept_cells"`       // mask-kept footprint (extent base)
	LadderSpans        int        `json:"ladder_spans"`     // render-material spans fed to the cull
	Bands              []provBand `json:"bands"`
	ZHistBounds        []float64  `json:"zhist_bounds,omitempty"` // the z-hist partition (nil = off)
}

type provBand struct {
	Name string  `json:"name"`
	ZMin float64 `json:"z_min"`
	ZMax float64 `json:"z_max"`
}

// provRadar carries the world→pixel transform so the offline viewer can
// draw the rectangles over the embedded radar without re-deriving it.
type provRadar struct {
	Path   string  `json:"path"`
	PosX   float64 `json:"pos_x"`
	PosY   float64 `json:"pos_y"`
	Scale  float64 `json:"scale"`
	Width  int     `json:"width"` // logical radar raster (the transform's)
	Height int     `json:"height"`
}

// provRegion is one generated zone with its full justification.
type provRegion struct {
	ID         string  `json:"id"`
	X          float64 `json:"x"`
	Y          float64 `json:"y"`
	W          float64 `json:"w"`
	H          float64 `json:"h"`
	Band       int     `json:"band"`
	ReferenceZ float64 `json:"reference_z"`
	Above      float64 `json:"above"`
	Below      float64 `json:"below"`
	ZMin       float64 `json:"z_min"`
	ZMax       float64 `json:"z_max"`
	// ExtentShare is the region's area over the mask-kept footprint
	// (the 0.25 extent rule's input) — every dumped region passed it.
	ExtentShare float64              `json:"extent_share"`
	Merge       provMerge            `json:"merge"`
	Cells       []provCell           `json:"cells"`
	Pairs       []provPairJust       `json:"pairs"`                  // the distinct signatures its cells flagged
	Hand        []map[string]float64 `json:"hand_overlap,omitempty"` // hand boxes this region's rect hits
}

// provMerge is the ClusterRadius merge group: the input boxes the
// clustering fused (a group of one = the box verbatim).
type provMerge struct {
	Radius  float64      `json:"radius"`
	Members []provMember `json:"members"`
}

type provMember struct {
	ID         string  `json:"id"`
	X          float64 `json:"x"`
	Y          float64 `json:"y"`
	W          float64 `json:"w"`
	H          float64 `json:"h"`
	ReferenceZ float64 `json:"reference_z"`
	Above      float64 `json:"above"`
	Below      float64 `json:"below"`
	ZMin       float64 `json:"z_min"`
	ZMax       float64 `json:"z_max"`
}

// provPairJust is ONE pair signature's full derivation — the "why should
// this pair exist" record: the two quantized levels, the same-band check,
// and every threshold recomputed from them with the current Headroom /
// ZQuantum so the owner can verify each step by hand.
type provPairJust struct {
	Lo         float64 `json:"lo"` // lower quantized level
	Hi         float64 `json:"hi"` // upper quantized level
	SameBand   bool    `json:"same_band"`
	BandLo     int     `json:"band_lo"`
	BandHi     int     `json:"band_hi"`
	ReferenceZ float64 `json:"reference_z"` // (lo+hi)/2
	Above      float64 `json:"above"`       // (hi-lo)/2 − Headroom
	Below      float64 `json:"below"`
	ZMin       float64 `json:"z_min"` // lo − Headroom
	ZMax       float64 `json:"z_max"` // hi + Headroom
	ZQuantum   float64 `json:"z_quantum"`
	Headroom   float64 `json:"headroom"`
	Cells      int     `json:"cells"` // covered cells flagging this pair
}

// provCell is one covered cell's raw evidence.
type provCell struct {
	GX int     `json:"gx"`
	GY int     `json:"gy"`
	X  float64 `json:"x"` // cell centre, world units
	Y  float64 `json:"y"`
	// Mask is the radar-alpha keep at this cell's centre (threshold 128).
	Mask provMask `json:"mask"`
	// Surfaces is the raw stage-1 stack (z descending), with floor
	// angle, hull-vs-mesh provenance, counted flag and standability.
	Surfaces []provSurface `json:"surfaces"`
	// Clusters are the cell's level clusters at DefaultGap — the islands
	// — each with its member surfaces and its REACH CHAIN.
	Clusters []provCluster `json:"clusters"`
	// Pairs are the same-band pair signatures this cell contributed.
	Pairs [][2]float64 `json:"pairs"`
}

type provMask struct {
	Kept   bool `json:"kept"`
	Alpha  int  `json:"alpha"` // −1 = outside the radar extent
	Thresh int  `json:"threshold"`
}

type provSurface struct {
	Z         float64 `json:"z"`
	NormalZ   float64 `json:"normal_z"`  // face normal z (floor-angle cosine)
	AngleDeg  float64 `json:"angle_deg"` // degrees from horizontal
	Walkable  bool    `json:"walkable"`  // normal_z ≥ WalkableNormalZ
	Hull      bool    `json:"hull"`      // brush clip face vs mesh triangle
	Counted   bool    `json:"counted"`   // still in the cull's counted set
	Standable bool    `json:"standable"` // stage-2 probe [z+18, z+54] clear
}

// provCluster is one level island of the cell: which surfaces chained at
// DefaultGap, and HOW THE ISLAND JUSTIFIED ITSELF — its seed origin and
// the jump path back to that seed.
type provCluster struct {
	Z      float64 `json:"z"`      // quantized mean (the threshold z)
	Island int     `json:"island"` // index into the dump's islands table (−1 = no match) —
	// the island record carries the member surfaces, seed origin and
	// parent edge (no duplication between the two tables)
}

// zoneProvDump is zoneprov_<map>.json.
type zoneProvDump struct {
	Map         string          `json:"map"`
	CellSize    float64         `json:"cell_size"`
	Assumptions provAssumptions `json:"assumptions"`
	Radar       *provRadar      `json:"radar,omitempty"`
	Hand        []packRegion    `json:"hand,omitempty"` // the reference boxes (z extents)
	// Islands is the cull's per-island provenance (one record per judged
	// island): seed origin, parent, and the parent edge's d/rise/env
	// against the 250/65 envelope. Cells reference it by index; the
	// viewer walks Parent seed-ward to print the reach chain — the chain
	// stored ONCE, not once per covered cell.
	Islands []elevzone.IslandProv `json:"islands"`
	Regions []provRegion          `json:"regions"`
}

// buildZoneProv assembles the dump for one map. cells are stage 4's
// flagged cells at the evaluated gap; regions the FINAL regions (IDs
// already stamped); groups[i] the traced merge group of regions[i]
// (input box indices); inputs the pre-clustering boxes; mask may be nil
// (no radar — every cell reports kept=true, alpha=−1).
func buildZoneProv(name string, gap int, kept int, bands []elevzone.Band, bandRep zonesBandReport,
	zhist elevzone.ZHistStats, zhistOn bool, ladders []elevzone.LadderSpan,
	analysis *elevzone.Analysis, cells []elevzone.AmbCell,
	regions []elevzone.Region, groups [][]int, inputs []elevzone.Region,
	mask *marchMask, hand []packRegion, trace []elevzone.IslandProv) *zoneProvDump {

	d := &zoneProvDump{
		Map:      name,
		CellSize: elevzone.CellSize,
		Assumptions: provAssumptions{
			WalkableNormalZ:    elevzone.WalkableNormalZ,
			DefaultGap:         elevzone.DefaultGap,
			Headroom:           elevzone.Headroom,
			ZQuantum:           elevzone.ZQuantum,
			MaskAlphaThreshold: marchPlayableAlpha,
			ClusterRadius:      elevzone.ClusterRadius,
			ExtentShareMax:     marchExtentShareMax,
			JumpDist:           elevzone.JumpDist,
			JumpRise:           elevzone.JumpRise,
			NormalJumpRise:     elevzone.NormalJumpRise,
			StepHeight:         elevzone.StepHeight,
			CrouchHeight:       elevzone.CrouchHeight,
			PlayerWidth:        elevzone.PlayerWidth,
			CellSize:           elevzone.CellSize,
			SeedModel:          "cell-bottom per band + unconditional ladder-touch",
			Gap:                gap,
			KeptCells:          kept,
			LadderSpans:        len(ladders),
			ZHistBounds:        nil,
		},
		Hand: hand, Islands: trace,
	}
	for _, b := range bandRep.Bands {
		d.Assumptions.Bands = append(d.Assumptions.Bands, provBand(b))
	}
	if zhistOn {
		d.Assumptions.ZHistBounds = zhist.Bounds
	}
	if mask != nil && mask.scale != 0 {
		d.Radar = &provRadar{
			Path: mask.path, PosX: mask.posx, PosY: mask.posy, Scale: mask.scale,
			Width: mask.lw, Height: mask.lh,
		}
	}

	// Island trace lookup: (cell, quantized z) → island index.
	byKey := make(map[provIKey]int, len(trace))
	for i := range trace {
		byKey[provIKey{trace[i].GX, trace[i].GY, math.Float64bits(trace[i].Z)}] = i
	}

	// Covered cells per region: centre inside the rect AND the cell's
	// pair span (levels ± Headroom) intersects the region's z-scope.
	// Documented in the dump so the membership rule is auditable too.
	floor := float64(elevzone.CellSize)
	for ri := range regions {
		r := &regions[ri]
		zLo, zHi := r.ZScope()
		pr := provRegion{
			ID: r.ID, X: r.X, Y: r.Y, W: r.W, H: r.H,
			Band:       elevzone.BandIndexFor(r.ReferenceZ, bands),
			ReferenceZ: r.ReferenceZ, Above: r.Above, Below: r.Below,
			ZMin: zLo, ZMax: zHi,
			ExtentShare: r.W * r.H / (float64(kept) * floor * floor),
		}
		// Merge group (the stage-4c inputs).
		pr.Merge.Radius = elevzone.ClusterRadius
		if ri < len(groups) {
			for _, mi := range groups[ri] {
				if mi >= len(inputs) {
					continue
				}
				m := &inputs[mi]
				mLo, mHi := m.ZScope()
				pr.Merge.Members = append(pr.Merge.Members, provMember{
					ID: m.ID, X: m.X, Y: m.Y, W: m.W, H: m.H,
					ReferenceZ: m.ReferenceZ, Above: m.Above, Below: m.Below,
					ZMin: mLo, ZMax: mHi,
				})
			}
		}
		// Hand overlap (XY) — the FP analysis reads it straight from here.
		for _, h := range hand {
			if h.X < r.X+r.W && r.X < h.X+h.W && h.Y < r.Y+r.H && r.Y < h.Y+h.H {
				pr.Hand = append(pr.Hand, map[string]float64{
					"x": h.X, "y": h.Y, "w": h.W, "h": h.H,
				})
			}
		}
		// Covered cells + their pairs.
		pairCells := map[[2]float64]int{}
		var pairSeen [][2]float64
		for ci := range cells {
			c := &cells[ci]
			cx := (float64(c.GX) + 0.5) * floor
			cy := (float64(c.GY) + 0.5) * floor
			if cx < r.X || cx >= r.X+r.W || cy < r.Y || cy >= r.Y+r.H {
				continue
			}
			// z-overlap: any pair's [lo−Headroom, hi+Headroom] hits the scope.
			hit := false
			for _, p := range c.Pairs {
				lo, hi := float64(p[0]), float64(p[1])
				if lo-elevzone.Headroom < pr.ZMax && hi+elevzone.Headroom > pr.ZMin {
					hit = true
					break
				}
			}
			if !hit {
				continue
			}
			pr.Cells = append(pr.Cells, buildProvCell(c, analysis, mask, byKey, trace))
			for _, p := range c.Pairs {
				k := [2]float64{float64(p[0]), float64(p[1])}
				if _, ok := pairCells[k]; !ok {
					pairCells[k] = 0
					pairSeen = append(pairSeen, k)
				}
				pairCells[k]++
			}
		}
		for _, k := range pairSeen {
			lo, hi := k[0], k[1]
			blo, bhi := elevzone.BandIndexFor(lo, bands), elevzone.BandIndexFor(hi, bands)
			pr.Pairs = append(pr.Pairs, provPairJust{
				Lo: lo, Hi: hi, SameBand: blo == bhi, BandLo: blo, BandHi: bhi,
				ReferenceZ: (lo + hi) / 2,
				Above:      (hi-lo)/2 - elevzone.Headroom,
				Below:      (hi-lo)/2 - elevzone.Headroom,
				ZMin:       lo - elevzone.Headroom, ZMax: hi + elevzone.Headroom,
				ZQuantum: elevzone.ZQuantum, Headroom: elevzone.Headroom,
				Cells: pairCells[k],
			})
		}
		d.Regions = append(d.Regions, pr)
	}
	return d
}

// buildProvCell assembles one covered cell's evidence.
func buildProvCell(c *elevzone.AmbCell, analysis *elevzone.Analysis, mask *marchMask,
	byKey map[provIKey]int, trace []elevzone.IslandProv) provCell {

	x := (float64(c.GX) + 0.5) * elevzone.CellSize
	y := (float64(c.GY) + 0.5) * elevzone.CellSize
	cell := provCell{GX: c.GX, GY: c.GY, X: x, Y: y,
		Mask: provMask{Kept: true, Alpha: -1, Thresh: marchPlayableAlpha}}
	if mask != nil {
		if a, ok := mask.alphaAt(x, y); ok {
			cell.Mask.Alpha = a
			cell.Mask.Kept = a >= marchPlayableAlpha
		}
	}
	if stack, ok := analysis.DiagCellSurfacesInfo(c.GX, c.GY); ok {
		for _, s := range stack {
			cell.Surfaces = append(cell.Surfaces, provSurface{
				Z: s.Z, NormalZ: s.NZ, AngleDeg: s.Angle, Walkable: s.Walk,
				Hull: s.Hull, Counted: s.Counted,
				Standable: analysis.DiagStandable(x, y, s.Z),
			})
		}
	}
	if clusters, ok := analysis.DiagCellClusters(c.GX, c.GY); ok {
		for _, cl := range clusters {
			pc := provCluster{Z: cl.Z, Island: -1}
			if idx, found := byKey[provIKey{int32(c.GX), int32(c.GY), math.Float64bits(cl.Z)}]; found {
				pc.Island = idx
			}
			cell.Clusters = append(cell.Clusters, pc)
		}
	}
	for _, p := range c.Pairs {
		cell.Pairs = append(cell.Pairs, [2]float64{float64(p[0]), float64(p[1])})
	}
	return cell
}

// provIKey indexes the island trace by (cell, quantized z) — the trace
// and DiagCellClusters quantize the same member mean, so the keys match.
type provIKey struct {
	gx, gy int32
	z      uint64
}
