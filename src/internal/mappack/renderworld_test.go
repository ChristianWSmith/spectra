package mappack

import (
	"sync"
	"testing"
)

// newTestRenderWorld builds a RenderWorld around the given material names and
// declarations, with no archives behind it (the texture path needs none for a
// material that declares no color texture).
func newTestRenderWorld(names []string, decls []*materialDecl) *RenderWorld {
	w := &RenderWorld{
		decls:    decls,
		index:    map[string]int{},
		texCache: map[string]*texSlot{},
	}
	for i, n := range names {
		w.index[n] = i
	}
	return w
}

// TestRenderWorldTextureNilPaths: a material the world does not know, and a
// known material with no declaration, read as nil (the caller's fallback color)
// and leave no cache slot behind, so lookups of unknown names do not grow the
// cache. A known material with no color texture is nil but is cached once.
func TestRenderWorldTextureNilPaths(t *testing.T) {
	w := newTestRenderWorld(
		[]string{"plain", "undeclared"},
		[]*materialDecl{{}, nil},
	)
	if got := w.Texture("unknown"); got != nil {
		t.Fatalf("Texture(unknown) = %v, want nil", got)
	}
	if got := w.Texture("undeclared"); got != nil {
		t.Fatalf("Texture(undeclared) = %v, want nil", got)
	}
	if n := len(w.texCache); n != 0 {
		t.Fatalf("cache holds %d slots after lookups that cannot decode, want 0", n)
	}

	if got := w.Texture("plain"); got != nil {
		t.Fatalf("Texture(plain) with no color texture = %v, want nil", got)
	}
	slot := w.texCache["plain"]
	if slot == nil {
		t.Fatal("a known material was not cached")
	}
	w.Texture("plain")
	if w.texCache["plain"] != slot {
		t.Fatal("a second lookup replaced the material's cache slot")
	}
}

// TestRenderWorldTextureConcurrentOneSlot: concurrent first lookups of one
// material share one cache slot, so the decode runs once for that material.
func TestRenderWorldTextureConcurrentOneSlot(t *testing.T) {
	w := newTestRenderWorld([]string{"m"}, []*materialDecl{{}})
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			w.Texture("m")
		}()
	}
	wg.Wait()
	if n := len(w.texCache); n != 1 {
		t.Fatalf("cache holds %d slots for one material, want 1", n)
	}
}

// TestRenderWorldCloseOnce: Close releases the archives once; a second Close is
// a no-op and the geometry stays readable.
func TestRenderWorldCloseOnce(t *testing.T) {
	closed := 0
	w := newTestRenderWorld(nil, nil)
	w.close = func() { closed++ }
	w.Close()
	w.Close()
	if closed != 1 {
		t.Fatalf("archive closed %d times, want 1", closed)
	}
	if w.close != nil {
		t.Fatal("Close left the release hook set")
	}
}
