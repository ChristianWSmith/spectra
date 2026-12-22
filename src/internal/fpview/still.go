package fpview

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/ChristianWSmith/spectra/internal/mappack"
	"github.com/ChristianWSmith/spectra/internal/source2"
)

// maxCachedStills bounds the in-memory PNG cache (about 1 MB each at 1280x720).
const maxCachedStills = 64

// Result is one rendered still. Textured reports whether the frame shows
// decoded base-colour textures; it is false when the CS2 install (the texture
// source) is absent, or when no material could be decoded.
type Result struct {
	PNG      []byte
	Textured bool
}

// Service renders and caches throw stills. The map's world is held in memory
// for the most recent map only (one map's archives open at a time); stills are
// cached per map and camera, in memory only.
type Service struct {
	// RenderDir is the directory of the extracted <map>.render files; it is
	// the untextured fallback's geometry source.
	RenderDir string
	// CS2Dir returns the install's game/csgo directory, or "" when the install
	// is absent. Nil means always absent.
	CS2Dir func() string

	mu     sync.Mutex
	loaded string // map whose geometry is in the fields below
	scene  Scene
	close  func()
	stills map[string]Result
	order  []string
}

// NewService returns a still renderer over the render directory and the CS2
// install lookup.
func NewService(renderDir string, cs2Dir func() string) *Service {
	return &Service{RenderDir: renderDir, CS2Dir: cs2Dir, stills: map[string]Result{}}
}

// Still renders (or returns the cached) still of mapName from the camera. The
// returned PNG is 1280x720.
func (s *Service) Still(mapName string, cam Camera) (Result, error) {
	key := stillKey(mapName, cam)
	s.mu.Lock()
	defer s.mu.Unlock()
	if r, ok := s.stills[key]; ok {
		return r, nil
	}
	if err := s.loadLocked(mapName); err != nil {
		return Result{}, err
	}
	img, st := Render(s.scene, cam)
	png, err := EncodePNG(img)
	if err != nil {
		return Result{}, fmt.Errorf("utility still: encode: %w", err)
	}
	r := Result{PNG: png, Textured: st.TexturedTriangles > 0}
	s.store(key, r)
	return r, nil
}

// store caches a still, evicting the oldest past maxCachedStills.
func (s *Service) store(key string, r Result) {
	if len(s.order) >= maxCachedStills {
		delete(s.stills, s.order[0])
		s.order = s.order[1:]
	}
	s.stills[key] = r
	s.order = append(s.order, key)
}

// loadLocked makes mapName's geometry the current scene. The CS2 install is
// the textured source: its full world (UV0 and material ids) is loaded with
// the production extraction. When the install is absent, or the load fails,
// the map's .render file is drawn untextured instead.
func (s *Service) loadLocked(mapName string) error {
	if s.loaded == mapName {
		return nil
	}
	if s.close != nil {
		s.close()
		s.close = nil
	}
	s.loaded = ""
	s.scene = Scene{}

	cs2 := ""
	if s.CS2Dir != nil {
		cs2 = s.CS2Dir()
	}
	if cs2 != "" {
		w, err := mappack.LoadRenderWorld(cs2, mapName)
		if err == nil {
			s.scene = Scene{Meshes: w.Meshes, Mats: w.Mats, Names: w.Table, Texture: w.Texture}
			s.close = w.Close
			s.loaded = mapName
			return nil
		}
		log.Printf("utility still: textures unavailable for %s, rendering untextured: %v", mapName, err)
	}
	meshes, err := readRenderFile(s.RenderDir, mapName)
	if err != nil {
		return err
	}
	s.scene = Scene{Meshes: meshes}
	s.loaded = mapName
	return nil
}

// readRenderFile reads a map's .render file (positions and triangles, no UVs,
// no material ids): the untextured fallback's geometry.
func readRenderFile(dir, mapName string) ([]source2.Mesh, error) {
	path := filepath.Join(dir, mapName+".render")
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("utility still: %w (extract the CS2 assets)", err)
	}
	defer f.Close()
	meshes, err := source2.ReadMeshes(f)
	if err != nil {
		return nil, fmt.Errorf("utility still: %s: %w", path, err)
	}
	return meshes, nil
}

// stillKey is the cache key: the map and every camera input, formatted
// exactly (shortest round-trip form), so distinct cameras never collide.
func stillKey(mapName string, cam Camera) string {
	f := func(v float64) string { return strconv.FormatFloat(v, 'g', -1, 64) }
	var b strings.Builder
	b.WriteString(mapName)
	for _, v := range []float64{cam.Feet[0], cam.Feet[1], cam.Feet[2], cam.Yaw, cam.Pitch} {
		b.WriteByte('|')
		b.WriteString(f(v))
	}
	if cam.Crouched {
		b.WriteString("|c")
	}
	return b.String()
}
