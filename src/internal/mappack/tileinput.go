package mappack

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/ChristianWSmith/spectra/internal/orthodraw"
	"github.com/ChristianWSmith/spectra/internal/radartiles"
	"github.com/ChristianWSmith/spectra/internal/source2"
)

// tileDetails are the resolutions a render is drawn in, by the export resolution keys (the same keys
// the export dialog stores). The value is game units per px at the finest level of the tiles: the
// smaller, the more detail, the longer the drawing and the more disk space. One setting serves every map.
// A key's value is fhd's 1.40 game units per px scaled by the export width (1920 px at fhd), so sd is
// 1.40*1920/720 and hd 1.40*1920/1280. The steps are the export's widths, the same keys the dialog offers.
var tileDetails = map[string]float64{
	"sd":    1.40 * 1920 / 720,
	"hd":    1.40 * 1920 / 1280,
	"fhd":   1.40,
	"qhd":   1.05,
	"uhd4k": 0.70,
}

// TileDetailDefault is the resolution of a render until the user chooses another.
const TileDetailDefault = "fhd"

// NormalizeTileDetail returns key when it names a resolution (sd, hd, fhd, qhd, uhd4k), else TileDetailDefault
// (an unknown or stored "radar" value reads as the default).
func NormalizeTileDetail(key string) string {
	if _, ok := tileDetails[key]; ok {
		return key
	}
	return TileDetailDefault
}

// ValidTileDetail reports whether key names a resolution the app draws (sd, hd, fhd, qhd, uhd4k).
func ValidTileDetail(key string) bool {
	_, ok := tileDetails[key]
	return ok
}

// TileDetailUpp is the game units per px of a resolution key (unknown keys read as the default).
func TileDetailUpp(key string) float64 {
	return tileDetails[NormalizeTileDetail(key)]
}

// RenderAllowed is the one rule for a high-res render at a resolution key of a map whose radar image is
// sourceUpp game units per px fine (RadarSourceUpp): the render must be strictly finer than the radar, or
// it adds nothing and is refused. A sourceUpp of 0 (a read made before the radar's own detail was written,
// or a map with no radar image to read) is unknown and allowed. The app and the CLI both refuse through it.
func RenderAllowed(key string, sourceUpp float64) bool {
	return sourceUpp <= 0 || TileDetailUpp(key) < sourceUpp-1e-9
}

// tilesDirName is the tile folder of a pack: <map>/tiles/<section>/<level>/<x>_<y>.webp, and
// <map>/tiles/<section>/index.json written last (the sign of a finished section).
const tilesDirName = "tiles"

// tilesUnavailableFile marks a map whose tiles could not be made; its text is the reason. A pack with
// the marker is complete (TilesComplete), so the same failure is not retried on every start.
const tilesUnavailableFile = "tiles.unavailable"

// tileLevel is one section decided and ready to draw (radartiles.Map in the app).
type tileLevel interface {
	WriteSet(ctx context.Context, dir string, upp float64, progress radartiles.Progress) (*radartiles.Index, error)
}

// radarLevel is the textured radar of one level of a map, decided once (radartiles.NewMapAt) and ready to
// draw at any zoom. It is the adapter from the render geometry and the collision world to the plain
// inputs of radartiles; nothing in radartiles reads files.
type radarLevel struct {
	Map *radartiles.Map
}

// tileSource is what the tile step reads from the game for one map: its section names in draw order
// and one decided level per section. It is the seam the tests replace; the app uses radarTiles.
type tileSource interface {
	Sections() []string
	Level(ctx context.Context, section string) (tileLevel, error)
	Close()
}

// radarUpp is the units per px of the read's tiles: 0 is the game's radar image, copied and upscaled, not drawn.
const radarUpp = 0

// openTileSource opens a map's tile source from the installed game: the game's radar images when upp is 0
// (the read), else the map drawn at upp (a render). A variable so tests can run the tile step without an install.
var openTileSource = func(ctx context.Context, cs2Dir, mapName string, upp float64) (tileSource, error) {
	if upp <= 0 {
		t, err := openImageTiles(ctx, cs2Dir, mapName)
		if err != nil {
			return nil, err
		}
		return t, nil
	}
	t, err := openRadarTiles(ctx, cs2Dir, mapName, upp)
	if err != nil {
		return nil, err
	}
	return t, nil
}

// radarBase is what the sections of one map share: the render geometry and its textures, the collision,
// the spawns, ladders, zones and nav mesh, and the overview frame. None of it depends on the section, so it
// is read once per map (radarTiles.Level) and released after the last section is decided (radarTiles.Close
// or the last Level). Nothing downstream writes to it: NewMapAt, BuildWalk and tableSetBad only read.
type radarBase struct {
	b             *tileBase
	ov            *Overview
	solids, clips []radartiles.Tri
	spawns        [][3]float64
	landings      [][][3]float64
	zones         []radartiles.Zone
	areas         [][][3]float64
	geo           orthodraw.Geometry
	leafy, needed []bool
}

// loadRadarBase reads a map's render geometry, collision, spawns, ladders, zones, nav mesh and overview
// frame from the installed game, once for all of its sections. On any error, or a panic, what it opened is
// closed again before it returns.
func loadRadarBase(cs2Dir, mapName string) (*radarBase, error) {
	b, err := buildTileBase(cs2Dir, mapName)
	if err != nil {
		return nil, err
	}
	base := &radarBase{b: b}
	ok := false
	defer func() {
		if !ok {
			base.close()
		}
	}()
	var ov *Overview
	for _, v := range b.files {
		if ov, err = readOverview(v, mapName); err != nil || ov != nil {
			break
		}
	}
	if err != nil {
		return nil, fmt.Errorf("radar overview: %w", err)
	}
	if ov == nil {
		return nil, fmt.Errorf("radar overview: %s has none", mapName)
	}
	col, err := DecodeWorldCollision(cs2Dir, mapName)
	if err != nil {
		return nil, fmt.Errorf("radar collision: %w", err)
	}
	spawns, err := WorldSpawns(cs2Dir, mapName)
	if err != nil {
		return nil, fmt.Errorf("radar spawns: %w", err)
	}
	landings, _ := LadderLandings(col)
	zones, err := WorldZones(cs2Dir, mapName)
	if err != nil {
		return nil, fmt.Errorf("radar zones: %w", err)
	}
	nav, err := WorldNav(cs2Dir, mapName)
	if err != nil {
		return nil, fmt.Errorf("radar nav: %w", err)
	}
	base.ov = ov
	base.solids = collisionTris(Solids(col, false))
	base.clips = collisionTris(Solids(col, true))
	base.spawns = spawns
	base.landings = landings
	base.zones = radarZones(zones)
	base.areas = navAreas(nav)
	base.geo = tileOrthoGeometry(b.Geo)
	base.leafy = append([]bool(nil), b.Holes...)
	base.needed = make([]bool, len(b.Holes))
	for i := range base.needed {
		base.needed[i] = b.Holes[i] || b.Clear[i]
	}
	ok = true
	return base, nil
}

// close releases the archives the base reads its textures from, and drops the base's arrays.
func (base *radarBase) close() {
	if base == nil {
		return
	}
	if base.b != nil {
		base.b.Close()
	}
	*base = radarBase{}
}

// planRadarSection is the radarTiles.plan of the game: the section's decided map.
func planRadarSection(ctx context.Context, base *radarBase, section string, upp float64) (*radartiles.Map, error) {
	lv, err := base.level(ctx, section, upp)
	if err != nil {
		return nil, err
	}
	return lv.Map, nil
}

// level decides one section of the base's map (the vertical section's name, "" for a map with one floor).
// upp is the finest units per px the level will be rendered at (the textures keep only the mip levels that
// sampling there needs). ctx cancels between the steps.
func (base *radarBase) level(ctx context.Context, section string, upp float64) (*radarLevel, error) {
	reportTileStage(ctx, MapStepPlanning, 0.1, 0, 0)
	lo, hi := sectionZRange(base.ov, section)
	reportTileStage(ctx, MapStepPlanning, 0.15, 0, 0)
	in := &radartiles.Input{
		Scale: base.ov.Scale, PosX: base.ov.PosX, PosY: base.ov.PosY, Z0: lo, Z1: hi,
		Solids: base.solids, Clips: base.clips,
		Spawns: base.spawns, Landings: base.landings,
	}
	w, err := radartiles.BuildWalk(in)
	if err != nil {
		return nil, fmt.Errorf("radar floor: %w", err)
	}
	reportTileStage(ctx, MapStepPlanning, 0.2, 0, 0)
	var m *radartiles.Map
	err = tileRetry(func(bad map[tileTexKey]bool) error {
		var err error
		m, err = radartiles.NewMapAt(ctx, upp, in, w, base.geo, base.leafy, base.needed, func(used []bool) ([]orthodraw.Material, orthodraw.TextureSource, error) {
			// the geometry passes are done, the textured ones follow
			reportTileStage(ctx, MapStepPlanning, 0.4, 0, 0)
			set := base.b.tableSetBad(used, 1024, bad)
			return orthoMaterials(tileTable{Mats: set.Mats}), set, nil
		}, base.zones, base.areas)
		return err
	})
	if err != nil {
		return nil, err
	}
	return &radarLevel{Map: m}, nil
}

// radarTiles is a map's tile source read from the installed game. The sections share one radarBase, read on
// the first section and released once every section is decided (or at Close), so a map's geometry is read
// once, not once per section.
type radarTiles struct {
	upp             float64 // the finest units per px the levels are decided at (the detail)
	cs2Dir, mapName string
	sections        []string
	base            *radarBase      // nil until the first section, and after the last one is decided
	decided         map[string]bool // the sections decided so far
	// the seams of the base and of a section's decision: the install's reads by default, fakes in tests
	load func(cs2Dir, mapName string) (*radarBase, error)
	plan func(ctx context.Context, base *radarBase, section string, upp float64) (*radartiles.Map, error)
}

// openRadarTiles reads a map's overview frame for its section names (the same read the level loads do).
func openRadarTiles(ctx context.Context, cs2Dir, mapName string, upp float64) (*radarTiles, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	ov, err := readMapOverview(cs2Dir, mapName)
	if err != nil {
		return nil, err
	}
	return &radarTiles{cs2Dir: cs2Dir, mapName: mapName, upp: upp, sections: packSectionNames(ov.Sections),
		load: loadRadarBase, plan: planRadarSection}, nil
}

// Sections lists the section names in draw order.
func (t *radarTiles) Sections() []string {
	return append([]string(nil), t.sections...)
}

// Level decides one section at tileUnitsPerPx, the finest detail the tiles are drawn at. The map's base is
// read for the first section and released after the last one is decided, on success or failure.
func (t *radarTiles) Level(ctx context.Context, section string) (tileLevel, error) {
	if !slices.Contains(t.sections, section) {
		return nil, fmt.Errorf("no section %s", section)
	}
	if t.base == nil {
		base, err := t.load(t.cs2Dir, t.mapName)
		if err != nil {
			return nil, err
		}
		t.base = base
	}
	m, err := t.plan(ctx, t.base, section, t.upp)
	if t.decided == nil {
		t.decided = map[string]bool{}
	}
	t.decided[section] = true
	if len(t.decided) >= len(t.sections) {
		t.releaseBase()
	}
	if err != nil {
		return nil, err
	}
	return m, nil
}

// releaseBase closes the map's base; the next Level reads it again.
func (t *radarTiles) releaseBase() {
	t.base.close()
	t.base = nil
}

// Close releases the map's base if the sections have not already done so (a failed or cancelled run).
func (t *radarTiles) Close() {
	t.releaseBase()
}

// readMapOverview reads the overview frame of a map from its archive, or the shared one (the same order
// buildTileBase reads them in). It opens and closes the archives itself.
func readMapOverview(cs2Dir, mapName string) (*Overview, error) {
	mv, err := openVPK(filepath.Join(cs2Dir, "maps", mapName+".vpk"))
	if err != nil {
		return nil, fmt.Errorf("radar overview: %w", err)
	}
	defer mv.close()
	shared, err := openVPK(filepath.Join(cs2Dir, "pak01_dir.vpk"))
	if err != nil {
		return nil, fmt.Errorf("radar overview: %w", err)
	}
	defer shared.close()
	for _, v := range []*vpk{mv, shared} {
		ov, err := readOverview(v, mapName)
		if err != nil {
			return nil, fmt.Errorf("radar overview: %w", err)
		}
		if ov != nil {
			return ov, nil
		}
	}
	return nil, fmt.Errorf("radar overview: %s has none", mapName)
}

// sectionZRange is the height band of a section: LevelZRange reads the section "default" as "upper".
// A map with one floor has no band.
func sectionZRange(ov *Overview, section string) (lo, hi float64) {
	if len(ov.Sections) == 0 {
		return -1e9, 1e9
	}
	level := section
	if section == "default" {
		level = "upper"
	}
	return LevelZRange(ov.Sections, level)
}

// packSectionNames lists the section names a pack draws: the verticalsections names in the overview's
// order (default first), or "default" alone for a map with one floor. Names a pack cannot hold are left out.
func packSectionNames(secs []Section) []string {
	if len(secs) == 0 {
		return []string{"default"}
	}
	var out []string
	for _, s := range secs {
		if validSectionName(s.Name) {
			out = append(out, s.Name)
		}
	}
	return out
}

// collisionTris turns collision triangles into radartiles triangles (faces as stored).
func collisionTris(ts []source2.CollisionTri) []radartiles.Tri {
	out := make([]radartiles.Tri, len(ts))
	for i, t := range ts {
		for c := 0; c < 3; c++ {
			for k := 0; k < 3; k++ {
				out[i][c][k] = float64(t.Pos[c][k])
			}
		}
	}
	return out
}

// tileOrthoGeometry is the render geometry as orthodraw's flat arrays (the same layout, per triangle).
func tileOrthoGeometry(g tileGeometry) orthodraw.Geometry {
	return orthodraw.Geometry{Pos: g.Pos, UV: g.UV, Col: g.Col, Blend: g.Blend, Tint: g.Tint, Mat: g.Mat}
}

// orthoMaterials maps the material table of the base to orthodraw's material entries.
func orthoMaterials(t tileTable) []orthodraw.Material {
	out := make([]orthodraw.Material, len(t.Mats))
	for i, m := range t.Mats {
		out[i] = orthodraw.Material{
			Color: m.Color, Color2: m.Color2, Mask: m.Mask, Kind: m.Kind,
			SU: m.Scale[0], SV: m.Scale[1], OU: m.Offset[0], OV: m.Offset[1],
			SU2: m.Scale[0], SV2: m.Scale[1], OU2: m.Offset[0], OV2: m.Offset[1],
			R: m.RGB[0], G: m.RGB[1], B: m.RGB[2], Cutoff: m.Cutoff, Paint: m.Paint, Amount: m.Amount,
		}
	}
	return out
}

// radarZones maps the zone entities to radartiles zones (the 2v2 ones are already left out).
func radarZones(zs []WorldZone) []radartiles.Zone {
	out := make([]radartiles.Zone, len(zs))
	for i, z := range zs {
		out[i] = radartiles.Zone{Kind: z.Kind, Hulls: z.Hulls}
	}
	return out
}

// navAreas gives the polygons of the nav mesh in world units.
func navAreas(n *source2.NavMesh) [][][3]float64 {
	out := make([][][3]float64, 0, len(n.Polygons))
	for _, p := range n.Polygons {
		poly := make([][3]float64, 0, len(p))
		for _, c := range p {
			v := n.Corners[c]
			poly = append(poly, [3]float64{float64(v[0]), float64(v[1]), float64(v[2])})
		}
		out = append(out, poly)
	}
	return out
}

// writeMapTiles draws every section of a map into root/<section>/, one section after the other, and
// releases each section's level before the next is decided. The old content of root is removed first, so
// no tile of an older set is left behind. progress is told the fraction of the whole map done (0 to 1,
// never falling). A section that fails stops the step with its name in the error.
func writeMapTiles(ctx context.Context, src tileSource, root string, upp float64, progress func(frac float64)) error {
	if err := os.RemoveAll(root); err != nil {
		return err
	}
	secs := src.Sections()
	// The game's radar images have no planning: their step is the upscaling alone.
	_, radar := src.(*imageTiles)
	for i, sec := range secs {
		if err := ctx.Err(); err != nil {
			return err
		}
		// Only the first section's planning is a stage of its own: a later one plans inside the
		// drawing step, which must not fall back to planning.
		base, step := float64(i)/float64(len(secs)), 1/float64(len(secs))
		planCtx := ctx
		if i > 0 {
			planCtx = withDrawingPlan(ctx, base, step)
		}
		lv, err := src.Level(planCtx, sec)
		if err != nil {
			return fmt.Errorf("section %s: %w", sec, err)
		}
		// The first section's plan is decided: planning is over and drawing
		// starts with its first block (the stage's first report below).
		if i == 0 && !radar {
			reportTileStage(ctx, MapStepPlanning, 1, 0, 0)
		}
		// The last section's growth ends at its first drawn block: the drawing
		// buffers are allocated with the first block and reused afterwards, so
		// that is the job's maximum (heavy job, budget.Heavy.DoneGrowing). A
		// section without blocks reports after its WriteSet.
		last := i == len(secs)-1
		grown := false
		markGrown := func() {
			if last && !grown {
				grown = true
				reportLastGrown(ctx)
			}
		}
		_, err = lv.WriteSet(ctx, filepath.Join(root, sec), upp, func(done, total int) {
			if done >= 1 {
				markGrown()
			}
			if total > 0 {
				reportTileStage(ctx, MapStepDrawing, base+step*float64(done)/float64(total), done, total)
			}
			if total > 0 && progress != nil {
				progress(base + step*float64(done)/float64(total))
			}
		})
		if err != nil {
			return fmt.Errorf("section %s: %w", sec, err)
		}
		markGrown()
		if progress != nil {
			progress(base + step)
		}
	}
	return nil
}

// renderMapTiles opens the map's tile source, draws its sections into root and closes the source. A panic
// in the drawing code is an error of this map, not of the run.
func renderMapTiles(ctx context.Context, cs2Dir, mapName, root string, upp float64, progress func(frac float64)) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("tiles: %v", r)
		}
	}()
	src, err := openTileSource(ctx, cs2Dir, mapName, upp)
	if err != nil {
		return err
	}
	defer src.Close()
	return writeMapTiles(ctx, src, root, upp, progress)
}

// extractMapTiles makes a map's radar tiles into its pack directory mapDir (the staged one, so a failed run
// leaves nothing of them). It never fails the pack: a map whose tiles cannot be made keeps the rest of
// its pack, the tile folder is removed, the reason is written to tilesUnavailableFile, and the returned
// note (empty on success) names the map and the reason for the run's notes.
func extractMapTiles(ctx context.Context, cs2Dir, mapName, mapDir string, progress func(frac float64)) string {
	_ = os.Remove(filepath.Join(mapDir, tilesUnavailableFile))
	err := renderMapTiles(ctx, cs2Dir, mapName, filepath.Join(mapDir, tilesDirName), radarUpp, progress)
	if err == nil {
		return ""
	}
	_ = os.RemoveAll(filepath.Join(mapDir, tilesDirName))
	if ctx.Err() != nil {
		// A cancelled run says nothing about the map: no mark, so the next run draws the tiles.
		return fmt.Sprintf("%s: radar tiles cancelled: %v", mapName, err)
	}
	note := fmt.Sprintf("%s: radar tiles not made, the pack keeps its other files: %v", mapName, err)
	if werr := os.WriteFile(filepath.Join(mapDir, tilesUnavailableFile), []byte(err.Error()+"\n"), 0o644); werr != nil {
		note += fmt.Sprintf(" (could not record the reason: %v)", werr)
	}
	return note
}

// TileSections lists the tile sections of a pack from its layers document (the map_packs layers
// column): one section per layer id, or "default" alone when the pack has no layers.
func TileSections(layers string) []string {
	var ls []packLayer
	if layers != "" {
		if err := json.Unmarshal([]byte(layers), &ls); err != nil {
			ls = nil
		}
	}
	if len(ls) == 0 {
		return []string{"default"}
	}
	out := make([]string, 0, len(ls))
	for _, l := range ls {
		if validSectionName(l.ID) {
			out = append(out, l.ID)
		}
	}
	return out
}

// RadarSourceUpp is the detail of a pack's radar images, the finest of its sections (the game's own
// radar image, before the upscaling): the smallest positive sourceUpp of the sections' indexes. ok is false
// when no section has one (no pack, an unreadable index, or only empty sets).
func RadarSourceUpp(mapDir string) (upp float64, ok bool) {
	entries, err := os.ReadDir(filepath.Join(mapDir, tilesDirName))
	if err != nil {
		return 0, false
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(mapDir, tilesDirName, e.Name(), "index.json"))
		if err != nil {
			continue
		}
		var idx radartiles.Index
		if json.Unmarshal(raw, &idx) != nil || idx.SourceUpp <= 0 {
			continue
		}
		if !ok || idx.SourceUpp < upp {
			upp, ok = idx.SourceUpp, true
		}
	}
	return upp, ok
}

// TilesComplete reports whether a pack directory holds its tiles: every section has its index.json
// (written last), or the map is marked as having no tiles (tilesUnavailableFile). A pack with neither is
// incomplete, which is how an install from before the tiles asks for a new read.
func TilesComplete(mapDir string, sections []string) bool {
	if _, err := os.Stat(filepath.Join(mapDir, tilesUnavailableFile)); err == nil {
		return true
	}
	if len(sections) == 0 {
		return false
	}
	for _, s := range sections {
		if _, err := os.Stat(filepath.Join(mapDir, tilesDirName, s, "index.json")); err != nil {
			return false
		}
	}
	return true
}
