package mappack

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/ChristianWSmith/spectra/internal/orthodraw"
	"github.com/ChristianWSmith/spectra/internal/radartiles"
	"github.com/ChristianWSmith/spectra/internal/source2"
)

// tileUnitsPerPx is the detail of every map's tiles at the finest level: game units per pixel. It is one
// constant for every map (no setting per map); a variable only so a test can coarsen it for a quick run.
var tileUnitsPerPx = 0.35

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

// tileSource is what the tile step reads from the game for one map: its section names in draw order
// and one decided level per section. It is the seam the tests replace; the app uses radarTiles.
type tileSource interface {
	Sections() []string
	Level(ctx context.Context, section string) (tileLevel, error)
	Close()
}

// openTileSource opens a map's tile source from the installed game. A variable so tests can run the
// tile step without an install.
var openTileSource = func(ctx context.Context, cs2Dir, mapName string) (tileSource, error) {
	t, err := openRadarTiles(ctx, cs2Dir, mapName)
	if err != nil {
		return nil, err
	}
	return t, nil
}

// radarTiles is a map's tile source read from the installed game. The order of the reads is the memory
// plan: the overview, the collision (its triangles, ladders, spawns, zones and nav), and the floor walk of
// every section come first; the collision is released before the render geometry and its textures are
// read (buildTileBase), so the two never peak together. The walks are small and kept; each section's
// level is decided and drawn on its own (Level), so only one section's shot arrays are alive at a time.
type radarTiles struct {
	base   *tileBase
	ov     *Overview
	zones  []radartiles.Zone
	areas  [][][3]float64
	levels []tileLevelPlan
}

// tileLevelPlan is one section's inputs, ready for radartiles.NewMap.
type tileLevelPlan struct {
	section string
	in      *radartiles.Input
	walk    *radartiles.Walk
}

// tileInputs is what every section shares, read from the collision and the map's other lumps.
type tileInputs struct {
	solids, clips []radartiles.Tri
	spawns        [][3]float64
	landings      [][][3]float64
	zones         []WorldZone
	areas         [][][3]float64
}

// openRadarTiles reads a map's overview, collision and walks, then its render geometry (see radarTiles).
// ctx is checked between the steps.
func openRadarTiles(ctx context.Context, cs2Dir, mapName string) (*radarTiles, error) {
	ov, err := readMapOverview(cs2Dir, mapName)
	if err != nil {
		return nil, err
	}
	reportTileStage(ctx, MapStepPlanning, 0.1, 0, 0)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	ti, err := readTileInputs(cs2Dir, mapName)
	if err != nil {
		return nil, err
	}
	reportTileStage(ctx, MapStepPlanning, 0.25, 0, 0)
	t := &radarTiles{ov: ov, areas: ti.areas, zones: radarZones(ti.zones)}
	secs := packSectionNames(ov.Sections)
	for i, sec := range secs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		in := &radartiles.Input{
			Scale: ov.Scale, PosX: ov.PosX, PosY: ov.PosY,
			Solids: ti.solids, Clips: ti.clips, Spawns: ti.spawns, Landings: ti.landings,
		}
		in.Z0, in.Z1 = sectionZRange(ov, sec)
		w, err := radartiles.BuildWalk(in)
		if err != nil {
			return nil, fmt.Errorf("radar floor: %w", err)
		}
		t.levels = append(t.levels, tileLevelPlan{section: sec, in: in, walk: w})
		// The walks fill the middle of the planning: 0.25 .. 0.75 over the sections.
		reportTileStage(ctx, MapStepPlanning, 0.25+0.5*float64(i+1)/float64(len(secs)), 0, 0)
	}
	// The collision lumps are released here (readTileInputs kept only their triangles); the render
	// geometry and its textures are read only now, so they never peak together with the collision.
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	base, err := buildTileBase(cs2Dir, mapName)
	if err != nil {
		return nil, err
	}
	t.base = base
	reportTileStage(ctx, MapStepPlanning, 0.9, 0, 0)
	return t, nil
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

// readTileInputs reads the collision (solids, clips, ladder landings), spawns, zones and nav mesh. The
// decoded collision is released when it returns: only its triangles and landings are kept.
func readTileInputs(cs2Dir, mapName string) (tileInputs, error) {
	var ti tileInputs
	col, err := DecodeWorldCollision(cs2Dir, mapName)
	if err != nil {
		return ti, fmt.Errorf("radar collision: %w", err)
	}
	ti.solids = collisionTris(Solids(col, false))
	ti.clips = collisionTris(Solids(col, true))
	ti.landings, _ = LadderLandings(col)
	if ti.spawns, err = WorldSpawns(cs2Dir, mapName); err != nil {
		return ti, fmt.Errorf("radar spawns: %w", err)
	}
	if ti.zones, err = WorldZones(cs2Dir, mapName); err != nil {
		return ti, fmt.Errorf("radar zones: %w", err)
	}
	nav, err := WorldNav(cs2Dir, mapName)
	if err != nil {
		return ti, fmt.Errorf("radar nav: %w", err)
	}
	ti.areas = navAreas(nav)
	return ti, nil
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
		if _, ok := packLayerFile(s.Name); ok {
			out = append(out, s.Name)
		}
	}
	return out
}

// Sections lists the section names in draw order.
func (t *radarTiles) Sections() []string {
	out := make([]string, len(t.levels))
	for i, l := range t.levels {
		out[i] = l.section
	}
	return out
}

// Level decides one section from its planned inputs (radartiles.NewMap) and the shared geometry.
func (t *radarTiles) Level(ctx context.Context, section string) (tileLevel, error) {
	for _, p := range t.levels {
		if p.section != section {
			continue
		}
		leafy := append([]bool(nil), t.base.Holes...)
		needed := make([]bool, len(t.base.Holes))
		for i := range needed {
			needed[i] = t.base.Holes[i] || t.base.Clear[i]
		}
		mats := func(used []bool) ([]orthodraw.Material, []orthodraw.Texture, error) {
			tab := t.base.table(used, 1024)
			return orthoMaterials(tab), orthoTextures(tab), nil
		}
		m, err := radartiles.NewMap(ctx, p.in, p.walk, tileOrthoGeometry(t.base.Geo), leafy, needed, mats, t.zones, t.areas)
		if err != nil {
			return nil, err
		}
		return m, nil
	}
	return nil, fmt.Errorf("no plan for section %s", section)
}

// Close releases the archives the tile source reads its textures from.
func (t *radarTiles) Close() {
	if t.base != nil {
		t.base.Close()
		t.base = nil
	}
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

// orthoTextures maps the textures of the table (straight RGBA, top row first).
func orthoTextures(t tileTable) []orthodraw.Texture {
	out := make([]orthodraw.Texture, len(t.Tex))
	for i, im := range t.Tex {
		out[i] = orthodraw.Texture{Pix: im.Pix, W: im.Rect.Dx(), H: im.Rect.Dy()}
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

// writeMapTiles draws every section of a map into mapDir/tiles/<section>/, one section after the other,
// and releases each section's level before the next is decided. The old tile folder is removed first,
// so no tile of an older set is left behind. progress is told the fraction of the whole map done (0 to
// 1, never falling). A section that fails stops the step with its name in the error.
func writeMapTiles(ctx context.Context, src tileSource, mapDir string, progress func(frac float64)) error {
	root := filepath.Join(mapDir, tilesDirName)
	if err := os.RemoveAll(root); err != nil {
		return err
	}
	secs := src.Sections()
	for i, sec := range secs {
		if err := ctx.Err(); err != nil {
			return err
		}
		lv, err := src.Level(ctx, sec)
		if err != nil {
			return fmt.Errorf("section %s: %w", sec, err)
		}
		base, step := float64(i)/float64(len(secs)), 1/float64(len(secs))
		// The first section's plan is decided: planning is over and drawing
		// starts with its first block (the stage's first report below). Later
		// sections plan inside the drawing step, so they never move it back.
		if i == 0 {
			reportTileStage(ctx, MapStepPlanning, 1, 0, 0)
		}
		_, err = lv.WriteSet(ctx, filepath.Join(root, sec), tileUnitsPerPx, func(done, total int) {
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
		if progress != nil {
			progress(base + step)
		}
	}
	return nil
}

// renderMapTiles opens the map's tile source, draws it into mapDir and closes the source. A panic in the
// radar code is an error of this map, not of the run.
func renderMapTiles(ctx context.Context, cs2Dir, mapName, mapDir string, progress func(frac float64)) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("tiles: %v", r)
		}
	}()
	src, err := openTileSource(ctx, cs2Dir, mapName)
	if err != nil {
		return err
	}
	defer src.Close()
	return writeMapTiles(ctx, src, mapDir, progress)
}

// extractMapTiles makes a map's tiles into its pack directory mapDir (the staged one, so a failed run
// leaves nothing of them). It never fails the pack: a map whose tiles cannot be made keeps its
// radar.png, the tile folder is removed, the reason is written to tilesUnavailableFile, and the returned
// note (empty on success) names the map and the reason for the run's notes.
func extractMapTiles(ctx context.Context, cs2Dir, mapName, mapDir string, progress func(frac float64)) string {
	_ = os.Remove(filepath.Join(mapDir, tilesUnavailableFile))
	err := renderMapTiles(ctx, cs2Dir, mapName, mapDir, progress)
	if err == nil {
		return ""
	}
	_ = os.RemoveAll(filepath.Join(mapDir, tilesDirName))
	note := fmt.Sprintf("%s: radar tiles not made, the pack keeps radar.png: %v", mapName, err)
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
		if _, ok := packLayerFile(l.ID); ok {
			out = append(out, l.ID)
		}
	}
	return out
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
