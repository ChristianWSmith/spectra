package main

import (
	"errors"
	"log"
	"net/http"
	"os"
	"strconv"
	"sync/atomic"

	"github.com/ChristianWSmith/spectra/internal/data"
	"github.com/ChristianWSmith/spectra/internal/floorlearn"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// elevationStore is the store the elevation route reads the confirmed floor
// spots from. main sets it once the store is open; nil answers 503.
var elevationStore atomic.Pointer[store.Store]

// handleElevation serves one map's confirmed elevation:
//
//	/api/elevation/<map>   {"cell":16,"offX":n,"offY":n,"columns":[[gx,gy,[z,...]],...]}
//
// Only confirmed heights are listed, ascending, and only columns where two
// neighbouring confirmed heights are at least a crouch height apart. The map
// name passes the pack route's [a-z0-9_]+ validation. 404 when the map has no
// floor file. No HTTP caching: the document is rebuilt only when its inputs
// change.
func handleElevation(w http.ResponseWriter, r *http.Request, mapName string) {
	st := elevationStore.Load()
	if st == nil {
		http.Error(w, "elevation: the store is not open", http.StatusServiceUnavailable)
		return
	}
	serveElevation(w, r, mapName, data.RenderGeometryDir(), st)
}

// serveElevation is handleElevation's body with the render-geometry directory and
// the store injected (parameters for tests). It serves the stored document (the
// floor learner's build, store.FloorElevation) while its key matches the floor file
// and spots; otherwise the document is behind and the read answers 503 rather than
// building one.
func serveElevation(w http.ResponseWriter, r *http.Request, mapName, dir string, st *store.Store) {
	if r.Method != http.MethodGet || !validPackName(mapName) {
		http.NotFound(w, r)
		return
	}
	_, hash, err := floorlearn.LoadFloors(floorlearn.FloorsPath(dir, mapName))
	if errors.Is(err, os.ErrNotExist) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	spots, err := st.FloorSpots(mapName)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	doc, ok, err := st.FloorElevation(mapName, floorlearn.ElevationKey(hash, spots))
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if !ok {
		http.Error(w, "elevation: behind — the floor learner has not built this map's document yet", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Length", strconv.Itoa(len(doc)))
	if _, err := w.Write(doc); err != nil {
		log.Printf("elevation: write: %v", err)
	}
}
