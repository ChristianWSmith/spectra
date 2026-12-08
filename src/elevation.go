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

// elevationCache keeps each map's elevation document in memory, keyed by its
// floor file hash and spot set (floorlearn.Cache).
var elevationCache floorlearn.Cache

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
	serveElevation(w, r, mapName, data.RenderGeometryDir(), st, &elevationCache)
}

// serveElevation is handleElevation's body with the render-geometry directory,
// the store and the cache injected (parameters for tests).
func serveElevation(w http.ResponseWriter, r *http.Request, mapName, dir string, st *store.Store, cache *floorlearn.Cache) {
	if r.Method != http.MethodGet || !validPackName(mapName) {
		http.NotFound(w, r)
		return
	}
	f, hash, err := floorlearn.LoadFloors(floorlearn.FloorsPath(dir, mapName))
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
	doc, err := cache.Elevation(mapName, f, hash, spots)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Length", strconv.Itoa(len(doc)))
	if _, err := w.Write(doc); err != nil {
		log.Printf("elevation: write: %v", err)
	}
}
