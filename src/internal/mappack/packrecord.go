package mappack

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// A map pack is stored in the database, not as a meta.json file (owner ruling, 2026-12-09: no
// free-floating data files). Extraction builds one PackRecord per map: the manifest's fields as
// their JSON documents (models.MapPack) and the map's zones (the extracted zone set). The record
// is returned to the caller, which writes it into the store after the run is promoted.
// The served /api/mappack/<map>/meta.json is assembled from those two by ManifestJSON.

// PackRecord is one extracted map pack as the store keeps it.
type PackRecord struct {
	Pack  models.MapPack
	Zones []models.Zone
	// Skipped counts the zones without an outline (ZonesFromPlaces), which the extracted set omits.
	Skipped int
}

// ExtractorVersion is the version of the pack EXTRACTOR that wrote a record.
// Bump it whenever extraction changes what a pack holds — a new manifest
// field, a different transform, another hull rule — so a pack written by an
// older extractor is surfaced as stale (models.MapState, the map-content
// notice) instead of silently serving the old shape. It travels on the
// record's Pack (models.MapPack.ExtractorVersion, the map_packs row) and is
// read back by LibraryService.mapPackState.
//
// A legacy meta.json pack (ReadLegacyPack) predates version tracking and is
// stored as 0: older than every extractor, so it reads as stale and asks for
// a re-read of the CS2 data.
//
// v2 (2026-12-14): a pack now carries the map's square logo (logo.svg,
// extracted beside radar.png and loading.png — see maplogo.go). A pack the
// v1 extractor wrote has no logo, so it reads stale and the notice asks for
// a re-read of the CS2 data, which writes it; that re-read is also what
// clears the stale state on an existing install.
const ExtractorVersion = 2

// recordFromMeta turns one map's extracted manifest into its record. The manifest's places become
// the zones — after dedupPlaceNames gives every duplicated place name its own form (the radar
// center through the transform picks which member keeps the name); every other field is kept as its
// JSON document. absent fields stay "".
func recordFromMeta(mapName string, meta packMeta, extractedAt time.Time) (PackRecord, error) {
	pack := models.MapPack{Map: mapName, ExtractedAt: extractedAt, ExtractorVersion: ExtractorVersion}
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
	center, centerOK := packCenter(meta)
	dedupPlaceNames(meta.Places, center, centerOK)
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
	rec, err := recordFromMeta(filepath.Base(mapDir), meta, fi.ModTime())
	if err != nil {
		return PackRecord{}, err
	}
	// A legacy pack predates extractor version tracking: 0 is older than
	// every extractor, so it reads as stale and asks for a re-read (see
	// ExtractorVersion).
	rec.Pack.ExtractorVersion = 0
	return rec, nil
}
