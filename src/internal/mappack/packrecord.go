package mappack

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// A map pack is stored in the database, not as a meta.json file (owner ruling, 2026-12-09: no
// free-floating data files). Extraction builds one PackRecord per map: the manifest's fields as
// their JSON documents (models.MapPack) and the map's zones (the extracted zone set). The record
// is delivered through the registered sink (SetMapPackSink); the store writes the row and the set.
// The served /api/mappack/<map>/meta.json is assembled from those two by ManifestJSON.

// PackRecord is one extracted map pack as the store keeps it.
type PackRecord struct {
	Pack  models.MapPack
	Zones []models.Zone
	// Skipped counts the zones without an outline (ZonesFromPlaces), which the extracted set omits.
	Skipped int
}

// recordFromMeta turns one map's extracted manifest into its record. The manifest's places become
// the zones; every other field is kept as its JSON document. absent fields stay "".
func recordFromMeta(mapName string, meta packMeta, extractedAt time.Time) (PackRecord, error) {
	pack := models.MapPack{Map: mapName, ExtractedAt: extractedAt}
	var err error
	if pack.Radar, err = jsonDoc("radar", meta.Radar); err != nil {
		return PackRecord{}, err
	}
	if meta.Transform != nil {
		if pack.Transform, err = jsonDoc("transform", meta.Transform); err != nil {
			return PackRecord{}, err
		}
	}
	if pack.Sites, err = jsonDoc("sites", meta.Sites); err != nil {
		return PackRecord{}, err
	}
	if pack.Spawns, err = jsonDoc("spawns", meta.Spawns); err != nil {
		return PackRecord{}, err
	}
	if len(meta.Layers) > 0 {
		if pack.Layers, err = jsonDoc("layers", meta.Layers); err != nil {
			return PackRecord{}, err
		}
	}
	if pack.Source, err = jsonDoc("source", meta.Source); err != nil {
		return PackRecord{}, err
	}
	zones, skipped := ZonesFromPlaces(meta.Places)
	return PackRecord{Pack: pack, Zones: zones, Skipped: skipped}, nil
}

func jsonDoc(field string, v any) (string, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return "", fmt.Errorf("map pack %s: encode: %w", field, err)
	}
	return string(raw), nil
}

// servedManifest is the /api/mappack/<map>/meta.json document. Its fields and their order are the
// pack contract's (packMeta); the one difference is the place entries, which carry no origin: the
// extracted zone set keeps a zone's outline, planes and centroid, not its entity origin, and no
// consumer of the served pack reads origin (the centroid, which the extractor always writes, is
// the zone's position).
type servedManifest struct {
	Radar     *packRadar   `json:"radar,omitempty"`
	Transform *packXform   `json:"transform,omitempty"`
	Sites     packMarkers  `json:"sites"`
	Spawns    packMarkers  `json:"spawns"`
	Source    packSource   `json:"source"`
	Layers    []packLayer  `json:"layers,omitempty"`
	Places    []servedZone `json:"places,omitempty"`
}

// servedZone is one place entry of servedManifest (packPlace without origin).
type servedZone struct {
	Name      string       `json:"name"`
	Label     string       `json:"label"`
	Planes    [][4]float64 `json:"planes,omitempty"`
	Centroid  [3]float64   `json:"centroid"`
	Footprint [][2]float64 `json:"footprint,omitempty"`
}

// ManifestJSON assembles the served meta.json of a map from its pack record row and its extracted
// zone set, in the pack contract's shape, indented and newline-terminated like the file it replaces.
func ManifestJSON(p models.MapPack, zones []models.Zone) ([]byte, error) {
	var m servedManifest
	if err := unmarshalField(p.Radar, &m.Radar); err != nil {
		return nil, fmt.Errorf("map pack radar: %w", err)
	}
	if p.Transform != "" {
		if err := unmarshalField(p.Transform, &m.Transform); err != nil {
			return nil, fmt.Errorf("map pack transform: %w", err)
		}
	}
	if err := unmarshalField(p.Sites, &m.Sites); err != nil {
		return nil, fmt.Errorf("map pack sites: %w", err)
	}
	if err := unmarshalField(p.Spawns, &m.Spawns); err != nil {
		return nil, fmt.Errorf("map pack spawns: %w", err)
	}
	if err := unmarshalField(p.Source, &m.Source); err != nil {
		return nil, fmt.Errorf("map pack source: %w", err)
	}
	if p.Layers != "" {
		if err := unmarshalField(p.Layers, &m.Layers); err != nil {
			return nil, fmt.Errorf("map pack layers: %w", err)
		}
	}
	for _, z := range zones {
		sz := servedZone{Name: z.Name, Label: z.Label, Planes: z.Planes, Footprint: z.Polygon}
		if z.Centroid != nil {
			sz.Centroid = *z.Centroid
		}
		m.Places = append(m.Places, sz)
	}
	out, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(out, '\n'), nil
}

func unmarshalField(doc string, v any) error {
	return json.Unmarshal([]byte(doc), v)
}

// packSinkMu and packSink hold the registered map pack sink (the composition root wires the store
// writer, like the equipment price sink). Extraction hands each map's record to it through
// DeliverMapPack.
var (
	packSinkMu sync.Mutex
	packSink   func(rec PackRecord) error
)

// SetMapPackSink registers the map pack sink and returns the previous one (nil when none).
func SetMapPackSink(fn func(rec PackRecord) error) func(rec PackRecord) error {
	packSinkMu.Lock()
	defer packSinkMu.Unlock()
	prev := packSink
	packSink = fn
	return prev
}

// DeliverMapPack hands one map's record to the registered sink. No sink is an error: a pack that
// cannot be saved must be reported, never silently dropped.
func DeliverMapPack(rec PackRecord) error {
	packSinkMu.Lock()
	sink := packSink
	packSinkMu.Unlock()
	if sink == nil {
		return fmt.Errorf("map packs: no pack sink registered (wire SetMapPackSink where the store is opened)")
	}
	return sink(rec)
}

// legacyPackFile is the meta.json a pre-database extraction wrote beside a map's radar image. It is
// read once, by the startup import, and removed after its rows are saved.
const legacyPackFile = packMetaJSON

// ReadLegacyPack reads a map directory's legacy meta.json into its record (the startup import). The
// extraction time is the file's modification time, the only record of it a legacy pack has.
func ReadLegacyPack(mapDir string) (PackRecord, error) {
	path := filepath.Join(mapDir, legacyPackFile)
	raw, err := os.ReadFile(path)
	if err != nil {
		return PackRecord{}, err
	}
	var meta packMeta
	if err := json.Unmarshal(raw, &meta); err != nil {
		return PackRecord{}, fmt.Errorf("%s: %w", legacyPackFile, err)
	}
	fi, err := os.Stat(path)
	if err != nil {
		return PackRecord{}, err
	}
	return recordFromMeta(filepath.Base(mapDir), meta, fi.ModTime())
}
