// Package navmesh reads Counter-Strike 2 navigation meshes — the shipped
// `maps/<map>.nav` bot-pathfinding files (CS2.md "CS2 navigation meshes
// ship in the map VPKs"): the game's own walkable-area polygons with their
// edge connections, ladder table and generation parameters.
//
// The format is Source 2's nav format v36 (magic 0xFEEDFACE, navgen 13 on
// every map in the current install). ValveResourceFormat's
// ValveResourceFormat/NavMesh/* (MIT) is the reference parser this package
// follows field-for-field; the inline Binary-KV3 documents are decoded by
// the repo's own VRF-derived decoder (source2.Decode, kv3.go) — this
// package only computes where each inline document ends (kv3doc.go).
//
// ADOPTION RULING (owner, 2026-12-05 — "FULL ADOPT"): nav meshes are a
// production input to the elevation-zone pipeline (internal/elevzone's
// AnalyzeNav). This package is therefore the strict, fail-soft reader:
// anything it cannot read EXACTLY returns a typed error wrapping
// ErrUnsupported, and callers fall back to the geometric pipeline — never a
// crash, never a silently misread mesh.
//
// The reader is intentionally complete-but-dumb: no graph solving here
// (elevzone owns reachability), no coordinate transforms (files are in the
// map's world frame — callers verify the frame, CheckFrame below).
package navmesh

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"

	"github.com/ChristianWSmith/spectra/internal/source2"
)

// Format gates. Exactly one file version and one generation version are
// accepted — the versions every shipped map in the current install carries
// (CS2.md: "version 36 / navgen 13 on all 10 competitive maps probed").
// Any other version is a NEW format we have not verified: refuse it and let
// the caller fall back to the geometric pipeline.
const (
	Magic           = 0xFEEDFACE
	AcceptedVersion = 36
	AcceptedNavGen  = 13
)

// ErrUnsupported wraps every refusal that means "not the format we know"
// (wrong magic, out-of-gate version, unsupported inline-KV3 variant).
// Callers test errors.Is(err, ErrUnsupported) to decide on fallback.
var ErrUnsupported = errors.New("navmesh: unsupported nav format")

// UnsupportedError is the typed refusal: it carries what was found so a
// caller can report it instead of silently degrading.
type UnsupportedError struct {
	Reason  string // machine-ish one-liner ("file version 35", …)
	Version uint32 // file version, when known
	NavGen  uint32 // generation version, when known (>0)
}

func (e *UnsupportedError) Error() string {
	return "navmesh: unsupported: " + e.Reason
}

func (e *UnsupportedError) Unwrap() error { return ErrUnsupported }

func unsupported(reason string) error {
	return &UnsupportedError{Reason: reason}
}

// NavAttributeFlags (VRF): the per-area int64 bitset stored verbatim on
// Area.Flags (the named bits for versions ≥ 35 are documented in CS2.md's
// nav entry). No code names a bit — the value is always preserved as
// read.

// Vec3 is a world-space position (Hammer units, z vertical).
type Vec3 struct {
	X, Y, Z float32
}

// Connection is one directed edge of an area's border: the neighbour area
// reached across one polygon side, and the side's edge id (per-corner lists
// in the file — see Area.Connections).
type Connection struct {
	Area uint32
	Edge uint32
}

// HidingSpot is a bot analysis point (CS2 stores the bulk in CustomData;
// inline spots exist too).
type HidingSpot struct {
	ID    uint32
	Pos   Vec3
	Flags uint8
}

// Area is one walkable polygon: its footprint corners (x, y, z per corner),
// border connections, and ladder references.
type Area struct {
	ID    uint32
	Flags int64
	Hull  uint8
	// Corners is the area's polygon (3–4 vertices in shipped meshes),
	// referenced from the shared corner table (v≥31).
	Corners []Vec3
	// Connections holds one list per polygon side (len == len(Corners)):
	// the neighbour areas reachable across that side, with the side's edge
	// id. Directed exactly as the file stores it.
	Connections [][]Connection
	HidingSpots []HidingSpot
	// LaddersAbove / LaddersBelow are ladder ids (see Ladder) touching
	// this area from above / below.
	LaddersAbove []uint32
	LaddersBelow []uint32
}

// Ladder is one climbable ladder: world endpoints plus the areas it
// connects — the explicit vertical wiring the geometric pipeline lacks.
type Ladder struct {
	ID     uint32
	Width  float32
	Top    Vec3
	Bottom Vec3
	Length float32
	// Direction is the nav direction enum (0..3), stored raw.
	Direction uint32
	// The seven connected areas: top forward/left/right/behind, bottom,
	// bottom left/right (bottom left/right since v33; 0 = none).
	TopForward, TopLeft, TopRight, TopBehind uint32
	BottomArea, BottomLeft, BottomRight      uint32
}

// TopAreas returns the non-zero top-side area ids of the ladder.
func (l *Ladder) TopAreas() []uint32 {
	out := make([]uint32, 0, 4)
	for _, id := range []uint32{l.TopForward, l.TopLeft, l.TopRight, l.TopBehind} {
		if id != 0 {
			out = append(out, id)
		}
	}
	return out
}

// HullParams is one generation agent's bounds (NavMeshGenerationHullParams
// in VRF): the ruler the nav generator built edges with — radius, height,
// climb, slope, and the three jump distances.
type HullParams struct {
	Enabled          bool
	Radius, Height   float32
	ShortHeightOn    bool
	ShortHeight      float32
	CrawlHeightOn    bool
	CrawlHeight      float32
	MaxClimb         float32
	MaxSlope         int32
	MaxJumpDown      float32
	MaxJumpHorizBase float32
	MaxJumpUp        float32
	BorderErosion    int32
}

// GenerationParams is the file's nav generation parameter block.
type GenerationParams struct {
	NavGenVersion          int32
	UseProjectDefaults     bool
	TileSize               float32
	CellSize               float32
	CellHeight             float32
	MinRegionSize          int32
	MergedRegionSize       int32
	MeshSampleDist         float32
	MaxSampleError         float32
	MaxEdgeLength          int32
	MaxEdgeError           float32
	VertsPerPoly           int32
	SmallAreaOnEdge        float32
	HullPresetName         string
	HullDefsFile           string
	Hulls                  []HullParams
	GravityFollowsRotation bool
}

// Bounds is the union AABB over every area corner (world frame).
type Bounds struct {
	Min, Max Vec3
}

// File is one parsed nav mesh.
type File struct {
	Version    uint32
	SubVersion uint32
	Analyzed   bool
	PlaceNames []string
	Unnamed    bool

	Areas    []Area
	AreaByID map[uint32]int
	Ladders  []Ladder

	// Generation is the parameter block (NavGenVersion gates the hull
	// layout); Bounds is the area-corner union AABB.
	Generation GenerationParams
	Bounds     Bounds

	// The four inline Binary-KV3 documents, in file order. All are small
	// config tables (v36): movable-mesh settings, game data, extra hull
	// params, and CS2's bot analysis (custom data, last — the hiding-spot
	// bulk). Decoded with source2.Decode; may be nil only for CustomData
	// when SubVersion == 0.
	MovableMeshSettings *source2.KV3
	GameData            *source2.KV3
	ExtraGeneration     *source2.KV3
	CustomData          *source2.KV3
}

// Parse reads one .nav file's bytes. It returns an error wrapping
// ErrUnsupported for anything that is not exactly the gated format
// (v36 / navgen 13 / binary-KV3 v5), and a plain error for corrupt
// structure inside that format.
func Parse(data []byte) (*File, error) {
	r := &reader{b: data}
	f := &File{AreaByID: map[uint32]int{}}

	magic, err := r.u32()
	if err != nil {
		return nil, fmt.Errorf("navmesh: header: %w", err)
	}
	if magic != Magic {
		return nil, unsupported(fmt.Sprintf("magic %#x (want %#x)", magic, Magic))
	}
	if f.Version, err = r.u32(); err != nil {
		return nil, fmt.Errorf("navmesh: header: %w", err)
	}
	if f.Version != AcceptedVersion {
		return nil, &UnsupportedError{
			Reason:  fmt.Sprintf("file version %d (accepted: %d)", f.Version, AcceptedVersion),
			Version: f.Version,
		}
	}
	if f.SubVersion, err = r.u32(); err != nil {
		return nil, fmt.Errorf("navmesh: header: %w", err)
	}
	b, err := r.u8()
	if err != nil {
		return nil, fmt.Errorf("navmesh: header: %w", err)
	}
	f.Analyzed = b != 0

	// Place directory.
	placeCount, err := r.u16()
	if err != nil {
		return nil, fmt.Errorf("navmesh: places: %w", err)
	}
	for i := 0; i < int(placeCount); i++ {
		ln, err := r.u16()
		if err != nil {
			return nil, fmt.Errorf("navmesh: places: %w", err)
		}
		s, err := r.bytes(int(ln))
		if err != nil {
			return nil, fmt.Errorf("navmesh: places: %w", err)
		}
		f.PlaceNames = append(f.PlaceNames, trimNUL(s))
	}
	if b, err = r.u8(); err != nil {
		return nil, fmt.Errorf("navmesh: places: %w", err)
	}
	f.Unnamed = b != 0

	// v36: inline KV3 movable-mesh settings.
	if f.MovableMeshSettings, err = r.kv3("movable mesh settings"); err != nil {
		return nil, err
	}

	// Shared corner table + polygons (v≥31).
	if f.Version < 31 {
		return nil, unsupported(fmt.Sprintf("file version %d has no polygon table", f.Version))
	}
	cornerCount, err := r.u32()
	if err != nil {
		return nil, fmt.Errorf("navmesh: polygons: %w", err)
	}
	if cornerCount > uint32(len(data)) { // degenerate sanity: ≥4 bytes per corner
		return nil, fmt.Errorf("navmesh: polygons: implausible corner count %d", cornerCount)
	}
	corners := make([]Vec3, cornerCount)
	for i := range corners {
		c, err := r.vec3()
		if err != nil {
			return nil, fmt.Errorf("navmesh: polygons: corner %d: %w", i, err)
		}
		corners[i] = c
	}
	polyCount, err := r.u32()
	if err != nil {
		return nil, fmt.Errorf("navmesh: polygons: %w", err)
	}
	if polyCount > uint32(len(data)) {
		return nil, fmt.Errorf("navmesh: polygons: implausible polygon count %d", polyCount)
	}
	polys := make([][]Vec3, polyCount)
	for i := range polys {
		nc, err := r.u8()
		if err != nil {
			return nil, fmt.Errorf("navmesh: polygons: poly %d: %w", i, err)
		}
		if nc == 0 {
			return nil, fmt.Errorf("navmesh: polygons: poly %d has no corners", i)
		}
		poly := make([]Vec3, 0, nc)
		for j := 0; j < int(nc); j++ {
			idx, err := r.u32()
			if err != nil {
				return nil, fmt.Errorf("navmesh: polygons: poly %d: %w", i, err)
			}
			if idx >= cornerCount {
				return nil, fmt.Errorf("navmesh: polygons: poly %d corner %d out of range", i, idx)
			}
			poly = append(poly, corners[idx])
		}
		if _, err := r.u32(); err != nil { // movableMeshId per polygon (v≥35)
			return nil, fmt.Errorf("navmesh: polygons: poly %d movable id: %w", i, err)
		}
		polys[i] = poly
	}
	// Corner gravity (v≥32): bit 0 says any corner carries a gravity
	// direction; we store none (areas are horizontal for the pipeline) but
	// must consume the block exactly.
	gflags, err := r.u32()
	if err != nil {
		return nil, fmt.Errorf("navmesh: corner gravity: %w", err)
	}
	if gflags&1 != 0 {
		gc, err := r.u32()
		if err != nil {
			return nil, fmt.Errorf("navmesh: corner gravity: %w", err)
		}
		if _, err := r.f32n(int(gc) * 3); err != nil {
			return nil, fmt.Errorf("navmesh: corner gravity: %w", err)
		}
	}

	// Movable meshes (v≥35): id + 3×4 matrix each.
	mc, err := r.u32()
	if err != nil {
		return nil, fmt.Errorf("navmesh: movable meshes: %w", err)
	}
	if mc > uint32(len(data)) {
		return nil, fmt.Errorf("navmesh: movable meshes: implausible count %d", mc)
	}
	for i := uint32(0); i < mc; i++ {
		if _, err := r.cstr(); err != nil {
			return nil, fmt.Errorf("navmesh: movable meshes: %d: %w", i, err)
		}
		if _, err := r.f32n(12); err != nil {
			return nil, fmt.Errorf("navmesh: movable meshes: %d matrix: %w", i, err)
		}
	}

	// v36: inline KV3 game data.
	if f.GameData, err = r.kv3("game data"); err != nil {
		return nil, err
	}

	// Areas.
	ac, err := r.u32()
	if err != nil {
		return nil, fmt.Errorf("navmesh: areas: %w", err)
	}
	if ac == 0 || ac > uint32(len(data)) {
		return nil, fmt.Errorf("navmesh: areas: implausible count %d", ac)
	}
	for i := uint32(0); i < ac; i++ {
		a := Area{}
		if a.ID, err = r.u32(); err != nil {
			return nil, fmt.Errorf("navmesh: areas: area %d: %w", i, err)
		}
		fl, err := r.u64()
		if err != nil {
			return nil, fmt.Errorf("navmesh: areas: area %d flags: %w", a.ID, err)
		}
		a.Flags = int64(fl)
		if a.Hull, err = r.u8(); err != nil {
			return nil, fmt.Errorf("navmesh: areas: area %d hull: %w", a.ID, err)
		}
		pi, err := r.u32()
		if err != nil {
			return nil, fmt.Errorf("navmesh: areas: area %d polygon: %w", a.ID, err)
		}
		if pi >= polyCount {
			return nil, fmt.Errorf("navmesh: areas: area %d polygon index %d out of range", a.ID, pi)
		}
		a.Corners = polys[pi]
		if _, err := r.f32(); err != nil { // unused (always 0)
			return nil, fmt.Errorf("navmesh: areas: area %d: %w", a.ID, err)
		}
		a.Connections = make([][]Connection, len(a.Corners))
		for e := range a.Connections {
			ec, err := r.u32()
			if err != nil {
				return nil, fmt.Errorf("navmesh: areas: area %d side %d: %w", a.ID, e, err)
			}
			if ec > uint32(len(data)) {
				return nil, fmt.Errorf("navmesh: areas: area %d side %d: implausible %d connections", a.ID, e, ec)
			}
			for j := uint32(0); j < ec; j++ {
				var c Connection
				if c.Area, err = r.u32(); err != nil {
					return nil, fmt.Errorf("navmesh: areas: area %d side %d: %w", a.ID, e, err)
				}
				if c.Edge, err = r.u32(); err != nil {
					return nil, fmt.Errorf("navmesh: areas: area %d side %d: %w", a.ID, e, err)
				}
				a.Connections[e] = append(a.Connections[e], c)
			}
		}
		hs, err := r.u8()
		if err != nil {
			return nil, fmt.Errorf("navmesh: areas: area %d hiding spots: %w", a.ID, err)
		}
		for j := 0; j < int(hs); j++ {
			var h HidingSpot
			if h.ID, err = r.u32(); err != nil {
				return nil, fmt.Errorf("navmesh: areas: area %d hiding spot: %w", a.ID, err)
			}
			if h.Pos, err = r.vec3(); err != nil {
				return nil, fmt.Errorf("navmesh: areas: area %d hiding spot: %w", a.ID, err)
			}
			if h.Flags, err = r.u8(); err != nil {
				return nil, fmt.Errorf("navmesh: areas: area %d hiding spot: %w", a.ID, err)
			}
			a.HidingSpots = append(a.HidingSpots, h)
		}
		enc, err := r.u32() // encounter paths — always 0 in shipped files
		if err != nil {
			return nil, fmt.Errorf("navmesh: areas: area %d encounters: %w", a.ID, err)
		}
		if enc != 0 {
			return nil, unsupported(fmt.Sprintf("area %d carries %d encounter paths", a.ID, enc))
		}
		readIDs := func(what string, dst *[]uint32) error {
			n, err := r.u32()
			if err != nil {
				return fmt.Errorf("navmesh: areas: area %d %s: %w", a.ID, what, err)
			}
			if n > uint32(len(data)) {
				return fmt.Errorf("navmesh: areas: area %d %s: implausible %d", a.ID, what, n)
			}
			for j := uint32(0); j < n; j++ {
				v, err := r.u32()
				if err != nil {
					return fmt.Errorf("navmesh: areas: area %d %s: %w", a.ID, what, err)
				}
				*dst = append(*dst, v)
			}
			return nil
		}
		if err := readIDs("ladders above", &a.LaddersAbove); err != nil {
			return nil, err
		}
		if err := readIDs("ladders below", &a.LaddersBelow); err != nil {
			return nil, err
		}
		if _, dup := f.AreaByID[a.ID]; dup {
			return nil, fmt.Errorf("navmesh: areas: duplicate area id %d", a.ID)
		}
		f.AreaByID[a.ID] = len(f.Areas)
		f.Areas = append(f.Areas, a)
	}

	// Ladders.
	lc, err := r.u32()
	if err != nil {
		return nil, fmt.Errorf("navmesh: ladders: %w", err)
	}
	if lc > uint32(len(data)) {
		return nil, fmt.Errorf("navmesh: ladders: implausible count %d", lc)
	}
	for i := uint32(0); i < lc; i++ {
		var l Ladder
		if l.ID, err = r.u32(); err != nil {
			return nil, fmt.Errorf("navmesh: ladders: ladder %d: %w", i, err)
		}
		if l.Width, err = r.f32(); err != nil {
			return nil, fmt.Errorf("navmesh: ladders: ladder %d: %w", l.ID, err)
		}
		if l.Top, err = r.vec3(); err != nil {
			return nil, fmt.Errorf("navmesh: ladders: ladder %d top: %w", l.ID, err)
		}
		if l.Bottom, err = r.vec3(); err != nil {
			return nil, fmt.Errorf("navmesh: ladders: ladder %d bottom: %w", l.ID, err)
		}
		if l.Length, err = r.f32(); err != nil {
			return nil, fmt.Errorf("navmesh: ladders: ladder %d: %w", l.ID, err)
		}
		if l.Direction, err = r.u32(); err != nil {
			return nil, fmt.Errorf("navmesh: ladders: ladder %d: %w", l.ID, err)
		}
		// Direct per-field stores: the ladder's area ids are written
		// straight onto the struct (the former &l.TopForward → []*uint32
		// indirection hid every one of these writes from static analysis,
		// which then saw no production writer for them).
		if l.TopForward, err = r.u32(); err != nil {
			return nil, fmt.Errorf("navmesh: ladders: ladder %d top forward: %w", l.ID, err)
		}
		if l.TopLeft, err = r.u32(); err != nil {
			return nil, fmt.Errorf("navmesh: ladders: ladder %d top left: %w", l.ID, err)
		}
		if l.TopRight, err = r.u32(); err != nil {
			return nil, fmt.Errorf("navmesh: ladders: ladder %d top right: %w", l.ID, err)
		}
		if l.TopBehind, err = r.u32(); err != nil {
			return nil, fmt.Errorf("navmesh: ladders: ladder %d top behind: %w", l.ID, err)
		}
		if l.BottomArea, err = r.u32(); err != nil {
			return nil, fmt.Errorf("navmesh: ladders: ladder %d bottom area: %w", l.ID, err)
		}
		if l.BottomLeft, err = r.u32(); err != nil {
			return nil, fmt.Errorf("navmesh: ladders: ladder %d bottom left: %w", l.ID, err)
		}
		if l.BottomRight, err = r.u32(); err != nil {
			return nil, fmt.Errorf("navmesh: ladders: ladder %d bottom right: %w", l.ID, err)
		}
		f.Ladders = append(f.Ladders, l)
	}

	// Transformed bounds (contents opaque — consumed exactly).
	tb, err := r.i32()
	if err != nil {
		return nil, fmt.Errorf("navmesh: transformed bounds: %w", err)
	}
	if tb < 0 || int64(tb) > int64(len(data)) {
		return nil, fmt.Errorf("navmesh: transformed bounds: implausible count %d", tb)
	}
	for i := int32(0); i < tb; i++ {
		if _, err := r.f32n(6); err != nil { // mins, maxs
			return nil, fmt.Errorf("navmesh: transformed bounds: %d: %w", i, err)
		}
		if _, err := r.f32n(12); err != nil { // 3×4 matrix
			return nil, fmt.Errorf("navmesh: transformed bounds: %d: %w", i, err)
		}
	}

	// Generation parameters (navgen ≥ 6 required by the hull layout).
	if f.Generation, err = readGeneration(r); err != nil {
		return nil, err
	}
	if f.Generation.NavGenVersion != AcceptedNavGen {
		return nil, &UnsupportedError{
			Reason: fmt.Sprintf("generation version %d (accepted: %d)",
				f.Generation.NavGenVersion, AcceptedNavGen),
			Version: f.Version,
			NavGen:  uint32(f.Generation.NavGenVersion),
		}
	}

	// v36: inline KV3 extra generation params (hull names / flow map).
	if f.ExtraGeneration, err = r.kv3("extra generation params"); err != nil {
		return nil, err
	}

	// Custom data (last): bot analysis. Only consumed so the whole-file
	// length check below is meaningful.
	if f.SubVersion > 0 {
		if f.CustomData, err = r.kv3("custom data"); err != nil {
			return nil, err
		}
	}
	if r.pos != len(data) {
		return nil, fmt.Errorf("navmesh: %d trailing/short bytes after last block (pos %d, size %d)",
			len(data)-r.pos, r.pos, len(data))
	}

	// Union bounds over area corners (accumulated in locals, then stored
	// as ONE whole-Bounds write: a direct store keeps the write visible
	// to static analysis, where the former per-component stores through
	// f.Bounds.Min.X = … recorded only the innermost field).
	lo, hi := Vec3{}, Vec3{}
	first := true
	for i := range f.Areas {
		for _, c := range f.Areas[i].Corners {
			if first {
				lo, hi = c, c
				first = false
				continue
			}
			lo.X = min(lo.X, c.X)
			lo.Y = min(lo.Y, c.Y)
			lo.Z = min(lo.Z, c.Z)
			hi.X = max(hi.X, c.X)
			hi.Y = max(hi.Y, c.Y)
			hi.Z = max(hi.Z, c.Z)
		}
	}
	f.Bounds = Bounds{Min: lo, Max: hi}
	return f, nil
}

// readGeneration reads the generation-params block and gates its version.
func readGeneration(r *reader) (GenerationParams, error) {
	var g GenerationParams
	var err error
	if g.NavGenVersion, err = r.i32(); err != nil {
		return g, fmt.Errorf("navmesh: generation: %w", err)
	}
	if g.NavGenVersion < 6 {
		return g, unsupported(fmt.Sprintf("generation version %d (minimum 6)", g.NavGenVersion))
	}
	var u uint32
	if u, err = r.u32(); err != nil {
		return g, fmt.Errorf("navmesh: generation: %w", err)
	}
	g.UseProjectDefaults = u != 0
	if g.TileSize, err = r.f32(); err != nil {
		return g, fmt.Errorf("navmesh: generation: %w", err)
	}
	if g.CellSize, err = r.f32(); err != nil {
		return g, fmt.Errorf("navmesh: generation: %w", err)
	}
	if g.CellHeight, err = r.f32(); err != nil {
		return g, fmt.Errorf("navmesh: generation: %w", err)
	}
	if g.MinRegionSize, err = r.i32(); err != nil {
		return g, fmt.Errorf("navmesh: generation: %w", err)
	}
	if g.MergedRegionSize, err = r.i32(); err != nil {
		return g, fmt.Errorf("navmesh: generation: %w", err)
	}
	if g.MeshSampleDist, err = r.f32(); err != nil {
		return g, fmt.Errorf("navmesh: generation: %w", err)
	}
	if g.MaxSampleError, err = r.f32(); err != nil {
		return g, fmt.Errorf("navmesh: generation: %w", err)
	}
	if g.MaxEdgeLength, err = r.i32(); err != nil {
		return g, fmt.Errorf("navmesh: generation: %w", err)
	}
	if g.MaxEdgeError, err = r.f32(); err != nil {
		return g, fmt.Errorf("navmesh: generation: %w", err)
	}
	if g.VertsPerPoly, err = r.i32(); err != nil {
		return g, fmt.Errorf("navmesh: generation: %w", err)
	}
	if g.NavGenVersion >= 7 {
		if g.SmallAreaOnEdge, err = r.f32(); err != nil {
			return g, fmt.Errorf("navmesh: generation: %w", err)
		}
	}
	if g.NavGenVersion >= 12 {
		if g.HullPresetName, err = r.cstr(); err != nil {
			return g, fmt.Errorf("navmesh: generation: %w", err)
		}
		if g.HullDefsFile, err = r.cstr(); err != nil {
			return g, fmt.Errorf("navmesh: generation: %w", err)
		}
	}
	hullCount, err := r.i32()
	if err != nil {
		return g, fmt.Errorf("navmesh: generation: %w", err)
	}
	if g.NavGenVersion < 12 {
		hullCount = 3 // count field predates v12 — three hulls are always written
	}
	if hullCount < 0 || hullCount > 64 {
		return g, fmt.Errorf("navmesh: generation: implausible hull count %d", hullCount)
	}
	for i := int32(0); i < hullCount; i++ {
		var h HullParams
		if g.NavGenVersion >= 9 {
			b, err := r.u8()
			if err != nil {
				return g, fmt.Errorf("navmesh: generation: hull %d: %w", i, err)
			}
			h.Enabled = b > 0
		}
		if h.Radius, err = r.f32(); err != nil {
			return g, fmt.Errorf("navmesh: generation: hull %d: %w", i, err)
		}
		if h.Height, err = r.f32(); err != nil {
			return g, fmt.Errorf("navmesh: generation: hull %d: %w", i, err)
		}
		if g.NavGenVersion >= 8 {
			b, err := r.u8()
			if err != nil {
				return g, fmt.Errorf("navmesh: generation: hull %d: %w", i, err)
			}
			h.ShortHeightOn = b > 0
			if h.ShortHeight, err = r.f32(); err != nil {
				return g, fmt.Errorf("navmesh: generation: hull %d: %w", i, err)
			}
		}
		if g.NavGenVersion >= 13 {
			b, err := r.u8()
			if err != nil {
				return g, fmt.Errorf("navmesh: generation: hull %d: %w", i, err)
			}
			h.CrawlHeightOn = b > 0
			if h.CrawlHeight, err = r.f32(); err != nil {
				return g, fmt.Errorf("navmesh: generation: hull %d: %w", i, err)
			}
		}
		if h.MaxClimb, err = r.f32(); err != nil {
			return g, fmt.Errorf("navmesh: generation: hull %d: %w", i, err)
		}
		if h.MaxSlope, err = r.i32(); err != nil {
			return g, fmt.Errorf("navmesh: generation: hull %d: %w", i, err)
		}
		if h.MaxJumpDown, err = r.f32(); err != nil {
			return g, fmt.Errorf("navmesh: generation: hull %d: %w", i, err)
		}
		if h.MaxJumpHorizBase, err = r.f32(); err != nil {
			return g, fmt.Errorf("navmesh: generation: hull %d: %w", i, err)
		}
		if h.MaxJumpUp, err = r.f32(); err != nil {
			return g, fmt.Errorf("navmesh: generation: hull %d: %w", i, err)
		}
		if g.NavGenVersion >= 11 {
			if h.BorderErosion, err = r.i32(); err != nil {
				return g, fmt.Errorf("navmesh: generation: hull %d: %w", i, err)
			}
		}
		g.Hulls = append(g.Hulls, h)
	}
	if g.NavGenVersion >= 10 {
		b, err := r.u8()
		if err != nil {
			return g, fmt.Errorf("navmesh: generation: %w", err)
		}
		g.GravityFollowsRotation = b > 0
	}
	return g, nil
}

// --- reader primitives -------------------------------------------------------

type reader struct {
	b   []byte
	pos int
}

func (r *reader) need(n int) error {
	if n < 0 || r.pos+n > len(r.b) {
		return fmt.Errorf("read of %d bytes at %d past end %d", n, r.pos, len(r.b))
	}
	return nil
}

func (r *reader) u8() (uint8, error) {
	if err := r.need(1); err != nil {
		return 0, err
	}
	v := r.b[r.pos]
	r.pos++
	return v, nil
}

func (r *reader) u16() (uint16, error) {
	if err := r.need(2); err != nil {
		return 0, err
	}
	v := binary.LittleEndian.Uint16(r.b[r.pos:])
	r.pos += 2
	return v, nil
}

func (r *reader) u32() (uint32, error) {
	if err := r.need(4); err != nil {
		return 0, err
	}
	v := binary.LittleEndian.Uint32(r.b[r.pos:])
	r.pos += 4
	return v, nil
}

func (r *reader) i32() (int32, error) {
	v, err := r.u32()
	return int32(v), err
}

func (r *reader) u64() (uint64, error) {
	if err := r.need(8); err != nil {
		return 0, err
	}
	v := binary.LittleEndian.Uint64(r.b[r.pos:])
	r.pos += 8
	return v, nil
}

func (r *reader) f32() (float32, error) {
	v, err := r.u32()
	return math.Float32frombits(v), err
}

func (r *reader) f32n(n int) ([]float32, error) {
	if err := r.need(4 * n); err != nil {
		return nil, err
	}
	out := make([]float32, 0, n)
	for i := 0; i < n; i++ {
		v, err := r.f32()
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

func (r *reader) vec3() (Vec3, error) {
	var v Vec3
	var err error
	if v.X, err = r.f32(); err != nil {
		return v, err
	}
	if v.Y, err = r.f32(); err != nil {
		return v, err
	}
	if v.Z, err = r.f32(); err != nil {
		return v, err
	}
	return v, nil
}

func (r *reader) bytes(n int) ([]byte, error) {
	if err := r.need(n); err != nil {
		return nil, err
	}
	out := r.b[r.pos : r.pos+n]
	r.pos += n
	return out, nil
}

func (r *reader) cstr() (string, error) {
	start := r.pos
	for {
		if r.pos >= len(r.b) {
			return "", fmt.Errorf("unterminated string")
		}
		if r.b[r.pos] == 0 {
			s := string(r.b[start:r.pos])
			r.pos++
			return s, nil
		}
		r.pos++
	}
}

func trimNUL(b []byte) string {
	for len(b) > 0 && b[len(b)-1] == 0 {
		b = b[:len(b)-1]
	}
	return string(b)
}

// --- world-frame verification ------------------------------------------------

// ErrFrameMismatch wraps CheckFrame refusals: the mesh parses but its
// coordinates do not sit in the reference geometry's world frame, so using
// it would misplace every cell (fallback, never a silent accept).
var ErrFrameMismatch = errors.New("navmesh: nav/geometry world-frame mismatch")

// FrameTolerance is the slack CheckFrame allows when requiring the nav
// union to sit inside the geometry's bounds, in world units. Nav areas are
// walkable geometry surfaces, so containment is exact in principle; the
// slack only covers float32 corner rounding against the mesh AABBs (measured
// margins on the shipped corpus are far larger — see the install-gated
// frame test).
const FrameTolerance = 16

// CheckFrame verifies that nav's area-corner union bounds sit inside the
// reference geometry's bounds (elevzone's mesh AABBs) on every axis, within
// FrameTolerance. A failure means the two live in different world frames —
// e.g. a nav mesh regenerated against another map origin — and the caller
// must fall back to the geometric pipeline rather than rasterize cells at
// the wrong coordinates.
func CheckFrame(nav, geo Bounds) error {
	type axis struct {
		name         string
		navLo, navHi float32
		geoLo, geoHi float32
	}
	tol := float32(FrameTolerance)
	axes := []axis{
		{"x", nav.Min.X, nav.Max.X, geo.Min.X, geo.Max.X},
		{"y", nav.Min.Y, nav.Max.Y, geo.Min.Y, geo.Max.Y},
		{"z", nav.Min.Z, nav.Max.Z, geo.Min.Z, geo.Max.Z},
	}
	for _, a := range axes {
		if a.navLo < a.geoLo-tol || a.navHi > a.geoHi+tol {
			return fmt.Errorf("%w: nav %s [%.1f, %.1f] outside geometry %s [%.1f, %.1f] (tol %.0f)",
				ErrFrameMismatch, a.name, a.navLo, a.navHi, a.name, a.geoLo, a.geoHi, tol)
		}
	}
	return nil
}
