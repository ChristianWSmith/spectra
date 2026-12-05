package extract

import (
	"context"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/klauspost/compress/zstd"
	demoinfocs "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/events"
	st "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/sendtables"
)

// Characterization: do CS2 demos transmit door entities, their open/closed
// state, and their actual pose? This pins the gate finding for state-aware
// door occlusion — doors in the render geometry were excluded because "a kill
// can happen with [the door] in another state", and this test records that
// the demo stream carries exactly what would be needed to know that state.
//
// Observed on the golden de_nuke demo (2026-12-04): door entities
// (CPropDoorRotating) are transmitted while in PVS, carry m_eDoorState
// (DoorState_t: 0 closed, 1 opening, 2 open, 3 closing, 4 ajar) with live
// transitions, and carry their pose — CBodyComponent.m_angRotation updates
// every tick of a swing (0° → ±90°), so the open leaf's actual position in
// space is in the stream, not just its open/closed state. Brush doors
// (func_door) are NOT covered here: no probed local demo contains one.
//
// History: the deleted kill-corpus harnesses (doors_test.go, blocker_test.go,
// removed with the dev-probe cleanup) asked the same question from the other
// side — which blocked kills sit near a door. Their helpers (EntityOrigins,
// occluderFor, denseClearFrame, AnyClear, sidecar.Load) no longer exist, so
// this test pins the demo-side fact directly instead of porting them.
//
// Skip-if-absent: needs the LFS-pulled golden de_nuke demo; skips in -short
// (it parses the whole demo, like the other golden tests).
func TestGoldenNukeDoorStateTransmitted(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping full-demo parse in -short mode")
	}
	path := "../../../golden/de_nuke.dem.zst"
	f, err := os.Open(path)
	if err != nil {
		t.Skipf("golden de_nuke demo absent (git lfs pull): %v", err)
	}
	magic := make([]byte, 4)
	if _, err := io.ReadFull(f, magic); err != nil {
		f.Close()
		t.Fatal(err)
	}
	// An LFS pointer file is not a zstd demo.
	if magic[0] != 0x28 || magic[1] != 0xb5 {
		f.Close()
		t.Skip("golden de_nuke demo is an LFS pointer, not pulled")
	}
	src := io.MultiReader(magicReader(magic), f)
	dec, err := zstd.NewReader(src)
	if err != nil {
		f.Close()
		t.Fatal(err)
	}
	defer f.Close()
	defer dec.Close()

	p := demoinfocs.NewParser(dec)
	defer func() { _ = p.Close() }()

	doorEntities := 0
	stateUpdates := 0
	poseUpdates := 0
	stateValues := map[int]bool{}
	killsWithDoor := 0
	killsTotal := 0
	registered := map[int]bool{}

	p.RegisterEventHandler(func(e events.Kill) {
		killsTotal++
		gs := p.GameState()
		for _, ent := range gs.Entities() {
			if ent == nil || ent.ServerClass() == nil {
				continue
			}
			if !strings.Contains(strings.ToLower(ent.ServerClass().Name()), "door") {
				continue
			}
			if _, ok := ent.PropertyValue("m_eDoorState"); ok {
				killsWithDoor++
				break
			}
		}
	})

	p.RegisterEventHandler(func(events.FrameDone) {
		gs := p.GameState()
		for id, ent := range gs.Entities() {
			if ent == nil || ent.ServerClass() == nil {
				continue
			}
			if !strings.Contains(strings.ToLower(ent.ServerClass().Name()), "door") {
				continue
			}
			if _, ok := ent.PropertyValue("m_eDoorState"); !ok {
				continue
			}
			if !registered[id] {
				registered[id] = true
				doorEntities++
				if v, ok := ent.PropertyValue("m_eDoorState"); ok && v.Any != nil {
					stateValues[propInt(v)] = true
				}
				for _, prop := range ent.Properties() {
					name := prop.Name()
					if name != "m_eDoorState" && name != "CBodyComponent.m_angRotation" {
						continue
					}
					prop := prop
					prop.OnUpdate(func(v st.PropertyValue) {
						if name == "m_eDoorState" {
							stateUpdates++
							if v.Any != nil {
								stateValues[propInt(v)] = true
							}
						} else {
							poseUpdates++
						}
					})
				}
			}
		}
	})

	if err := p.ParseToEnd(context.Background()); err != nil {
		t.Fatalf("parse golden de_nuke: %v", err)
	}

	t.Logf("doors=%d stateUpdates=%d poseUpdates=%d stateValues=%v kills=%d killsWithDoorInStream=%d",
		doorEntities, stateUpdates, poseUpdates, stateValues, killsTotal, killsWithDoor)

	if doorEntities == 0 {
		t.Error("no door entities with m_eDoorState in the demo stream")
	}
	if stateUpdates == 0 {
		t.Error("no m_eDoorState transitions: door state is not observable over time")
	}
	if poseUpdates == 0 {
		t.Error("no CBodyComponent.m_angRotation updates: door pose is not transmitted")
	}
	// The demo must show a door actually open at some point (state 2) — a
	// stream where every door stays closed would not justify state-aware
	// occlusion either way.
	open := false
	for v := range stateValues {
		if v == 2 {
			open = true
		}
	}
	if !open {
		t.Error("no door ever reached DOOR_STATE_OPEN in the demo")
	}
	if killsTotal > 0 && killsWithDoor == 0 {
		t.Error("no kill had a door entity in the stream: state at kill time is unobservable")
	}
}

// propInt reads an enum property as int whatever integer width the decoder
// chose (m_eDoorState arrives as uint64 on this build); -1 for a nil value.
func propInt(v st.PropertyValue) int {
	switch n := v.Any.(type) {
	case int:
		return n
	case int32:
		return int(n)
	case int64:
		return int(n)
	case uint32:
		return int(n)
	case uint64:
		return int(n)
	default:
		return -1
	}
}
