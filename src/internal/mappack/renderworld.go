package mappack

import (
	"fmt"
	"image"
	"path/filepath"
	"sync"

	"github.com/ChristianWSmith/spectra/internal/source2"
)

// RenderWorld is one map's static render world held in memory: the same
// geometry the .render file stores, but with the UV0 coordinates the file
// drops, the per-triangle material ids, and the open archives so a material's
// base color texture can be decoded on demand (for the utility still). It is
// built from the local CS2 install by LoadRenderWorld; nothing is persisted.
//
// A RenderWorld is read-only once loaded and safe for concurrent use: any
// number of renders may read Meshes, Mats and Table and call Texture at once.
type RenderWorld struct {
	Meshes []source2.Mesh
	Mats   [][]uint16
	Table  []string

	decls []*materialDecl
	index map[string]int
	v     resourceReader
	close func()

	texMu    sync.Mutex // guards the texCache map (not the decodes)
	texCache map[string]*texSlot
}

// texSlot is one material's decoded texture. once makes the decode happen
// exactly once even when renders race for the same material; different
// materials decode in parallel.
type texSlot struct {
	once sync.Once
	img  *image.NRGBA
}

// LoadRenderWorld runs the production static-world extraction for one map and
// returns it in memory. Every skip rule is the extraction's own (declaration
// drops, clear-label drops, the lowest LOD, doors left out), so the triangles
// are the ones the .render file holds. The caller must Close it.
func LoadRenderWorld(cs2Dir, mapName string) (*RenderWorld, error) {
	if !MapAllowed(cs2Dir, mapName) {
		return nil, fmt.Errorf("render world: %s is not a supported map", mapName)
	}
	mv, err := openVPK(filepath.Join(cs2Dir, "maps", mapName+".vpk"))
	if err != nil {
		return nil, fmt.Errorf("render world: %w", err)
	}
	shared, err := openVPK(filepath.Join(cs2Dir, "pak01_dir.vpk"))
	if err != nil {
		mv.close()
		return nil, fmt.Errorf("render world: shared content: %w", err)
	}
	v := chainedVPK{mv, shared}
	sw, err := buildStaticWorld(mv, v, mapName)
	if err != nil {
		mv.close()
		shared.close()
		return nil, err
	}
	w := &RenderWorld{
		Meshes:   sw.meshes,
		Mats:     sw.mats,
		Table:    sw.table,
		decls:    sw.decls,
		index:    make(map[string]int, len(sw.table)),
		texCache: map[string]*texSlot{},
		v:        v,
		close: func() {
			mv.close()
			shared.close()
		},
	}
	for i, name := range sw.table {
		w.index[name] = i
	}
	return w, nil
}

// Close releases the archive handles. The world's geometry stays usable.
func (w *RenderWorld) Close() {
	if w.close != nil {
		w.close()
		w.close = nil
	}
}

// Texture decodes one material's base color texture (g_tColor) with the same
// decoder extraction uses. nil means the material declares no color texture
// or it cannot be decoded; the caller then picks a fallback color, never a
// guessed texture. Decoded textures are cached for the world's lifetime.
// Safe for concurrent calls: each material decodes exactly once.
func (w *RenderWorld) Texture(materialName string) *image.NRGBA {
	i, ok := w.index[materialName]
	if !ok || i >= len(w.decls) || w.decls[i] == nil {
		return nil
	}
	w.texMu.Lock()
	slot, ok := w.texCache[materialName]
	if !ok {
		slot = &texSlot{}
		w.texCache[materialName] = slot
	}
	w.texMu.Unlock()
	slot.once.Do(func() {
		slot.img = decodeBaseTexture(w.decls[i], w.v)
	})
	return slot.img
}
