package main

import (
	"errors"
	"io/fs"
	"log"
	"math"
	"net/http"
	"strconv"

	"github.com/ChristianWSmith/spectra/internal/fpview"
)

// handleUtilityStill serves one throw's first-person still, a one-time
// rendered 3D world view from the thrower's eye (a still, not a replay):
//
//	/api/utility-still/<map>?x=&y=&z=&yaw=&pitch=&crouched=
//
// x, y, z are the throw's stored feet origin (grenade_throw detail_json
// pos[0..2]); yaw and pitch are detail_json ang[1] and ang[0] in the stored
// convention (pitch positive looks down). crouched is 1 or true when the
// thrower was crouched; the stored row does not carry the posture, so it
// defaults to standing. The response is image/png at 1280x720 with
// X-Utility-Still-Textured: true|false (false when the CS2 install was absent
// and the map's .render file was drawn untextured). Stills are cached in
// memory only. 404 when the map has no geometry, 400 on a bad query.
func handleUtilityStill(svc *fpview.Service, w http.ResponseWriter, r *http.Request, mapName string) {
	if r.Method != http.MethodGet {
		http.NotFound(w, r)
		return
	}
	if !validPackName(mapName) {
		http.NotFound(w, r)
		return
	}
	q := r.URL.Query()
	var cam fpview.Camera
	for _, f := range []struct {
		key string
		dst *float64
	}{
		{"x", &cam.Feet[0]},
		{"y", &cam.Feet[1]},
		{"z", &cam.Feet[2]},
		{"yaw", &cam.Yaw},
		{"pitch", &cam.Pitch},
	} {
		v, err := strconv.ParseFloat(q.Get(f.key), 64)
		if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || math.Abs(v) > 1e6 {
			http.Error(w, "utility still: "+f.key+" must be a finite number", http.StatusBadRequest)
			return
		}
		*f.dst = v
	}
	if c := q.Get("crouched"); c != "" {
		crouched, err := strconv.ParseBool(c)
		if err != nil {
			http.Error(w, "utility still: crouched must be a boolean", http.StatusBadRequest)
			return
		}
		cam.Crouched = crouched
	}

	res, err := svc.Still(r.Context(), mapName, cam)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			http.NotFound(w, r)
			return
		}
		log.Printf("utility still: %s: %v", mapName, err)
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Content-Length", strconv.Itoa(len(res.PNG)))
	w.Header().Set("Cache-Control", "private, max-age=3600")
	if res.Textured {
		w.Header().Set("X-Utility-Still-Textured", "true")
	} else {
		w.Header().Set("X-Utility-Still-Textured", "false")
	}
	_, _ = w.Write(res.PNG)
}
