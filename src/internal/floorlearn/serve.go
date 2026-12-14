package floorlearn

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sync"

	"github.com/ChristianWSmith/spectra/internal/floors"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// separation is the vertical gap (world units) at which two confirmed heights
// in one column make a level change worth showing: a full crouch height.
const separation = floors.CrouchHeight

// ElevationBuildVersion is the manual code version of the elevation document
// (buildElevation: the confirmed-floor filter, the heights and the separation
// rule). Bump it when the document's bytes would change for the same floor file
// and spots. The replay analysis stream folds it into its fingerprint (the
// stream carries the document), so a bump makes every stored stream stale.
const ElevationBuildVersion = 1

// LoadFloors reads a floor file and returns it with the SHA-256 of its bytes.
// os.ErrNotExist (wrapped) when the map has no floor file.
func LoadFloors(path string) (*floors.File, string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, "", err
	}
	f, err := floors.Decode(data)
	if err != nil {
		return nil, "", err
	}
	sum := sha256.Sum256(data)
	return f, hex.EncodeToString(sum[:]), nil
}

// Cache holds one elevation document per map. Each entry is keyed by the
// floor file hash and the spot set, so a repeat open is served from memory and
// any change to either rebuilds it.
type Cache struct {
	mu      sync.Mutex
	entries map[string]cacheEntry
}

type cacheEntry struct {
	key string
	doc []byte
}

// Elevation returns the elevation document for one map: the columns whose
// confirmed heights include two neighbouring heights at least a crouch height
// apart, each with its confirmed heights ascending, rounded to 0.1 units.
//
//	{"cell":16,"offX":8,"offY":8,"columns":[[gx,gy,[z,...]],...]}
//
// A column's centre is (gx*cell+offX, gy*cell+offY).
func (c *Cache) Elevation(mapName string, f *floors.File, floorHash string, spots []store.FloorSpot) ([]byte, error) {
	key := spotsKey(floorHash, spots)
	c.mu.Lock()
	defer c.mu.Unlock()
	if e, ok := c.entries[mapName]; ok && e.key == key {
		return e.doc, nil
	}
	doc, err := buildElevation(f, spots)
	if err != nil {
		return nil, err
	}
	if c.entries == nil {
		c.entries = make(map[string]cacheEntry)
	}
	c.entries[mapName] = cacheEntry{key: key, doc: doc}
	return doc, nil
}

// spotsKey identifies one (floor file, spot set) pair.
func spotsKey(floorHash string, spots []store.FloorSpot) string {
	h := sha256.New()
	h.Write([]byte(floorHash))
	for _, sp := range spots {
		_, _ = fmt.Fprintf(h, "\n%s %v %v %v", sp.Map, sp.X, sp.Y, sp.Z)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// elevationDoc is the JSON shape of one map's elevation.
type elevationDoc struct {
	Cell    uint32 `json:"cell"`
	OffX    int32  `json:"offX"`
	OffY    int32  `json:"offY"`
	Columns []any  `json:"columns"`
}

func buildElevation(f *floors.File, spots []store.FloorSpot) ([]byte, error) {
	confirmed := Confirmed(f, spots)
	doc := elevationDoc{Cell: f.Cell, OffX: f.OffX, OffY: f.OffY, Columns: []any{}}
	for _, col := range f.Columns {
		var zs []float64
		for i, h := range col.Heights {
			if confirmed[col.Floors[i]] {
				zs = append(zs, round01(float64(h)/100))
			}
		}
		if !hasSeparation(zs) {
			continue
		}
		doc.Columns = append(doc.Columns, []any{col.GX, col.GY, zs})
	}
	return json.Marshal(doc)
}

// hasSeparation reports whether two neighbouring heights (ascending) are at
// least separation apart.
func hasSeparation(zs []float64) bool {
	for i := 1; i < len(zs); i++ {
		if zs[i]-zs[i-1] >= separation {
			return true
		}
	}
	return false
}

// round01 rounds to 0.1 world units, the precision the contract states.
func round01(z float64) float64 {
	return math.Round(z*10) / 10
}

// FloorsPath returns the floor file path for a map in dir.
func FloorsPath(dir, mapName string) string {
	return filepath.Join(dir, mapName+".floors")
}
