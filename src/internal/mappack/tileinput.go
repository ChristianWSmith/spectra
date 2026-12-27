package mappack

import (
	"context"
	"fmt"

	"github.com/ChristianWSmith/spectra/internal/orthodraw"
	"github.com/ChristianWSmith/spectra/internal/radartiles"
	"github.com/ChristianWSmith/spectra/internal/source2"
)

// radarLevel is the textured radar of one level of a map, decided once (radartiles.NewMap) and ready to
// draw at any zoom. It is the adapter from the render geometry and the collision world to the plain
// inputs of radartiles; nothing in radartiles reads files.
type radarLevel struct {
	Map *radartiles.Map
}

// loadRadarLevel reads a map's render geometry, collision, spawns, ladders and overview frame from the
// installed game, then decides the level (radartiles.NewMap). level is the vertical section's name, ""
// for a map with one floor. ctx cancels between the steps.
func loadRadarLevel(ctx context.Context, cs2Dir, mapName, level string) (*radarLevel, error) {
	b, err := buildTileBase(cs2Dir, mapName)
	if err != nil {
		return nil, err
	}
	defer b.Close()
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
	lo, hi := LevelZRange(ov.Sections, level)
	landings, _ := LadderLandings(col)
	zones, err := WorldZones(cs2Dir, mapName)
	if err != nil {
		return nil, fmt.Errorf("radar zones: %w", err)
	}
	nav, err := WorldNav(cs2Dir, mapName)
	if err != nil {
		return nil, fmt.Errorf("radar nav: %w", err)
	}
	in := &radartiles.Input{
		Scale: ov.Scale, PosX: ov.PosX, PosY: ov.PosY, Z0: lo, Z1: hi,
		Solids: collisionTris(Solids(col, false)),
		Clips:  collisionTris(Solids(col, true)),
		Spawns: spawns, Landings: landings,
	}
	w, err := radartiles.BuildWalk(in)
	if err != nil {
		return nil, fmt.Errorf("radar floor: %w", err)
	}
	geo := tileOrthoGeometry(b.Geo)
	leafy := append([]bool(nil), b.Holes...)
	needed := make([]bool, len(b.Holes))
	for i := range needed {
		needed[i] = b.Holes[i] || b.Clear[i]
	}
	m, err := radartiles.NewMap(ctx, in, w, geo, leafy, needed, func(used []bool) ([]orthodraw.Material, []orthodraw.Texture, error) {
		t := b.table(used, 1024)
		return orthoMaterials(t), orthoTextures(t), nil
	}, radarZones(zones), navAreas(nav))
	if err != nil {
		return nil, err
	}
	return &radarLevel{Map: m}, nil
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
