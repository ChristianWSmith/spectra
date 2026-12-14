package encounter

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// DefaultGeometryIdle is how long an unused map's geometry stays resident
// after its last lease is released. Imports come in bursts of one match at a
// time, so a short linger keeps back-to-back same-map imports warm without
// holding a large map's hierarchy (hundreds of MiB) for the whole session.
const DefaultGeometryIdle = 45 * time.Second

// GeometryCache is the process-wide, read-only store of each map's static
// render geometry and door geometry. A map is loaded once per file version
// and shared by every concurrent lease on it; the door timeline is bound per
// use (GeometryLease.Occluder), so one map serves imports with different
// demos at once. An entry is evicted only after its last lease is released
// and the idle period has passed.
//
// Versions are identified by the files' stamps (mtime, size, and inode where
// the platform has one). A re-extraction that rewrites a map's files gives
// the map a new version: new acquirers get the new geometry, while leases on
// the old one keep it until they release.
type GeometryCache struct {
	dir        func() string
	loadRender func(path string) (Occluder, error)
	loadDoors  func(path string) (*DoorGeometry, error)
	idle       time.Duration
	after      func(d time.Duration, f func()) (stop func())

	mu      sync.Mutex
	entries map[string]*geometryEntry // the current version per map name

	hashMu sync.Mutex
	hashes map[string]geometryHash // the content hash per map name (ContentHash's memo)
}

// geometryEntry is one loaded version of one map.
type geometryEntry struct {
	name string
	id   geometryID

	// ready is closed once the load has finished; static, doors and err are
	// written before that and read only after it.
	ready  chan struct{}
	static Occluder
	doors  *DoorGeometry
	err    error

	// Guarded by GeometryCache.mu.
	refs int
	gen  uint64 // bumped on every change to refs; stale idle timers see a mismatch
	stop func() // cancels the pending idle eviction, if any
}

// geometryID is the identity of one map's pair of artifacts. A missing file
// stamps as the zero value.
type geometryID struct {
	render, doors fileStamp
}

// NewGeometryCache returns a cache that reads each map's artifacts from the
// directory dir reports (called on every acquire, so a changed data root is
// picked up).
func NewGeometryCache(dir func() string) *GeometryCache {
	return &GeometryCache{
		dir:        dir,
		loadRender: LoadRenderOccluder,
		loadDoors:  LoadDoorGeometry,
		idle:       DefaultGeometryIdle,
		after:      afterFunc,
		entries:    map[string]*geometryEntry{},
	}
}

func afterFunc(d time.Duration, f func()) func() {
	t := time.AfterFunc(d, f)
	return func() { t.Stop() }
}

// Acquire leases the map's geometry, loading it if no current version is
// resident. Concurrent acquirers of one version share a single load. A failed
// load is not cached: the error goes to everyone waiting on it, and the next
// Acquire tries again. The caller must Release the lease.
func (c *GeometryCache) Acquire(mapName string) (*GeometryLease, error) {
	dir := c.dir()
	renderPath := filepath.Join(dir, mapName+".render")
	doorsPath := filepath.Join(dir, mapName+".doors")
	id := geometryID{render: stampOf(renderPath), doors: stampOf(doorsPath)}

	c.mu.Lock()
	e := c.entries[mapName]
	leader := e == nil || e.id != id
	if leader {
		// A new version replaces the map's entry for new acquirers. Leases on
		// the superseded version still hold it; it is simply no longer indexed.
		e = &geometryEntry{name: mapName, id: id, ready: make(chan struct{})}
		c.entries[mapName] = e
	}
	e.refs++
	e.touchLocked()
	c.mu.Unlock()

	if leader {
		c.fill(e, renderPath, doorsPath)
	}
	<-e.ready
	if e.err != nil {
		c.mu.Lock()
		e.refs--
		c.mu.Unlock()
		return nil, e.err
	}
	return &GeometryLease{cache: c, entry: e}, nil
}

// fill runs the load outside the cache lock. A failed load drops the entry
// from the index before anyone can wait on it again, so the error is not
// cached.
func (c *GeometryCache) fill(e *geometryEntry, renderPath, doorsPath string) {
	static, err := c.loadRender(renderPath)
	var doors *DoorGeometry
	if err == nil {
		doors, err = c.loadDoors(doorsPath)
	}
	c.mu.Lock()
	e.static, e.doors, e.err = static, doors, err
	if err != nil && c.entries[e.name] == e {
		delete(c.entries, e.name)
	}
	c.mu.Unlock()
	close(e.ready)
}

// touchLocked invalidates any pending idle eviction. Caller holds c.mu.
func (e *geometryEntry) touchLocked() {
	e.gen++
	if e.stop != nil {
		e.stop()
		e.stop = nil
	}
}

// evictIdle drops e from the index if it is still unused and no lease has
// touched it since the timer was scheduled (gen).
func (c *GeometryCache) evictIdle(e *geometryEntry, gen uint64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if e.gen != gen || e.refs > 0 {
		return
	}
	e.stop = nil
	if c.entries[e.name] == e {
		delete(c.entries, e.name)
	}
}

// WindowOccluder is the encbuild.EncounterGeometry hook: it leases
// the map's geometry and binds the demo's door timeline. release must be
// called once the windows built from the occluder are done.
func (c *GeometryCache) WindowOccluder(mapName string, tracks []DoorTrack) (Occluder, func(), error) {
	l, err := c.Acquire(mapName)
	if err != nil {
		return nil, nil, err
	}
	return l.Occluder(tracks), l.Release, nil
}

// ContentHash is the content hash of one map's render and door geometry files
// (GeometryContentHash over the cache's directory). The EncounterBuild stamp
// folds it in, so a re-exported map's matches go stale. A memo keyed by the
// files' stamps keeps a batch of matches from re-reading the same large file.
func (c *GeometryCache) ContentHash(mapName string) (string, error) {
	dir := c.dir()
	renderPath := filepath.Join(dir, mapName+".render")
	doorsPath := filepath.Join(dir, mapName+".doors")
	id := geometryID{render: stampOf(renderPath), doors: stampOf(doorsPath)}
	c.hashMu.Lock()
	defer c.hashMu.Unlock()
	if memo, ok := c.hashes[mapName]; ok && memo.id == id {
		return memo.hash, nil
	}
	h, err := GeometryContentHash(dir, mapName)
	if err != nil {
		return "", err
	}
	if c.hashes == nil {
		c.hashes = map[string]geometryHash{}
	}
	c.hashes[mapName] = geometryHash{id: id, hash: h}
	return h, nil
}

// geometryHash is one memoized content hash, valid while its files' stamps match.
type geometryHash struct {
	id   geometryID
	hash string
}

// GeometryContentHash is the sha256 (hex) over a map's render and door files
// in dir, each prefixed by its name and length so the two cannot be confused.
// A missing doors file is a map with no doors (LoadDoorGeometry's rule), hashed
// as absent. A missing render file is an error: the build cannot run without it.
func GeometryContentHash(dir, mapName string) (string, error) {
	h := sha256.New()
	for _, suffix := range []string{".render", ".doors"} {
		b, err := os.ReadFile(filepath.Join(dir, mapName+suffix))
		if err != nil && (suffix == ".render" || !os.IsNotExist(err)) {
			return "", fmt.Errorf("couldn't read the %s geometry: %w", suffix, err)
		}
		if os.IsNotExist(err) {
			if _, err := fmt.Fprintf(h, "%s absent\n", suffix); err != nil {
				return "", err
			}
			continue
		}
		if _, err := fmt.Fprintf(h, "%s %d\n", suffix, len(b)); err != nil {
			return "", err
		}
		if _, err := h.Write(b); err != nil {
			return "", err
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// GeometryLease keeps one loaded map version resident. Occluder results stay
// valid after Release (they hold their own references); Release only lets the
// cache evict the version.
type GeometryLease struct {
	cache    *GeometryCache
	entry    *geometryEntry
	released bool // guarded by cache.mu
}

// Occluder binds the map's static geometry and the demo's door timeline. The
// result is safe for concurrent use.
func (l *GeometryLease) Occluder(tracks []DoorTrack) Occluder {
	return WithDoors(l.entry.static, l.entry.doors.Occluder(tracks))
}

// Release ends the lease. It is idempotent. When the last lease on a current
// version ends, the version is evicted after the idle period.
func (l *GeometryLease) Release() {
	c := l.cache
	c.mu.Lock()
	defer c.mu.Unlock()
	if l.released {
		return
	}
	l.released = true
	e := l.entry
	e.refs--
	if e.refs > 0 {
		return
	}
	e.touchLocked()
	if c.entries[e.name] != e {
		return // superseded: nothing indexes it, so nothing to retain
	}
	gen := e.gen
	e.stop = c.after(c.idle, func() { c.evictIdle(e, gen) })
}

// fileStamp identifies one geometry artifact's current contents. A rewrite
// (mtime or size change, or a new inode from an atomic rename) changes it; a
// missing file stamps as the zero value.
type fileStamp struct {
	mod      int64
	size     int64
	dev, ino uint64
}

func stampOf(path string) fileStamp {
	fi, err := os.Stat(path)
	if err != nil {
		return fileStamp{}
	}
	dev, ino := inodeOf(fi)
	return fileStamp{mod: fi.ModTime().UnixNano(), size: fi.Size(), dev: dev, ino: ino}
}
