package floorlearn

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"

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
//
// PRE-RELEASE FREEZE (owner, 2026-12-14): frozen at 1 until the first release — NO
// contract version is ever bumped pre-release (developer data is disposable; wipe and
// re-import instead of declaring staleness). After 1.0, bump it when the document's
// bytes would change for the same floor file and spots.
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

// ElevationKey identifies one elevation document: the floor file hash, the spot set and
// ElevationBuildVersion. The stored document (store.FloorElevation) is current only while
// its key equals this one; the read serves it and never builds one.
func ElevationKey(floorHash string, spots []store.FloorSpot) string {
	h := sha256.New()
	_, _ = fmt.Fprintf(h, "elevation build version %d\n", ElevationBuildVersion)
	h.Write([]byte(floorHash))
	for _, sp := range spots {
		_, _ = fmt.Fprintf(h, "\n%s %v %v %v", sp.Map, sp.X, sp.Y, sp.Z)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// StoreElevation builds one map's elevation document from its floor file and spots and
// stores it under ElevationKey, unless the stored document already carries that key. It is
// the learner's write (Service.Pass): the elevation read serves the row and never builds.
func StoreElevation(st *store.Store, mapName string, f *floors.File, floorHash string) error {
	spots, err := st.FloorSpots(mapName)
	if err != nil {
		return err
	}
	key := ElevationKey(floorHash, spots)
	if _, ok, err := st.FloorElevation(mapName, key); err != nil || ok {
		return err
	}
	doc, err := BuildElevation(f, spots)
	if err != nil {
		return err
	}
	return st.SetFloorElevation(mapName, key, doc)
}

// elevationDoc is the JSON shape of one map's elevation.
type elevationDoc struct {
	Cell    uint32 `json:"cell"`
	OffX    int32  `json:"offX"`
	OffY    int32  `json:"offY"`
	Columns []any  `json:"columns"`
}

// BuildElevation builds the elevation document: the confirmed heights of each column, filtered
// to the columns with a crouch-height separation (the rule the stored document and the replay
// stream both carry).
func BuildElevation(f *floors.File, spots []store.FloorSpot) ([]byte, error) {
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
