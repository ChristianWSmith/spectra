package navmesh

// Synthetic fixtures: a minimal but structurally complete v36 nav file,
// built here (never captured from the install), plus the refusal paths.
// The install-gated pins (real dust2/nuke bytes) live in
// real_install_test.go.

import (
	"encoding/binary"
	"errors"
	"math"
	"testing"
)

// kv3Trailer is the Binary-KV3 trailer magic — synthetic-fixture encoding
// only; the production reader derives each document's length from its
// header, never from a trailer scan.
const kv3Trailer = 0xFFEEDD00

// attrCrouchHeight is the CrouchHeight format bit (VRF NavAttributeFlags
// 0x10000): the fixture sets it and the structure pin reads it back.
// Production preserves Area.Flags verbatim and names no bits.
const attrCrouchHeight int64 = 0x10000

// --- fixture builder ---------------------------------------------------------

type fixtureArea struct {
	id      uint32
	poly    uint32
	flags   int64
	hull    uint8
	conns   [][]Connection // one list per polygon side
	above   []uint32
	below   []uint32
	encPath uint32 // non-zero exercises the refusal
}

type fixture struct {
	version    uint32
	subVersion uint32
	navGen     int32
	places     []string
	kv3Version byte // 5 in shipped files; 4 exercises the refusal
	kv3Early   bool // put a bad-kv3-version in the FIRST block
	polys      [][]Vec3
	areas      []fixtureArea
	ladders    []Ladder
	trailing   int // extra bytes appended at the end
	omitLast   bool
	// Corruptions inside the gated format (plain-error paths).
	badPolyIdx   int  // patch this area's polygon index out of range
	badPolyCount bool // write polygon count 0
}

func defaultFixture() fixture {
	return fixture{
		version:    AcceptedVersion,
		subVersion: 1,
		navGen:     AcceptedNavGen,
		kv3Version: 5,
		polys: [][]Vec3{
			{{0, 0, 0}, {64, 0, 0}, {64, 64, 0}, {0, 64, 0}},
			{{0, 0, 64}, {64, 0, 64}, {64, 64, 64}, {0, 64, 64}},
			{{128, 0, 0}, {192, 0, 0}, {192, 64, 0}, {128, 64, 0}},
		},
		areas: []fixtureArea{
			{id: 1, poly: 0, conns: [][]Connection{{{Area: 2, Edge: 0}}, {}, {}, {}}},
			{id: 2, poly: 1, conns: [][]Connection{{{Area: 1, Edge: 0}}, {}, {}, {}}},
			{id: 3, poly: 2, flags: attrCrouchHeight, conns: [][]Connection{{}, {}, {}, {}}, above: []uint32{1}},
		},
		ladders: []Ladder{{
			ID: 1, Width: 24,
			Top: Vec3{32, 0, 64}, Bottom: Vec3{32, 0, 0}, Length: 64, Direction: 0,
			TopForward: 2, BottomArea: 1,
		}},
		badPolyIdx: -1,
	}
}

// encodeKV3Minimal writes one binary-KV3 v5 document whose root is an empty
// object — the smallest document the canonical decoder accepts. Layout
// mirrors kv3.go's readHeader (see kv3doc.go's comment).
func encodeKV3Minimal(version byte) []byte {
	b := make([]byte, 0, 140)
	u32 := func(v uint32) { var t [4]byte; binary.LittleEndian.PutUint32(t[:], v); b = append(b, t[:]...) }
	u16 := func(v uint16) { var t [2]byte; binary.LittleEndian.PutUint16(t[:], v); b = append(b, t[:]...) }
	i32 := func(v int32) { u32(uint32(v)) }

	b = append(b, version, '3', 'V', 'K') // magic (LE u32 0x4B5633VV)
	b = append(b, make([]byte, 16)...)    // format GUID (not validated)
	u32(0)                                // compression: raw
	u16(0)                                // dictionary
	u16(0)                                // frame size (raw)
	// countBytes1, countBytes4, countBytes8, countTypes
	i32(0)
	i32(1)
	i32(0)
	i32(1)
	u16(0)
	u16(0) // countObjects, countArrays (hints)
	// sizeUncompTotal, sizeCompTotal, countBlocks, sizeBinaryBlobs
	i32(13)
	i32(13)
	i32(0)
	i32(0)
	i32(0)
	i32(0) // countBytes2, sizeBlockCompSizes
	// v5 tail: buffer sizes + lane counts + hints
	i32(4)
	i32(4) // buf1 uncomp/comp (string-count lane)
	i32(9)
	i32(9) // buf2 uncomp/comp (objLens 4 + types 1 + trailer 4)
	i32(0)
	i32(0)
	i32(0)
	i32(0) // buffer-2 lane counts
	i32(1)
	i32(1)
	i32(0)
	i32(0) // nodes hint, countObjectsBuf2=1, array hints
	// buffer 1: string count = 0
	u32(0)
	// buffer 2: object member count (0) + type table (nObject) + trailer
	u32(0)
	b = append(b, 9)
	u32(kv3Trailer)
	return b
}

type navBuf struct{ b []byte }

func (w *navBuf) u8(v uint8) { w.b = append(w.b, v) }
func (w *navBuf) u16(v uint16) {
	var t [2]byte
	binary.LittleEndian.PutUint16(t[:], v)
	w.b = append(w.b, t[:]...)
}
func (w *navBuf) u32(v uint32) {
	var t [4]byte
	binary.LittleEndian.PutUint32(t[:], v)
	w.b = append(w.b, t[:]...)
}
func (w *navBuf) i32(v int32) { w.u32(uint32(v)) }
func (w *navBuf) u64(v uint64) {
	var t [8]byte
	binary.LittleEndian.PutUint64(t[:], v)
	w.b = append(w.b, t[:]...)
}
func (w *navBuf) f32(v float32) {
	w.u32(math.Float32bits(v))
}
func (w *navBuf) vec(v Vec3) { w.f32(v.X); w.f32(v.Y); w.f32(v.Z) }
func (w *navBuf) cstr(s string) {
	w.b = append(w.b, s...)
	w.b = append(w.b, 0)
}

// kv3 appends one aligned minimal KV3 document.
func (w *navBuf) kv3(version byte) {
	for len(w.b)%8 != 0 {
		w.b = append(w.b, 0)
	}
	w.b = append(w.b, encodeKV3Minimal(version)...)
}

// build assembles the fixture file.
func (f fixture) build() []byte {
	w := &navBuf{}
	w.u32(Magic)
	w.u32(f.version)
	w.u32(f.subVersion)
	w.u8(1) // analyzed
	w.u16(uint16(len(f.places)))
	for _, p := range f.places {
		w.u16(uint16(len(p)))
		w.b = append(w.b, p...)
	}
	w.u8(1) // has unnamed areas

	kv := f.kv3Version
	if f.kv3Early {
		w.kv3(kv)
	} else {
		w.kv3(5)
	}

	// Shared corner table + polygons.
	w.u32(uint32(len(f.polys) * 4)) // corners: fixture polys are all 4-corner
	for _, poly := range f.polys {
		for _, c := range poly {
			w.vec(c)
		}
	}
	polyCount := uint32(len(f.polys))
	if f.badPolyCount {
		polyCount = 0 // areas then reference a polygon that does not exist
	}
	w.u32(polyCount)
	if !f.badPolyCount {
		for i := range f.polys {
			w.u8(4)
			for j := 0; j < 4; j++ {
				w.u32(uint32(4*i + j)) // each polygon's OWN corners
			}
			w.u32(0) // movableMeshId
		}
	}
	w.u32(0) // corner-gravity flags: none
	w.u32(0) // movable mesh count

	if f.kv3Early {
		w.kv3(5)
	} else {
		w.kv3(kv)
	}

	// Areas.
	w.u32(uint32(len(f.areas)))
	for ai, a := range f.areas {
		w.u32(a.id)
		w.u64(uint64(a.flags))
		w.u8(a.hull)
		poly := a.poly
		if f.badPolyIdx >= 0 && f.badPolyIdx == ai {
			poly = 99
		}
		w.u32(poly)
		w.f32(0) // unused
		for side := 0; side < 4; side++ {
			var list []Connection
			if side < len(a.conns) {
				list = a.conns[side]
			}
			w.u32(uint32(len(list)))
			for _, c := range list {
				w.u32(c.Area)
				w.u32(c.Edge)
			}
		}
		w.u8(0) // hiding spots
		w.u32(a.encPath)
		w.u32(uint32(len(a.above)))
		for _, v := range a.above {
			w.u32(v)
		}
		w.u32(uint32(len(a.below)))
		for _, v := range a.below {
			w.u32(v)
		}
	}

	// Ladders.
	w.u32(uint32(len(f.ladders)))
	for _, l := range f.ladders {
		w.u32(l.ID)
		w.f32(l.Width)
		w.vec(l.Top)
		w.vec(l.Bottom)
		w.f32(l.Length)
		w.u32(l.Direction)
		for _, id := range []uint32{l.TopForward, l.TopLeft, l.TopRight, l.TopBehind,
			l.BottomArea, l.BottomLeft, l.BottomRight} {
			w.u32(id)
		}
	}

	w.i32(0) // transformed bounds: none

	// Generation params (layout gated by navGenVersion).
	w.i32(f.navGen)
	w.u32(1)   // useProjectDefaults
	w.f32(256) // tile size
	w.f32(16)  // cell size
	w.f32(16)  // cell height
	w.i32(256) // min region size
	w.i32(512) // merged region size
	w.f32(1.5) // mesh sample distance
	w.f32(0.7) // max sample error
	w.i32(12)  // max edge length
	w.f32(1.0) // max edge error
	w.i32(6)   // verts per poly
	if f.navGen >= 7 {
		w.f32(0) // small area on edge removal
	}
	if f.navGen >= 12 {
		w.cstr("default")
		w.cstr("nav_hulls.vdata")
	}
	hullCount := int32(1)
	if f.navGen < 12 {
		hullCount = 3
	}
	w.i32(hullCount)
	for i := int32(0); i < hullCount; i++ {
		if f.navGen >= 9 {
			w.u8(1) // enabled
		}
		w.f32(16) // radius
		w.f32(71) // height
		if f.navGen >= 8 {
			w.u8(1)     // short height enabled
			w.f32(35.5) // short height
		}
		if f.navGen >= 13 {
			w.u8(0) // crawl height disabled
			w.f32(17.5)
		}
		w.f32(16) // max climb
		w.i32(50) // max slope
		w.f32(157)
		w.f32(64)
		w.f32(68)
		if f.navGen >= 11 {
			w.i32(0) // border erosion
		}
	}
	if f.navGen >= 10 {
		w.u8(0) // gravity follows rotation
	}

	w.kv3(5) // extra generation params
	if f.subVersion > 0 && !f.omitLast {
		w.kv3(5) // custom data
	}
	for i := 0; i < f.trailing; i++ {
		w.b = append(w.b, 0xAA)
	}
	return w.b
}

// --- structure ---------------------------------------------------------------

func TestParseSyntheticStructure(t *testing.T) {
	fx := defaultFixture()
	fx.places = []string{"Yard", "Ramp"}
	file, err := Parse(fx.build())
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if file.Version != AcceptedVersion || file.SubVersion != 1 || !file.Analyzed {
		t.Errorf("header = v%d sub%d analyzed=%v", file.Version, file.SubVersion, file.Analyzed)
	}
	if len(file.PlaceNames) != 2 || file.PlaceNames[0] != "Yard" || file.PlaceNames[1] != "Ramp" {
		t.Errorf("places = %v", file.PlaceNames)
	}
	if !file.Unnamed {
		t.Error("Unnamed = false, want true")
	}
	if len(file.Areas) != 3 {
		t.Fatalf("areas = %d, want 3", len(file.Areas))
	}
	if file.AreaByID[2] != 1 {
		t.Errorf("AreaByID[2] = %d, want 1", file.AreaByID[2])
	}
	a1 := file.Areas[0]
	if a1.ID != 1 || a1.Hull != 0 || len(a1.Corners) != 4 {
		t.Errorf("area 1 = id %d hull %d corners %d", a1.ID, a1.Hull, len(a1.Corners))
	}
	if a1.Corners[1].X != 64 || a1.Corners[1].Z != 0 {
		t.Errorf("area 1 corner[1] = %+v", a1.Corners[1])
	}
	if len(a1.Connections) != 4 || len(a1.Connections[0]) != 1 ||
		a1.Connections[0][0] != (Connection{Area: 2, Edge: 0}) {
		t.Errorf("area 1 connections = %v", a1.Connections)
	}
	if a3 := file.Areas[2]; a3.Flags != attrCrouchHeight {
		t.Errorf("area 3 flags = %#x, want CrouchHeight", a3.Flags)
	}
	if len(file.Ladders) != 1 {
		t.Fatalf("ladders = %d, want 1", len(file.Ladders))
	}
	l := file.Ladders[0]
	if l.ID != 1 || l.Width != 24 || l.Length != 64 || l.Direction != 0 {
		t.Errorf("ladder header = %+v", l)
	}
	if l.Top != (Vec3{32, 0, 64}) || l.Bottom != (Vec3{32, 0, 0}) {
		t.Errorf("ladder ends = top %+v bottom %+v", l.Top, l.Bottom)
	}
	if l.TopForward != 2 || l.BottomArea != 1 {
		t.Errorf("ladder areas = fwd %d bottom %d", l.TopForward, l.BottomArea)
	}
	top := l.TopAreas()
	if len(top) != 1 || top[0] != 2 {
		t.Errorf("TopAreas = %v, want [2]", top)
	}
	// Bounds over all corners: x [0,192] y [0,64] z [0,64].
	if file.Bounds.Min != (Vec3{0, 0, 0}) || file.Bounds.Max != (Vec3{192, 64, 64}) {
		t.Errorf("bounds = %+v..%+v", file.Bounds.Min, file.Bounds.Max)
	}
	// Generation params.
	g := file.Generation
	if g.NavGenVersion != AcceptedNavGen || len(g.Hulls) != 1 {
		t.Fatalf("generation = navgen %d hulls %d", g.NavGenVersion, len(g.Hulls))
	}
	h := g.Hulls[0]
	if !h.Enabled || h.Radius != 16 || h.Height != 71 || !h.ShortHeightOn || h.ShortHeight != 35.5 ||
		h.MaxClimb != 16 || h.MaxSlope != 50 || h.MaxJumpDown != 157 ||
		h.MaxJumpHorizBase != 64 || h.MaxJumpUp != 68 {
		t.Errorf("hull params = %+v", h)
	}
	// Inline KV3 documents decoded (empty object roots).
	for name, doc := range map[string]*struct{ m map[string]any }{} {
		_ = name
		_ = doc
	}
	if file.MovableMeshSettings == nil || file.GameData == nil || file.ExtraGeneration == nil || file.CustomData == nil {
		t.Fatalf("kv3 docs: settings=%v game=%v extra=%v custom=%v",
			file.MovableMeshSettings, file.GameData, file.ExtraGeneration, file.CustomData)
	}
}

func TestParseSyntheticSubVersionZeroSkipsCustomData(t *testing.T) {
	fx := defaultFixture()
	fx.subVersion = 0
	fx.omitLast = true
	file, err := Parse(fx.build())
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if file.CustomData != nil {
		t.Error("CustomData parsed with SubVersion 0")
	}
}

// --- refusal paths (fail-soft contract) --------------------------------------

func TestRefusals(t *testing.T) {
	cases := []struct {
		name  string
		mut   func(*fixture)
		bytes func([]byte) []byte
	}{
		{"bad magic", nil, func(b []byte) []byte {
			binary.LittleEndian.PutUint32(b, 0xDEADBEEF)
			return b
		}},
		{"file version 35", func(f *fixture) { f.version = 35 }, nil},
		{"file version 37", func(f *fixture) { f.version = 37 }, nil},
		{"navgen 12", func(f *fixture) { f.navGen = 12 }, nil},
		{"kv3 version 4 first block", func(f *fixture) { f.kv3Version = 4; f.kv3Early = true }, nil},
		{"encounter paths", func(f *fixture) { f.areas[0].encPath = 3 }, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fx := defaultFixture()
			if tc.mut != nil {
				tc.mut(&fx)
			}
			data := fx.build()
			if tc.bytes != nil {
				data = tc.bytes(data)
			}
			_, err := Parse(data)
			if err == nil {
				t.Fatal("Parse succeeded, want refusal")
			}
			if !errors.Is(err, ErrUnsupported) {
				t.Fatalf("err = %v, want ErrUnsupported", err)
			}
			var u *UnsupportedError
			if !errors.As(err, &u) {
				t.Fatalf("err type %T, want *UnsupportedError", err)
			}
		})
	}
}

func TestRefusalCarriesVersions(t *testing.T) {
	fx := defaultFixture()
	fx.version = 35
	_, err := Parse(fx.build())
	var u *UnsupportedError
	if !errors.As(err, &u) {
		t.Fatalf("err = %v, want UnsupportedError", err)
	}
	if u.Version != 35 {
		t.Errorf("Version = %d, want 35", u.Version)
	}

	fx = defaultFixture()
	fx.navGen = 11
	_, err = Parse(fx.build())
	if !errors.As(err, &u) {
		t.Fatalf("err = %v, want UnsupportedError", err)
	}
	if u.NavGen != 11 {
		t.Errorf("NavGen = %d, want 11", u.NavGen)
	}
	if !errors.Is(err, ErrUnsupported) {
		t.Errorf("errors.Is(ErrUnsupported) = false")
	}
}

func TestCorruptIsPlainError(t *testing.T) {
	// Corruption INSIDE the gated format is not a refusal — it must NOT be
	// mistaken for "unsupported" (callers fall back only on ErrUnsupported
	// / frame mismatch; a plain error is a bug signal).
	base := defaultFixture().build()
	badIdx := defaultFixture()
	badIdx.badPolyIdx = 0
	badCount := defaultFixture()
	badCount.badPolyCount = true
	cases := map[string][]byte{
		"truncated":        base[:len(base)-10],
		"trailing bytes":   append(append([]byte(nil), base...), 0xAA, 0xBB),
		"poly idx range":   badIdx.build(),
		"zero-length poly": badCount.build(),
	}
	for name, data := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := Parse(data)
			if err == nil {
				t.Fatal("Parse succeeded, want error")
			}
			if errors.Is(err, ErrUnsupported) {
				t.Fatalf("err = %v, want plain error (not ErrUnsupported)", err)
			}
		})
	}
}

// --- frame check -------------------------------------------------------------

func TestCheckFrame(t *testing.T) {
	geo := Bounds{Min: Vec3{-1000, -2000, -800}, Max: Vec3{4000, 1000, 500}}
	navOK := Bounds{Min: Vec3{-900, -1900, -770}, Max: Vec3{3500, 900, -10}}
	if err := CheckFrame(navOK, geo); err != nil {
		t.Errorf("CheckFrame in-frame = %v, want nil", err)
	}
	// Z shifted out of frame (the mismatch a stale mesh origin produces).
	bad := Bounds{Min: Vec3{-900, -1900, 1586}, Max: Vec3{3500, 900, 1906}}
	err := CheckFrame(bad, geo)
	if !errors.Is(err, ErrFrameMismatch) {
		t.Fatalf("CheckFrame z-shift = %v, want ErrFrameMismatch", err)
	}
	// Outside tolerance but inside geometry+tolerance passes.
	near := Bounds{Min: Vec3{-1010, -2000, -800}, Max: Vec3{4000, 1000, 500}}
	if err := CheckFrame(near, geo); err != nil {
		t.Errorf("CheckFrame within tolerance = %v, want nil", err)
	}
	// Beyond tolerance fails.
	far := Bounds{Min: Vec3{-1100, -2000, -800}, Max: Vec3{4000, 1000, 500}}
	if err := CheckFrame(far, geo); !errors.Is(err, ErrFrameMismatch) {
		t.Errorf("CheckFrame beyond tolerance = %v, want ErrFrameMismatch", err)
	}
}
