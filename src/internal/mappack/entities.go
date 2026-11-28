package mappack

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/ChristianWSmith/spectra/internal/source2"
)

// EntityPoint is one map entity's class and world origin (Hammer units).
type EntityPoint struct {
	Class  string
	Origin [3]float64
}

// Place is one env_cs_place entity: a named map zone (e.g. "BombsiteA") and
// its world origin (Hammer units). PlaceName is the raw place_name key; use
// DisplayPlaceName with PlaceNames for the localised label. Model, Angles and
// Scales place the zone's physics hull (see PlaceHulls); Scales defaults to
// 1,1,1 and Angles to zero.
type Place struct {
	PlaceName string
	Origin    [3]float64
	Model     string
	Angles    [3]float64
	Scales    [3]float64
}

// EntityOrigins reads the map's entity lump (maps/<map>/entities/*.vents_c) and
// returns every entity's classname and origin. Used for analysis (doors and other
// interactable geometry), not for collision.
func EntityOrigins(cs2, mapName string) ([]EntityPoint, error) {
	vals, err := entityValues(cs2, mapName)
	if err != nil {
		return nil, err
	}
	var out []EntityPoint
	for _, vs := range vals {
		class, _ := vs["classname"].(string)
		o, ok := vec3Value(vs["origin"])
		if !ok {
			continue
		}
		out = append(out, EntityPoint{Class: class, Origin: o})
	}
	return out, nil
}

// EntityPlaces returns every env_cs_place entity of the map in lump order,
// with its place_name and origin. Entities without a valid origin are
// skipped, matching EntityOrigins. A map with no zones yields a nil slice.
func EntityPlaces(cs2, mapName string) ([]Place, error) {
	vals, err := entityValues(cs2, mapName)
	if err != nil {
		return nil, err
	}
	var out []Place
	for _, vs := range vals {
		if class, _ := vs["classname"].(string); class != "env_cs_place" {
			continue
		}
		o, ok := vec3Value(vs["origin"])
		if !ok {
			continue
		}
		name, _ := vs["place_name"].(string)
		model, _ := vs["model"].(string)
		out = append(out, Place{
			PlaceName: name,
			Origin:    o,
			Model:     strings.TrimSuffix(model, "_c"),
			Angles:    vec3Of(vs["angles"], [3]float64{}),
			Scales:    vec3Of(vs["scales"], [3]float64{1, 1, 1}),
		})
	}
	return out, nil
}

// entityValues decodes the map's entity lump and returns each entity's
// key values (the keyValues3Data "values" object), in lump order.
func entityValues(cs2, mapName string) ([]map[string]any, error) {
	v, err := openVPK(filepath.Join(cs2, "maps", mapName+".vpk"))
	if err != nil {
		return nil, err
	}
	defer v.close()
	names := v.names("maps/"+mapName+"/entities/", ".vents_c")
	if len(names) == 0 {
		return nil, fmt.Errorf("entities: %s has no entity lump", mapName)
	}
	data, found, err := v.read(names[0])
	if err != nil || !found {
		return nil, fmt.Errorf("entities: read %s: %v", names[0], err)
	}
	blocks, err := source2.ParseResource(data)
	if err != nil {
		return nil, err
	}
	dataBlock, ok := source2.FindBlock(blocks, "DATA")
	if !ok {
		return nil, fmt.Errorf("entities: no DATA block")
	}
	kv, err := source2.Decode(dataBlock)
	if err != nil {
		return nil, err
	}
	root, _ := kv.Root.(map[string]any)
	ents, _ := root["m_entityKeyValues"].([]any)
	out := make([]map[string]any, 0, len(ents))
	for _, e := range ents {
		em, _ := e.(map[string]any)
		kvd, _ := em["keyValues3Data"].(map[string]any)
		vals, _ := kvd["values"].(map[string]any)
		out = append(out, vals)
	}
	return out, nil
}

// vec3Value reads a three-number array value from an entity's key values.
func vec3Value(v any) ([3]float64, bool) {
	arr, ok := v.([]any)
	if !ok || len(arr) != 3 {
		return [3]float64{}, false
	}
	var out [3]float64
	for i, c := range arr {
		f, ok := c.(float64)
		if !ok {
			return [3]float64{}, false
		}
		out[i] = f
	}
	return out, true
}
