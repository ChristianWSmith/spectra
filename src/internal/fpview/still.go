package fpview

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/ChristianWSmith/spectra/internal/budget"
	"github.com/ChristianWSmith/spectra/internal/mappack"
	"github.com/ChristianWSmith/spectra/internal/source2"
)

// maxCachedStills bounds the in-memory PNG cache (about 1 MB each at 1280x720).
const maxCachedStills = 64

// errRenderAborted is the outcome of a flight whose leader never returned
// (a panic); followers see it instead of a zero Result.
var errRenderAborted = errors.New("utility still: render aborted")

// Result is one rendered still. Textured reports whether the frame shows
// decoded base-colour textures; it is false when the CS2 install (the texture
// source) is absent, or when no material could be decoded.
type Result struct {
	PNG      []byte
	Textured bool
}

// Service renders and caches throw stills.
//
// Locking: mu guards only the bookkeeping (the still cache, the in-flight
// renders, and the current world's reference count). It is never held across
// a render, a world load or an encode, so a cache hit never waits behind a
// render. Each render takes one work token from Budget before any geometry is
// loaded or drawn, and every concurrent render of a map reads the same shared,
// read-only world.
//
// The current map's world is held in memory; a map switch retires the old
// world, which is closed once no render still reads it. Stills are cached per
// map and camera, in memory only.
type Service struct {
	// RenderDir is the directory of the extracted <map>.render files; it is
	// the untextured fallback's geometry source.
	RenderDir string
	// CS2Dir returns the install's game/csgo directory, or "" when the install
	// is absent. Nil means always absent.
	CS2Dir func() string
	// Budget is the machine-wide work-token pool; each render takes one token
	// before any geometry is loaded or drawn. Nil is unbudgeted (the test seam).
	Budget *budget.Budget

	// renders counts renders actually performed (cache hits and singleflight
	// followers do not count). Tests read it.
	renders atomic.Int64

	mu      sync.Mutex
	stills  map[string]Result
	order   []string
	flights map[string]*flight // in-flight renders by still key
	cur     *world             // the current map's world (nil until first use)
	loading chan struct{}      // closed when the in-progress world load ends
}

// flight is one in-progress render. done closes after res and err are final.
type flight struct {
	done chan struct{}
	res  Result
	err  error
}

// world is one map's geometry as a scene. refs counts renders reading it; a
// world replaced by another map is retired and closed when refs reaches zero.
type world struct {
	name    string
	scene   Scene
	close   func()
	refs    int
	retired bool
}

// release closes the world's archive handles once. Callers hold Service.mu.
func (w *world) release() {
	if w.close != nil {
		w.close()
		w.close = nil
	}
}

// NewService returns a still renderer over the render directory and the CS2
// install lookup.
func NewService(renderDir string, cs2Dir func() string) *Service {
	return &Service{RenderDir: renderDir, CS2Dir: cs2Dir, stills: map[string]Result{}, flights: map[string]*flight{}}
}

// Still renders (or returns the cached) still of mapName from the camera. The
// returned PNG is 1280x720. Concurrent calls for the same camera share one
// render (singleflight). ctx aborts a render between mesh iterations and while
// waiting for a work token; an aborted render is not cached, and a waiter
// whose leader was aborted renders the still itself.
func (s *Service) Still(ctx context.Context, mapName string, cam Camera) (Result, error) {
	key := stillKey(mapName, cam)
	for {
		s.mu.Lock()
		if r, ok := s.stills[key]; ok {
			s.mu.Unlock()
			return r, nil
		}
		if f, ok := s.flights[key]; ok {
			s.mu.Unlock()
			select {
			case <-f.done:
			case <-ctx.Done():
				return Result{}, ctx.Err()
			}
			if isCtxErr(f.err) && ctx.Err() == nil {
				continue // the leader's request went away; render it here
			}
			return f.res, f.err
		}
		f := &flight{done: make(chan struct{}), err: errRenderAborted}
		s.flights[key] = f
		s.mu.Unlock()
		return s.lead(ctx, key, f, mapName, cam)
	}
}

// lead runs the render for a flight this caller owns. The deferred step
// publishes the outcome to followers and caches it only on success, so a
// cancelled or failed render is never cached and a panic still wakes waiters.
func (s *Service) lead(ctx context.Context, key string, f *flight, mapName string, cam Camera) (Result, error) {
	defer func() {
		s.mu.Lock()
		delete(s.flights, key)
		if f.err == nil {
			s.store(key, f.res)
		}
		s.mu.Unlock()
		close(f.done)
	}()
	f.res, f.err = s.render(ctx, mapName, cam)
	return f.res, f.err
}

// isCtxErr reports whether err is a context cancellation or deadline.
func isCtxErr(err error) bool {
	return errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}

// render draws one still. It takes one work token before any geometry is
// loaded (token before compute, the lock order), then reads the shared world
// with no lock held. The caller holds no lock.
func (s *Service) render(ctx context.Context, mapName string, cam Camera) (Result, error) {
	job, ok := s.Budget.Acquire(ctx.Done(), "still", "")
	if !ok {
		return Result{}, ctx.Err()
	}
	defer job.Release()
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	w, err := s.acquireWorld(mapName)
	if err != nil {
		return Result{}, err
	}
	defer s.releaseWorld(w)

	s.renders.Add(1)
	img, st, err := RenderContext(ctx, w.scene, cam)
	if err != nil {
		return Result{}, err
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	png, err := EncodePNG(img)
	if err != nil {
		return Result{}, fmt.Errorf("utility still: encode: %w", err)
	}
	return Result{PNG: png, Textured: st.TexturedTriangles > 0}, nil
}

// store caches a still, evicting the oldest past maxCachedStills. Caller holds mu.
func (s *Service) store(key string, r Result) {
	if len(s.order) >= maxCachedStills {
		delete(s.stills, s.order[0])
		s.order = s.order[1:]
	}
	s.stills[key] = r
	s.order = append(s.order, key)
}

// acquireWorld returns mapName's world with one reference taken. The first
// caller for a map loads it (outside mu); concurrent callers wait for that
// load and share it. Loads run one at a time, so a map switch never holds two
// copies of the same map's geometry.
func (s *Service) acquireWorld(mapName string) (*world, error) {
	s.mu.Lock()
	for {
		if s.cur != nil && s.cur.name == mapName {
			s.cur.refs++
			w := s.cur
			s.mu.Unlock()
			return w, nil
		}
		if s.loading != nil {
			done := s.loading
			s.mu.Unlock()
			<-done
			s.mu.Lock()
			continue
		}
		done := make(chan struct{})
		s.loading = done
		s.mu.Unlock()

		w, err := s.loadWorld(mapName)

		s.mu.Lock()
		s.loading = nil
		close(done)
		if err != nil {
			s.mu.Unlock()
			return nil, err
		}
		if old := s.cur; old != nil {
			old.retired = true
			if old.refs == 0 {
				old.release()
			}
		}
		w.refs = 1
		s.cur = w
		s.mu.Unlock()
		return w, nil
	}
}

// releaseWorld drops one reference, closing a retired world when none remain.
func (s *Service) releaseWorld(w *world) {
	s.mu.Lock()
	defer s.mu.Unlock()
	w.refs--
	if w.retired && w.refs == 0 {
		w.release()
	}
}

// loadWorld builds mapName's geometry as a scene, with no lock held. The CS2
// install is the textured source: its full world (UV0 and material ids) is
// loaded with the production extraction. When the install is absent, or the
// load fails, the map's .render file is drawn untextured instead.
func (s *Service) loadWorld(mapName string) (*world, error) {
	cs2 := ""
	if s.CS2Dir != nil {
		cs2 = s.CS2Dir()
	}
	if cs2 != "" {
		w, err := mappack.LoadRenderWorld(cs2, mapName)
		if err == nil {
			return &world{
				name:  mapName,
				scene: Scene{Meshes: w.Meshes, Mats: w.Mats, Names: w.Table, Texture: w.Texture},
				close: w.Close,
			}, nil
		}
		log.Printf("utility still: textures unavailable for %s, rendering untextured: %v", mapName, err)
	}
	meshes, err := readRenderFile(s.RenderDir, mapName)
	if err != nil {
		return nil, err
	}
	return &world{name: mapName, scene: Scene{Meshes: meshes}}, nil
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
	b.WriteByte('|')
	b.WriteString(f(cam.EyeZ))
	return b.String()
}
