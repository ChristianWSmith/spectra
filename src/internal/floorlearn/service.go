package floorlearn

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/ChristianWSmith/spectra/internal/asidecar"
	"github.com/ChristianWSmith/spectra/internal/budget"
	"github.com/ChristianWSmith/spectra/internal/floors"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// chunkFrames is how many sidecar frames one read decodes (a multiple of every
// sample stride, so the absolute frame numbers line up across chunks).
const chunkFrames = 8192

// Options wires the scanner to the app.
type Options struct {
	Store      *store.Store
	MatchesDir string // data.MatchesDir(): <dir>/<match id>/ holds a sidecar
	FloorsDir  string // data.RenderGeometryDir(): <dir>/<map>.floors
	Budget     *budget.Budget
	// Busy reports whether imports are running; the scan yields while it is
	// true. nil = never busy.
	Busy func() bool
	// Poll is how often a yielding scan re-checks Busy (default 500ms).
	Poll time.Duration
	// Republish is called once per map at the end of a pass that stored floor
	// spots on it, so the map's replay analysis streams (which carry the floors)
	// are republished. nil = nothing to republish.
	Republish func(mapName string) error
}

// Service scans matches against their map's floor file in the background: one
// goroutine, one match at a time, interruptible. Kick asks for a pass; a
// pass scans every match whose recorded scan key (ScanKey of its map's floor file
// hash) differs from the current one, or that has none.
type Service struct {
	o      Options
	kick   chan struct{}
	cancel context.CancelFunc
	done   chan struct{}
	mu     sync.Mutex // serializes passes (Pass may be called from tests)
}

// Start starts the background worker and queues the first pass.
func Start(o Options) *Service {
	if o.Poll <= 0 {
		o.Poll = 500 * time.Millisecond
	}
	ctx, cancel := context.WithCancel(context.Background())
	s := &Service{o: o, kick: make(chan struct{}, 1), cancel: cancel, done: make(chan struct{})}
	go s.loop(ctx)
	s.Kick()
	return s
}

// Kick asks for a pass. It never blocks; several kicks while a pass runs
// coalesce into one more pass.
func (s *Service) Kick() {
	select {
	case s.kick <- struct{}{}:
	default:
	}
}

// Close stops the worker and waits for the current match to stop.
func (s *Service) Close() {
	s.cancel()
	<-s.done
}

func (s *Service) loop(ctx context.Context) {
	defer close(s.done)
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.kick:
			if _, err := s.Pass(ctx); err != nil && ctx.Err() == nil {
				slog.Error("floorlearn: pass", "error", err)
			}
		}
	}
}

// Pass runs one scan pass and reports how many matches it scanned. It is what
// the worker runs on each kick; tests call it directly.
func (s *Service) Pass(ctx context.Context) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	matches, err := s.o.Store.MatchesByMap()
	if err != nil {
		return 0, err
	}
	hashes := map[string]string{}
	files := map[string]*floors.File{}
	scanned := 0
	changed := map[string]bool{} // maps whose spots a scan stored this pass
	// scannedByMap is each map's match ids whose scan (spots + hash, one op)
	// this pass stored: the tickets the elevation fence resolves before the
	// document is built from those spots (plan §4.4's floor chain).
	scannedByMap := map[string][]int64{}
	defer func() {
		// The learned spots (and the floor file) define the elevation document: store it
		// before the republish, so every reader finds it current.
		//
		// File side-effect audit (write-back plan §4.7, case 4, floor scan:
		// spots, then the elevation document): StoreElevation builds the
		// document from st.FloorSpots, a fenced read (store/fenced.go), so
		// it waits for the pending SaveFloorScan ops exactly as it waits for
		// their commits today — but a fence never FAILS on a dropped op, and
		// a document built on one would silently lack the spots it never
		// replaced. FenceFloorScans resolves this pass's own scan writes
		// first and reports their drops (plan §4.4): a lost scan stops this
		// map's document and republish, and the match has no scan record
		// either, so the next pass rescans and rebuilds both.
		fenceOK := map[string]bool{}
		for mapName, h := range hashes {
			if h == "" {
				continue
			}
			if ids := scannedByMap[mapName]; len(ids) > 0 {
				if err := s.o.Store.FenceFloorScans(ctx, ids); err != nil {
					slog.Error("floorlearn: elevation", "map", mapName, "error", err)
					fenceOK[mapName] = false
					continue
				}
			}
			fenceOK[mapName] = true
			f, hash, err := LoadFloors(s.floorPath(mapName))
			if err != nil {
				slog.Error("floorlearn: elevation: floor file", "map", mapName, "error", err)
				continue
			}
			if err := StoreElevation(s.o.Store, mapName, f, hash); err != nil {
				slog.Error("floorlearn: elevation", "map", mapName, "error", err)
			}
		}
		if s.o.Republish == nil {
			return
		}
		for mapName := range changed {
			if !fenceOK[mapName] {
				continue // its scan writes were lost: nothing of this pass's to carry
			}
			if err := s.o.Republish(mapName); err != nil {
				slog.Error("floorlearn: republish floors", "map", mapName, "error", err)
			}
		}
	}()
	for _, m := range matches {
		if err := ctx.Err(); err != nil {
			return scanned, err
		}
		if m.Map == "" {
			continue
		}
		h, ok := hashes[m.Map]
		if !ok {
			h, err = floorHash(s.floorPath(m.Map))
			if err != nil {
				return scanned, err
			}
			hashes[m.Map] = h // "" when the map has no floor file
		}
		if h == "" {
			continue // nothing to scan against yet; no record
		}
		rec, has, err := s.o.Store.FloorScanHash(m.ID)
		if err != nil {
			slog.Error("floorlearn: scan record", "match", m.ID, "error", err)
			continue
		}
		key := ScanKey(h)
		if has && rec == key {
			continue
		}
		if !s.waitIdle(ctx) {
			return scanned, ctx.Err()
		}
		f, ok := files[m.Map]
		if !ok {
			f, err = floors.ReadFile(s.floorPath(m.Map))
			if err != nil {
				slog.Error("floorlearn: floor file", "map", m.Map, "error", err)
				files[m.Map] = nil
				continue
			}
			files[m.Map] = f
		}
		if f == nil {
			continue
		}
		if !s.acquire(ctx) {
			return scanned, ctx.Err()
		}
		stored, err := s.scanMatch(ctx, m, f, key)
		s.release()
		if stored > 0 {
			// Spots stored before an interruption or a failure are still floors
			// the map's streams must carry.
			changed[m.Map] = true
			scannedByMap[m.Map] = append(scannedByMap[m.Map], m.ID)
		}
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return scanned, err // interrupted: no record, the match is retried later
		}
		if err != nil {
			slog.Error("floorlearn: scan", "match", m.ID, "error", err)
		}
		scanned++
	}
	return scanned, nil
}

// scanMatch confirms the floors one match stands on and records its scan. A
// missing or broken sidecar is logged and recorded, so it is not retried every
// start. The whole scan — every spot it confirmed and the hash that records it
// — is ONE store op (store.SaveFloorScan, plan 2.1): an interrupted scan
// records nothing (and no spots), so the match is rescanned from the start on
// the next pass instead of keeping a hash without its spots.
func (s *Service) scanMatch(ctx context.Context, m store.MatchMap, f *floors.File, key string) (int, error) {
	dir := filepath.Join(s.o.MatchesDir, fmt.Sprint(m.ID))
	r, err := asidecar.Open(dir)
	if err != nil {
		slog.Info("floorlearn: no usable position sidecar; match recorded", "match", m.ID, "error", err)
		return 0, s.o.Store.SaveFloorScan(m.ID, key, nil)
	}
	total := r.FrameCount()
	existing, err := s.o.Store.FloorSpots(m.Map)
	if err != nil {
		return 0, err
	}
	var all []store.FloorSpot
	known := Confirmed(f, existing)
	stride := floorFrameRate / SamplesPerSecond
	if stride < 1 {
		stride = 1
	}
	for from := 0; from < total; from += chunkFrames {
		if err := ctx.Err(); err != nil {
			return 0, err // interrupted: nothing stored, the match is retried later
		}
		samples, err := r.FramesAt(from, from+chunkFrames)
		if err != nil {
			slog.Warn("floorlearn: unreadable position sidecar; match recorded", "match", m.ID, "frame", from, "error", err)
			break
		}
		frames := make([]Frame, len(samples))
		for i, fr := range samples {
			frames[i] = frameOf(fr)
		}
		spots := Confirm(f, known, m.Map, m.ID, frames, from, stride)
		all = append(all, spots...)
	}
	if err := s.o.Store.SaveFloorScan(m.ID, key, all); err != nil {
		return 0, err
	}
	return len(all), nil
}

// waitIdle blocks while imports run. It returns false when ctx ends first.
func (s *Service) waitIdle(ctx context.Context) bool {
	if s.o.Busy == nil {
		return true
	}
	for s.o.Busy() {
		select {
		case <-ctx.Done():
			return false
		case <-time.After(s.o.Poll):
		}
	}
	return true
}

// acquire takes one machine work token for a match scan (budget.Acquire
// precedent: the token is held for the whole scan of one match).
func (s *Service) acquire(ctx context.Context) bool {
	if s.o.Budget == nil {
		return true
	}
	return s.o.Budget.AcquireWait(ctx.Done())
}

func (s *Service) release() {
	if s.o.Budget != nil {
		s.o.Budget.Release()
	}
}

func (s *Service) floorPath(mapName string) string {
	return filepath.Join(s.o.FloorsDir, mapName+".floors")
}

// floorHash is the SHA-256 of a floor file ("" when the file does not exist).
func floorHash(path string) (string, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

// frameOf converts one stored analysis frame to floor learning's view: each
// SteamID once (its first sighting), at full precision.
func frameOf(fr asidecar.Frame) Frame {
	players := asidecar.FirstSightings(fr.Players)
	out := Frame{Players: make([]Player, len(players))}
	for i, p := range players {
		out.Players[i] = Player{X: float64(p.X), Y: float64(p.Y), Z: float64(p.Z), Air: p.Air}
	}
	return out
}

// Once runs one scan pass in the caller's goroutine and returns how many
// matches it scanned. The command line runs it after an import, before it
// exits; the app uses Start.
func Once(ctx context.Context, o Options) (int, error) {
	if o.Poll <= 0 {
		o.Poll = 500 * time.Millisecond
	}
	s := &Service{o: o, kick: make(chan struct{}, 1), done: make(chan struct{})}
	return s.Pass(ctx)
}
