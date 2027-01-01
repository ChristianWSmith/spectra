package main

import (
	"testing"

	"github.com/wailsapp/wails/v3/pkg/services/kvstore"

	"github.com/ChristianWSmith/spectra/internal/budget"
	"github.com/ChristianWSmith/spectra/internal/budget/budgettest"
)

// TestMemoryHeadroomPrefKey pins the durable storage shape of the
// "memory headroom" setting: the string is the key the kvstore writes,
// and it is also the key every Go-side read goes through
// (memoryHeadroomPref / wireHeadroom) — the frontend never touches it.
func TestMemoryHeadroomPrefKey(t *testing.T) {
	if prefsMemoryHeadroomKey != "memory_headroom" {
		t.Errorf("memory-headroom key = %q, want %q", prefsMemoryHeadroomKey, "memory_headroom")
	}
}

// TestMemoryHeadroomDefaultDrift pins the two representations of the
// default together, so they can never drift apart: the BYTE value the
// pipeline stores/gates with (budget.DefaultHeadroom, unchanged by the
// GB→MB UI move) and the MB figure the Settings control displays
// (1073741824 bytes == 1024 MB — the owner's "default be 1024 mb").
// If either side changes alone, this test fails.
func TestMemoryHeadroomDefaultDrift(t *testing.T) {
	const defaultBytes int64 = 1073741824 // 1 GiB — the wave's byte default
	if budget.DefaultHeadroom != defaultBytes {
		t.Errorf("budget.DefaultHeadroom = %d, want %d (the byte default must not move)", budget.DefaultHeadroom, defaultBytes)
	}
	if got := int(budget.DefaultHeadroom >> 20); got != 1024 {
		t.Errorf("default display = %d MB, want 1024 MB (1073741824 bytes)", got)
	}

	svc := &LibraryService{kvs: kvstore.New()}
	if got := svc.GetMemoryHeadroom(); got.Value != 1024 {
		t.Errorf("unset pref displays %+v, want Value:1024 (the default in MB)", got)
	}
}

// TestMemoryHeadroomRoundTrip pins the Settings control's contract,
// mirroring TestParallelWorkRoundTrip: unset (or corrupt) reads as the
// DEFAULT (1024 MB — the owner's spec, backed by the same byte
// constant the budget defaults to), Set sticks, out-of-range values
// clamp into [0, Max] on the way in, the pipeline-side read
// (memoryHeadroomPref — what main wires the budget with) reads the
// SAME key, and Set re-gates the LIVE budget (b.Headroom follows):
// display half, stored pref and gate never disagree. The pref stores
// BYTES, the control speaks MB (MB⇄bytes converts at the service
// boundary, ×1048576).
func TestMemoryHeadroomRoundTrip(t *testing.T) {
	b := budgettest.New(budget.MachineTokens())
	svc := &LibraryService{kvs: kvstore.New(), budget: b}

	if got := svc.GetMemoryHeadroom(); got.Value != 1024 || got.Max != memoryHeadroomMaxMB {
		t.Errorf("unset pref = %+v, want {Value:1024 Max:%d} (default = 1024 MB)", got, memoryHeadroomMaxMB)
	}
	if got := memoryHeadroomPref(svc.kvs); got != budget.DefaultHeadroom {
		t.Errorf("pipeline read = %d, want the default %d (1 GiB in bytes)", got, budget.DefaultHeadroom)
	}
	if got := b.Headroom(); got != budget.DefaultHeadroom {
		t.Errorf("live budget gate = %d, want the default %d", got, budget.DefaultHeadroom)
	}

	// Set sticks, in the control's unit (MB) and the gate's (bytes).
	if err := svc.SetMemoryHeadroom(4096); err != nil {
		t.Fatalf("SetMemoryHeadroom(4096): %v", err)
	}
	if got := svc.GetMemoryHeadroom().Value; got != 4096 {
		t.Errorf("Get after Set(4096) = %d, want 4096", got)
	}
	if got := memoryHeadroomPref(svc.kvs); got != 4096<<20 {
		t.Errorf("pipeline read after Set(4096) = %d, want %d (4096 MB in bytes)", got, int64(4096)<<20)
	}
	if got := b.Headroom(); got != 4096<<20 {
		t.Errorf("live gate after Set(4096) = %d, want %d — the save must re-gate without a restart", got, int64(4096)<<20)
	}

	// Above the ceiling clamps — never a value the control cannot show.
	// The MB ceiling (1048576) is byte-identical to the old GiB one
	// (1024 GiB), so the clamp's real-world bound did not move.
	if err := svc.SetMemoryHeadroom(memoryHeadroomMaxMB + 5); err != nil {
		t.Fatalf("SetMemoryHeadroom(max+5): %v", err)
	}
	if got := svc.GetMemoryHeadroom().Value; got != memoryHeadroomMaxMB {
		t.Errorf("Get after Set(max+5) = %d, want the ceiling %d", got, memoryHeadroomMaxMB)
	}
	if got, gate := memoryHeadroomPref(svc.kvs), b.Headroom(); got != int64(memoryHeadroomMaxMB)<<20 || gate != got {
		t.Errorf("pipeline = %d, live gate = %d, want both at the ceiling %d", got, gate, int64(memoryHeadroomMaxMB)<<20)
	}

	// Below the floor clamps to 0 — the gate off, never a negative
	// (which would read as "off" too, but silently past the control).
	if err := svc.SetMemoryHeadroom(-3); err != nil {
		t.Fatalf("SetMemoryHeadroom(-3): %v", err)
	}
	if got := svc.GetMemoryHeadroom().Value; got != 0 || memoryHeadroomPref(svc.kvs) != 0 || b.Headroom() != 0 {
		t.Errorf("after Set(-3): Get = %d, pipeline = %d, gate = %d, want 0/0/0",
			svc.GetMemoryHeadroom().Value, memoryHeadroomPref(svc.kvs), b.Headroom())
	}

	// A corrupt value falls back to the DEFAULT (1024 MB) the next time
	// the budget is wired (wireHeadroom — what main runs at startup),
	// never to 0 (which would silently disable the gate the user asked
	// for). Until that startup the live gate keeps the last good value,
	// which is what Get reports (the effective setting).
	if err := svc.kvs.Set(prefsMemoryHeadroomKey, "lots"); err != nil {
		t.Fatalf("seed corrupt pref: %v", err)
	}
	if got := memoryHeadroomPref(svc.kvs); got != budget.DefaultHeadroom {
		t.Errorf("pipeline read with a corrupt pref = %d, want the default %d (1 GiB)", got, budget.DefaultHeadroom)
	}
	wireHeadroom(b, svc.kvs, nil) // the startup half
	if got := svc.GetMemoryHeadroom().Value; got != 1024 {
		t.Errorf("Get after startup with a corrupt pref = %d, want the default 1024", got)
	}
}

// TestMemoryHeadroomWholeGiBStoredValueIsWholeMB confirms the
// granularity change needs NO migration: the pre-MB setter only ever
// wrote whole GiB (gb<<30), and every whole GiB is exactly a whole MB
// (GiB = 1024 MiB), so an existing stored value converts losslessly
// through the new MB display — the byte value and its meaning are
// untouched.
func TestMemoryHeadroomWholeGiBStoredValueIsWholeMB(t *testing.T) {
	for _, gib := range []int64{1, 2, 4, 8} {
		stored := gib << 30
		if stored%(1<<20) != 0 {
			t.Fatalf("%d GiB is not a whole number of MB — migration would be needed", gib)
		}
		if got := int(stored >> 20); got != int(gib)*1024 {
			t.Errorf("%d bytes displays as %d MB, want %d", stored, got, int(gib)*1024)
		}
	}

	// End to end: the stored pref read (what wireHeadroom applies) and
	// the control's display agree on a legacy whole-GiB value.
	kvs := kvstore.New()
	if err := kvs.Set(prefsMemoryHeadroomKey, int64(2)<<30); err != nil {
		t.Fatalf("seed pref: %v", err)
	}
	if got := memoryHeadroomPref(kvs); got != 2147483648 {
		t.Errorf("pipeline read of a legacy 2 GiB value = %d, want 2147483648 (bytes unchanged)", got)
	}
	svc := &LibraryService{kvs: kvs}
	if got := svc.GetMemoryHeadroom().Value; got != 2048 {
		t.Errorf("control display of a legacy 2 GiB value = %d MB, want 2048", got)
	}
}

// TestWireHeadroomAppliesStoredPref pins the STARTUP half: whatever the
// setting says at launch is what the live budget gates with, before any
// Settings read happens (main calls wireHeadroom once per budget it
// wires; publish is nil where there is no frontend).
func TestWireHeadroomAppliesStoredPref(t *testing.T) {
	kvs := kvstore.New()
	if err := kvs.Set(prefsMemoryHeadroomKey, int64(3)<<30); err != nil {
		t.Fatalf("seed pref: %v", err)
	}
	b := budgettest.New(budget.MachineTokens())
	wireHeadroom(b, kvs, nil)
	if got := b.Headroom(); got != 3<<30 {
		t.Errorf("gate after wireHeadroom = %d, want %d (the stored 3 GiB)", got, int64(3)<<30)
	}

	// Unset → the 1024 MB (1 GiB) default, from the same wire.
	b2 := budgettest.New(budget.MachineTokens())
	wireHeadroom(b2, kvstore.New(), nil)
	if got := b2.Headroom(); got != budget.DefaultHeadroom {
		t.Errorf("gate with an unset pref = %d, want the default %d", got, budget.DefaultHeadroom)
	}
}

// TestFirstReservePrefKeyAndDefault pins the "first-job reserve" setting's
// storage key and its default: unset reads as budget.FirstJobReserve
// (4 GiB, shown as 4096 MB) on the pref, the live budget and the control.
func TestFirstReservePrefKeyAndDefault(t *testing.T) {
	if prefsFirstReserveKey != "first_job_reserve" {
		t.Errorf("first-job reserve key = %q, want %q", prefsFirstReserveKey, "first_job_reserve")
	}
	if budget.FirstJobReserve != 4<<30 {
		t.Errorf("budget.FirstJobReserve = %d, want 4 GiB (the default must not move)", budget.FirstJobReserve)
	}
	svc := &LibraryService{kvs: kvstore.New(), budget: budgettest.New(budget.MachineTokens())}
	if got := svc.GetFirstReserve(); got.Value != 4096 || got.Max != memoryHeadroomMaxMB {
		t.Errorf("unset first-job reserve = %+v, want {Value:4096 Max:%d}", got, memoryHeadroomMaxMB)
	}
	if got := firstReservePref(svc.kvs); got != budget.FirstJobReserve {
		t.Errorf("pipeline read = %d, want the default %d", got, budget.FirstJobReserve)
	}
}

// TestFirstReserveRoundTrip mirrors TestMemoryHeadroomRoundTrip for the
// reserve: Set sticks in MB, re-applies to the LIVE budget at once, and
// clamps into [0, Max]; 0 is a legal value (no extra reserve).
func TestFirstReserveRoundTrip(t *testing.T) {
	b := budgettest.New(budget.MachineTokens())
	svc := &LibraryService{kvs: kvstore.New(), budget: b}

	if err := svc.SetFirstReserve(512); err != nil {
		t.Fatalf("SetFirstReserve(512): %v", err)
	}
	if got := svc.GetFirstReserve().Value; got != 512 {
		t.Errorf("Get after Set(512) = %d, want 512", got)
	}
	if got := firstReservePref(svc.kvs); got != 512<<20 {
		t.Errorf("pipeline read after Set(512) = %d, want %d", got, int64(512)<<20)
	}
	if got := b.FirstReserve(); got != 512<<20 {
		t.Errorf("live budget after Set(512) = %d, want %d: the save must apply without a restart", got, int64(512)<<20)
	}

	if err := svc.SetFirstReserve(memoryHeadroomMaxMB + 5); err != nil {
		t.Fatalf("SetFirstReserve(max+5): %v", err)
	}
	if got := svc.GetFirstReserve().Value; got != memoryHeadroomMaxMB {
		t.Errorf("Get after Set(max+5) = %d, want the ceiling %d", got, memoryHeadroomMaxMB)
	}

	if err := svc.SetFirstReserve(-3); err != nil {
		t.Fatalf("SetFirstReserve(-3): %v", err)
	}
	if got := svc.GetFirstReserve().Value; got != 0 || firstReservePref(svc.kvs) != 0 || b.FirstReserve() != 0 {
		t.Errorf("after Set(-3): Get = %d, pipeline = %d, live = %d, want 0/0/0",
			svc.GetFirstReserve().Value, firstReservePref(svc.kvs), b.FirstReserve())
	}
}

// TestFirstReserveCorruptFallsBackAtStartup: an unreadable stored value
// reads as the default, and the startup wiring applies that default.
func TestFirstReserveCorruptFallsBackAtStartup(t *testing.T) {
	kvs := kvstore.New()
	if err := kvs.Set(prefsFirstReserveKey, "lots"); err != nil {
		t.Fatalf("seed corrupt pref: %v", err)
	}
	if got := firstReservePref(kvs); got != budget.FirstJobReserve {
		t.Errorf("pipeline read with a corrupt pref = %d, want the default %d", got, budget.FirstJobReserve)
	}
	b := budgettest.New(budget.MachineTokens())
	b.SetFirstReserve(0)
	wireHeadroom(b, kvs, nil)
	if got := b.FirstReserve(); got != budget.FirstJobReserve {
		t.Errorf("live reserve after startup with a corrupt pref = %d, want the default", got)
	}
}

// TestWireHeadroomAppliesFirstReserve pins that the one shared startup
// wiring carries the reserve as well as the headroom: a stored value is
// applied to the budget, and the headroom is still applied alongside it.
func TestWireHeadroomAppliesFirstReserve(t *testing.T) {
	kvs := kvstore.New()
	if err := kvs.Set(prefsFirstReserveKey, int64(256)<<20); err != nil {
		t.Fatalf("seed pref: %v", err)
	}
	if err := kvs.Set(prefsMemoryHeadroomKey, int64(2)<<30); err != nil {
		t.Fatalf("seed headroom: %v", err)
	}
	b := budgettest.New(budget.MachineTokens())
	wireHeadroom(b, kvs, nil)
	if got := b.FirstReserve(); got != 256<<20 {
		t.Errorf("reserve after wireHeadroom = %d, want %d (the stored 256 MB)", got, int64(256)<<20)
	}
	if got := b.Headroom(); got != 2<<30 {
		t.Errorf("headroom after wireHeadroom = %d, want %d", got, int64(2)<<30)
	}
}
