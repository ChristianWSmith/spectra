package main

import (
	"testing"

	"github.com/wailsapp/wails/v3/pkg/services/kvstore"

	"github.com/ChristianWSmith/spectra/internal/budget"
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

// TestMemoryHeadroomRoundTrip pins the Settings control's contract,
// mirroring TestParallelWorkRoundTrip: unset (or corrupt) reads as the
// DEFAULT (1 GiB — the owner's spec, the same constant the budget
// defaults to), Set sticks, out-of-range values clamp into [0, Max] on
// the way in, the pipeline-side read (memoryHeadroomPref — what main
// wires the budget with) reads the SAME key, and Set re-gates the LIVE
// budget (b.Headroom follows): display half, stored pref and gate never
// disagree. The pref stores BYTES, the control speaks GB.
func TestMemoryHeadroomRoundTrip(t *testing.T) {
	b := budget.New(budget.MachineTokens())
	svc := &LibraryService{kvs: kvstore.New(), budget: b}

	if got := svc.GetMemoryHeadroom(); got.Value != 1 || got.Max != memoryHeadroomMaxGB {
		t.Errorf("unset pref = %+v, want {Value:1 Max:%d} (default = 1 GiB)", got, memoryHeadroomMaxGB)
	}
	if got := memoryHeadroomPref(svc.kvs); got != budget.DefaultHeadroom {
		t.Errorf("pipeline read = %d, want the default %d (1 GiB)", got, budget.DefaultHeadroom)
	}
	if got := b.Headroom(); got != budget.DefaultHeadroom {
		t.Errorf("live budget gate = %d, want the default %d", got, budget.DefaultHeadroom)
	}

	// Set sticks, in the control's unit (GB) and the gate's (bytes).
	if err := svc.SetMemoryHeadroom(4); err != nil {
		t.Fatalf("SetMemoryHeadroom(4): %v", err)
	}
	if got := svc.GetMemoryHeadroom().Value; got != 4 {
		t.Errorf("Get after Set(4) = %d, want 4", got)
	}
	if got := memoryHeadroomPref(svc.kvs); got != 4<<30 {
		t.Errorf("pipeline read after Set(4) = %d, want %d (4 GiB in bytes)", got, int64(4)<<30)
	}
	if got := b.Headroom(); got != 4<<30 {
		t.Errorf("live gate after Set(4) = %d, want %d — the save must re-gate without a restart", got, int64(4)<<30)
	}

	// Above the ceiling clamps — never a value the control cannot show.
	if err := svc.SetMemoryHeadroom(memoryHeadroomMaxGB + 5); err != nil {
		t.Fatalf("SetMemoryHeadroom(max+5): %v", err)
	}
	if got := svc.GetMemoryHeadroom().Value; got != memoryHeadroomMaxGB {
		t.Errorf("Get after Set(max+5) = %d, want the ceiling %d", got, memoryHeadroomMaxGB)
	}
	if got, gate := memoryHeadroomPref(svc.kvs), b.Headroom(); got != int64(memoryHeadroomMaxGB)<<30 || gate != got {
		t.Errorf("pipeline = %d, live gate = %d, want both at the ceiling %d", got, gate, int64(memoryHeadroomMaxGB)<<30)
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

	// A corrupt value falls back to the DEFAULT (1 GiB) the next time the
	// budget is wired (wireHeadroom — what main runs at startup), never
	// to 0 (which would silently disable the gate the user asked for).
	// Until that startup the live gate keeps the last good value, which
	// is what Get reports (the effective setting).
	if err := svc.kvs.Set(prefsMemoryHeadroomKey, "lots"); err != nil {
		t.Fatalf("seed corrupt pref: %v", err)
	}
	if got := memoryHeadroomPref(svc.kvs); got != budget.DefaultHeadroom {
		t.Errorf("pipeline read with a corrupt pref = %d, want the default %d (1 GiB)", got, budget.DefaultHeadroom)
	}
	wireHeadroom(b, svc.kvs, nil) // the startup half
	if got := svc.GetMemoryHeadroom().Value; got != 1 {
		t.Errorf("Get after startup with a corrupt pref = %d, want the default 1", got)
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
	b := budget.New(budget.MachineTokens())
	wireHeadroom(b, kvs, nil)
	if got := b.Headroom(); got != 3<<30 {
		t.Errorf("gate after wireHeadroom = %d, want %d (the stored 3 GiB)", got, int64(3)<<30)
	}

	// Unset → the 1 GiB default, from the same wire.
	b2 := budget.New(budget.MachineTokens())
	wireHeadroom(b2, kvstore.New(), nil)
	if got := b2.Headroom(); got != budget.DefaultHeadroom {
		t.Errorf("gate with an unset pref = %d, want the default %d", got, budget.DefaultHeadroom)
	}
}
