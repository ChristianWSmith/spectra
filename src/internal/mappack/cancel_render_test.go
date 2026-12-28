package mappack

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// cancelAtSource is the real uppSource with a hook on its first section: the test cancels the run there,
// so the map is cancelled in the middle of its own drawing (the section after the hook never starts).
type cancelAtSource struct {
	uppSource
	onFirst func()
}

func (s *cancelAtSource) Level(ctx context.Context, section string) (tileLevel, error) {
	if section == s.secs[0] && s.onFirst != nil {
		s.onFirst()
	}
	return s.uppSource.Level(ctx, section)
}

// TestRenderCancelledMidRunKeepsWhatFinished: three maps in the pool. The first draws to the end and keeps its
// new render. The second is cancelled during its first section: its staged render is removed and its old
// render stays byte-identical. The third waits for the cancel and never draws, so it is reported Cancelled
// and keeps its old render. Nothing else is left in the render root.
func TestRenderCancelledMidRunKeepsWhatFinished(t *testing.T) {
	root := t.TempDir()
	maps := []string{"de_one", "de_two", "de_three"}
	for _, m := range maps {
		writeRender(t, root, m, 1.40, "old "+m)
	}
	before := snapshotTree(t, root)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	// The first map's end (its Finished event, after its swap) is what lets the second be cancelled, so the
	// first is never caught by the cancel.
	firstDone := make(chan struct{})
	var once sync.Once
	events := func(ev MapEvent) {
		if ev.Map == "de_one" && ev.Kind == MapEventFinished && ev.Err == "" {
			once.Do(func() { close(firstDone) })
		}
	}
	withTileSource(t, func(ctx context.Context, cs2Dir, mapName string, upp float64) (tileSource, error) {
		switch mapName {
		case "de_two":
			afterFirst := func() {
				select {
				case <-firstDone:
				case <-time.After(10 * time.Second):
					t.Error("the first map did not finish")
				}
				cancel()
			}
			return &cancelAtSource{uppSource: uppSource{secs: []string{"default", "upper"}}, onFirst: afterFirst}, nil
		case "de_three":
			// Gate: this map starts only once the run is cancelled, so it never draws.
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(10 * time.Second):
				t.Error("the third map was not cancelled")
				return nil, errors.New("not cancelled")
			}
		}
		return &uppSource{secs: []string{"default", "upper"}}, nil
	})

	failed := RenderTiles("", root, maps, 0.70, WithContext(ctx), WithMapEvents(events))
	got := map[string]bool{}
	for _, f := range failed {
		got[f.Map] = true
		if !f.Cancelled {
			t.Errorf("%s: failure %q is not Cancelled", f.Map, f.Cause)
		}
	}
	if len(failed) != 2 || !got["de_two"] || !got["de_three"] {
		t.Fatalf("failures = %+v, want de_two and de_three cancelled", failed)
	}
	if upp, ok := RenderUpp(root, "de_one"); !ok || upp != 0.70 {
		t.Errorf("de_one upp %v (%v), want its new render at 0.70", upp, ok)
	}
	for _, m := range []string{"de_two", "de_three"} {
		if upp, ok := RenderUpp(root, m); !ok || upp != 1.40 {
			t.Errorf("%s: upp %v (%v), want its old render at 1.40", m, upp, ok)
		}
	}
	after := snapshotTree(t, root)
	for k, v := range before {
		if strings.HasPrefix(k, "de_two"+string(filepath.Separator)) || strings.HasPrefix(k, "de_three"+string(filepath.Separator)) {
			if after[k] != v {
				t.Errorf("old render file %s changed", k)
			}
		}
	}
	for _, name := range listDirNames(t, root) {
		if name != "de_one" && name != "de_two" && name != "de_three" {
			t.Errorf("stray entry %q (a partial render?) in the render root", name)
		}
	}
}
