package analytics

import (
	"path/filepath"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/store"
)

// Every per-match registry entry has a published fingerprint after the live
// publish step: the publish walks the registry itself, so a derivation added to
// Derivations is published with no list to update. The exclusions are the
// rollups and ZoneLinks, which the store does not stamp-check
// (store.stampExcludedDerivations).
func TestEveryRegistryEntryIsPublished(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "publish.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := PublishLiveFingerprints(st); err != nil {
		t.Fatalf("PublishLiveFingerprints: %v", err)
	}
	pub, err := st.PublishedFingerprints()
	if err != nil {
		t.Fatalf("PublishedFingerprints: %v", err)
	}
	checked := 0
	for _, d := range Derivations {
		if d.Rollup || d.Name == "ZoneLinks" {
			continue
		}
		checked++
		if pub[DefaultTickRate][d.Name] == "" {
			t.Errorf("registry entry %s has no published fingerprint at the default rate", d.Name)
		}
	}
	if checked == 0 {
		t.Fatal("no per-match registry entries: the registry changed shape")
	}
}
