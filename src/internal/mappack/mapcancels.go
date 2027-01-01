package mappack

import (
	"context"
	"sync"
)

// MapCancels takes maps out of a RenderTiles run before they start drawing. RenderTiles registers every map
// of its run here; Cancel stops one that is still waiting for its work token (its render is not made, and it
// keeps the radar it had). A map that has started drawing is not cancelled, and Cancel reports false for it.
// Safe for concurrent use; the zero value is not usable, use NewMapCancels.
type MapCancels struct {
	mu   sync.Mutex
	maps map[string]*mapCancel
}

type mapCancel struct {
	stop    context.CancelFunc
	started bool
}

// NewMapCancels returns an empty registry for one run.
func NewMapCancels() *MapCancels {
	return &MapCancels{maps: map[string]*mapCancel{}}
}

// Cancel takes the named map out of its run when it is still waiting. It reports whether the map was waiting
// (registered and not yet started); false for a map that is not in the run, has started, or has finished.
func (c *MapCancels) Cancel(name string) bool {
	if c == nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	mc, ok := c.maps[name]
	if !ok || mc.started {
		return false
	}
	mc.stop()
	return true
}

// add registers a waiting map with the func that cancels its context.
func (c *MapCancels) add(name string, stop context.CancelFunc) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.maps[name] = &mapCancel{stop: stop}
}

// started marks a map as drawing: it can no longer be cancelled.
func (c *MapCancels) started(name string) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if mc, ok := c.maps[name]; ok {
		mc.started = true
	}
}

// remove drops a map once its run has ended.
func (c *MapCancels) remove(name string) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.maps, name)
}
