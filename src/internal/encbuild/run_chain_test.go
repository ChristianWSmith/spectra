package encbuild

// The §4.4 chains of the encounter build (write-back plan 6.8): the run
// reads back two writes before it stamps its windows — the RoundAttribution
// write whose attributed rounds its event reads must see, and the map
// geometry hash publish the stamp embeds. Each test injects a drop of
// that write and shows the run stopping with ErrDropped and stamping
// nothing, exactly as the write's own failure did before write-back.

import (
	"errors"
	"fmt"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/encounter"
	"github.com/ChristianWSmith/spectra/internal/store"
	"github.com/ChristianWSmith/spectra/internal/store/storetest"
	"github.com/ChristianWSmith/spectra/internal/writeback"
)

// chainSource is a source that would build if it were reached: the
// attribution and geometry fences run before the sidecar is opened, so a
// dropped upstream write must stop the run without needing one.
func chainSource(t *testing.T) EncounterSource {
	t.Helper()
	geo := func(string, []encounter.DoorTrack) (encounter.Occluder, func(), error) {
		return func(int, [3]float64, [3]float64) bool { return false }, func() {}, nil
	}
	return EncounterSource{MatchesDir: t.TempDir(), Geometry: geo, MapHash: constHash("geo-v1")}
}

// TestEncounterBuildRunStopsWhenRoundAttributionWriteDrops: the build
// reads events.round (attributed) after AttributeRounds wrote them, so a
// lost attribution stops the run before the geometry hash and the stamp.
func TestEncounterBuildRunStopsWhenRoundAttributionWriteDrops(t *testing.T) {
	storetest.ManualWriteback(t)
	st, id := openEncbuildStore(t)
	storetest.DropOps(t, fmt.Sprintf("%s:%d:%s", store.DerivationOp, id, "RoundAttribution"))

	if _, err := EncounterBuildStep(st, id, chainSource(t)); !errors.Is(err, writeback.ErrDropped) {
		t.Fatalf("EncounterBuildStep with a dropped attribution = %v, want ErrDropped", err)
	}
	if _, ok, err := st.DerivationStamp(id, store.EncounterBuildDerivation); err != nil || ok {
		t.Fatalf("EncounterBuild stamp after a lost attribution = ok=%v err=%v, want none", ok, err)
	}
}

// TestEncounterBuildRunStopsWhenGeometryHashPublishDrops: the stamp
// embeds the published geometry hash (stampCurrentSQL joins it against
// the published row), so a lost publish stops the run before the stamp.
func TestEncounterBuildRunStopsWhenGeometryHashPublishDrops(t *testing.T) {
	storetest.ManualWriteback(t)
	st, id := openEncbuildStore(t)
	storetest.DropOps(t, store.MapGeometryHashOp)

	if _, err := EncounterBuildStep(st, id, chainSource(t)); !errors.Is(err, writeback.ErrDropped) {
		t.Fatalf("EncounterBuildStep with a dropped geometry publish = %v, want ErrDropped", err)
	}
	if _, ok, err := st.DerivationStamp(id, store.EncounterBuildDerivation); err != nil || ok {
		t.Fatalf("EncounterBuild stamp after a lost publish = ok=%v err=%v, want none", ok, err)
	}
}
