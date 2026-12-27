package mappack

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/ChristianWSmith/spectra/internal/source2"
)

// Spawns, bombsite and buy zones, and the nav mesh, as the research radar
// reads them (radar/maps.py spawns, radar/zones.py, the nav.npz it uses).
// Entity data comes from the map's entity lumps (entityValues). Hull
// positions are world space: the model's PHYS hull vertices moved by the
// entity's origin, angles and scales (placedPoint).

// WorldZoneKinds maps the entity classes the radar draws to zone kinds.
var WorldZoneKinds = map[string]string{"func_bomb_target": "bombsite", "func_buyzone": "buyzone"}

// WorldZone is one zone entity: its kind (a WorldZoneKinds value) and the
// world-space vertices of each convex hull of its physics model.
type WorldZone struct {
	Kind       string
	Targetname string
	Hulls      [][][3]float64
}

// WorldSpawns returns the origins of both teams' spawn entities, in entity
// order. An origin is a list of three numbers or, on some maps, a string of
// three numbers. Entities without an origin are skipped.
func WorldSpawns(cs2, mapName string) ([][3]float64, error) {
	lumps, err := entityValues(cs2, mapName)
	if err != nil {
		return nil, err
	}
	var out [][3]float64
	for _, vals := range lumps {
		for _, vs := range vals {
			class, _ := vs["classname"].(string)
			if class != "info_player_terrorist" && class != "info_player_counterterrorist" {
				continue
			}
			if o, ok := spawnOrigin(vs["origin"]); ok {
				out = append(out, o)
			}
		}
	}
	return out, nil
}

// spawnOrigin reads an origin given as a list or as a text of three numbers.
func spawnOrigin(v any) ([3]float64, bool) {
	if s, ok := v.(string); ok {
		var o [3]float64
		n, err := fmt.Sscan(s, &o[0], &o[1], &o[2])
		return o, err == nil && n == 3
	}
	return vec3Value(v)
}

// WorldZones returns the bombsite and buy zone entities of the map, with
// their hulls in world space. Zones whose targetname contains "2v2" are
// left out (boxes made for another game mode). A zone without a model has
// no hulls. The map's archive and the shared archive are both read for the
// models.
func WorldZones(cs2, mapName string) ([]WorldZone, error) {
	lumps, err := entityValues(cs2, mapName)
	if err != nil {
		return nil, err
	}
	var out []WorldZone
	var mv, shared *vpk
	var v chainedVPK
	cache := map[string][][][3]float64{}
	for _, vals := range lumps {
		for _, vs := range vals {
			class, _ := vs["classname"].(string)
			kind, ok := WorldZoneKinds[class]
			if !ok {
				continue
			}
			target, _ := vs["targetname"].(string)
			if strings.Contains(target, "2v2") {
				continue
			}
			z := WorldZone{Kind: kind, Targetname: target}
			model, _ := vs["model"].(string)
			model = strings.ReplaceAll(model, "\\", "/")
			if strings.HasSuffix(model, ".vmdl") {
				if mv == nil {
					if mv, err = openVPK(filepath.Join(cs2, "maps", mapName+".vpk")); err != nil {
						return nil, fmt.Errorf("zones: %w", err)
					}
					defer mv.close()
					if shared, err = openVPK(filepath.Join(cs2, "pak01_dir.vpk")); err != nil {
						return nil, fmt.Errorf("zones: %w", err)
					}
					defer shared.close()
					v = chainedVPK{mv, shared}
				}
				hulls, ok := cache[model]
				if !ok {
					if hulls, err = modelHullVertices(v, strings.TrimSuffix(model, "_c")); err != nil {
						return nil, fmt.Errorf("zones: %s: %w", model, err)
					}
					cache[model] = hulls
				}
				tf := placement(vs)
				for _, h := range hulls {
					var w [][3]float64
					for _, p := range h {
						w = append(w, placedPoint(tf, source2.Vec3{float32(p[0]), float32(p[1]), float32(p[2])}))
					}
					z.Hulls = append(z.Hulls, w)
				}
			}
			out = append(out, z)
		}
	}
	return out, nil
}

// modelHullVertices returns the model-local vertices of each convex hull of
// its PHYS block.
func modelHullVertices(v resourceReader, model string) ([][][3]float64, error) {
	data, found, err := v.read(model + "_c")
	if err != nil || !found {
		return nil, fmt.Errorf("read model: found=%v err=%v", found, err)
	}
	blocks, err := source2.ParseResource(data)
	if err != nil {
		return nil, err
	}
	phys, ok := source2.FindBlock(blocks, "PHYS")
	if !ok {
		return nil, fmt.Errorf("no PHYS block")
	}
	kv, err := source2.Decode(phys)
	if err != nil {
		return nil, err
	}
	hulls, _, err := source2.PhysicsShapes(kv)
	if err != nil {
		return nil, err
	}
	var out [][][3]float64
	for _, h := range hulls {
		var vs [][3]float64
		for _, p := range h.Vertices {
			vs = append(vs, [3]float64{float64(p[0]), float64(p[1]), float64(p[2])})
		}
		out = append(out, vs)
	}
	return out, nil
}

// LevelZRange returns the heights [lo, hi) of the ground of one level, from
// the overview's verticalsections (radar/maps.py z_range): the section whose
// name, with "default" read as "upper", is the level. A map with no such
// section gets an unbounded range.
func LevelZRange(sections []Section, level string) (lo, hi float64) {
	for _, s := range sections {
		name := s.Name
		if name == "default" {
			name = "upper"
		}
		if name == level {
			return s.ZMin, s.ZMax
		}
	}
	return -1e9, 1e9
}

// WorldNav reads maps/<map>.nav from the map's archive (the polygons and
// corners the radar needs; see source2.ParseNav).
func WorldNav(cs2, mapName string) (*source2.NavMesh, error) {
	mv, err := openVPK(filepath.Join(cs2, "maps", mapName+".vpk"))
	if err != nil {
		return nil, fmt.Errorf("nav: %w", err)
	}
	defer mv.close()
	data, found, err := mv.read("maps/" + mapName + ".nav")
	if err != nil || !found {
		return nil, fmt.Errorf("nav: maps/%s.nav: found=%v err=%v", mapName, found, err)
	}
	return source2.ParseNav(data)
}
