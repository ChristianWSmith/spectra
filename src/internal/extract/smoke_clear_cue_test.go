package extract

import (
	"context"
	"io"
	"os"
	"sort"
	"testing"

	"github.com/klauspost/compress/zstd"
	demoinfocs "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/events"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/msg"

	"github.com/ChristianWSmith/spectra/internal/mappack"
)

// Characterization: when does the `SmokeGrenade.Clear` soundevent fire?
// The local install maps SmokeGrenade.Clear → sounds/weapons/smokegrenade/
// smoke_clear.vsnd (the only smoke-clearing-name cue; cs2find events smoke,
// 2026-12-05) and spectra captures it nowhere — the SOS tables carry no such
// name. CS2.md "HE/C4 explosions ⇄ smoke" leaves its trigger as an open
// question: natural expire? HE-in-smoke? something else?
//
// This probe re-parses the golden demo with the sound_diag SOS pattern
// (CMsgSosStartSoundEvent → soundevent hash), counts every message whose
// hash is mappack.SoundEventHash("SmokeGrenade.Clear"), and correlates each
// occurrence against the nearest smokegrenade_expired and hegrenade_detonate
// ticks. A zero census is a result, not a failure.
//
// Skips in -short and when the golden demo is absent or an LFS pointer.
// No network.
func TestGoldenSmokeClearCueCensus(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping full-demo parse in -short mode")
	}
	path := "../../../golden/de_cache.dem.zst"
	f, err := os.Open(path)
	if err != nil {
		t.Skipf("golden de_cache demo absent (git lfs pull): %v", err)
	}
	magic := make([]byte, 4)
	if _, err := io.ReadFull(f, magic); err != nil {
		f.Close()
		t.Fatal(err)
	}
	if magic[0] != 0x28 || magic[1] != 0xb5 {
		f.Close()
		t.Skip("golden de_cache demo is an LFS pointer, not pulled")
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

	clearHash := mappack.SoundEventHash("SmokeGrenade.Clear")

	var (
		clears   []int // ticks of SmokeGrenade.Clear SOS messages
		expire   []int // smokegrenade_expired ticks (typed SmokeExpired)
		heDets   []int // hegrenade_detonate ticks (typed HeExplode)
		smokeDet []int // smokegrenade_detonate ticks (typed SmokeStart)
		totalSOS int
		round    int
		roundOf  = map[int]int{} // tick → round, for the same-round check
	)
	p.RegisterNetMessageHandler(func(m *msg.CMsgSosStartSoundEvent) {
		totalSOS++
		if m.GetSoundeventHash() != clearHash {
			return
		}
		tick := p.GameState().IngameTick()
		clears = append(clears, tick)
		roundOf[tick] = round
	})
	p.RegisterEventHandler(func(e events.SmokeExpired) {
		tick := p.GameState().IngameTick()
		expire = append(expire, tick)
		roundOf[tick] = round
	})
	p.RegisterEventHandler(func(e events.HeExplode) {
		tick := p.GameState().IngameTick()
		heDets = append(heDets, tick)
		roundOf[tick] = round
	})
	p.RegisterEventHandler(func(e events.SmokeStart) {
		smokeDet = append(smokeDet, p.GameState().IngameTick())
	})
	p.RegisterEventHandler(func(events.RoundStart) { round++ })

	if err := p.ParseToEnd(context.Background()); err != nil && err != demoinfocs.ErrUnexpectedEndOfDemo {
		t.Fatalf("parse golden de_cache: %v", err)
	}

	t.Logf("SmokeGrenade.Clear hash=0x%08X occurrences=%d (of %d SOS messages) | smokegrenade_expired=%d smokegrenade_detonate=%d hegrenade_detonate=%d",
		clearHash, len(clears), totalSOS, len(expire), len(smokeDet), len(heDets))

	nearest := func(tick int, recs []int) (int, int, bool) {
		best, bestD := 0, 1<<62
		for _, r := range recs {
			d := absInt(r - tick)
			if d < bestD {
				best, bestD = r, d
			}
		}
		if bestD == 1<<62 {
			return 0, 0, false
		}
		return best, tick - best, true
	}
	sameRound := func(a, b int) bool { return roundOf[a] == roundOf[b] && roundOf[a] != 0 }

	nearExpire, nearHE, nearDet := 0, 0, 0
	sameRoundExpire, sameRoundHE := 0, 0
	var expDeltas, heDeltas []int
	for _, c := range clears {
		if e, d, ok := nearest(c, expire); ok {
			expDeltas = append(expDeltas, d)
			if absInt(d) <= 2 {
				nearExpire++
			}
			if sameRound(c, e) {
				sameRoundExpire++
			}
		}
		if h, d, ok := nearest(c, heDets); ok {
			heDeltas = append(heDeltas, d)
			if absInt(d) <= 2 {
				nearHE++
			}
			if sameRound(c, h) {
				sameRoundHE++
			}
		}
		if _, _, ok := nearest(c, smokeDet); ok {
			nearDet++
		}
	}
	sort.Ints(expDeltas)
	sort.Ints(heDeltas)
	t.Logf("correlation: |clear-expire|<=2: %d/%d (same round %d) | |clear-HEdet|<=2: %d/%d (same round %d) | nearest smoke det: %d/%d",
		nearExpire, len(clears), sameRoundExpire, nearHE, len(clears), sameRoundHE, nearDet, len(clears))
	t.Logf("nearest-expire delta ticks (sorted): %v", expDeltas)
	t.Logf("nearest-HE delta ticks (sorted): %v", heDeltas)
	for i, c := range clears {
		t.Logf("clear #%d at tick %d round %d", i+1, c, roundOf[c])
	}

	// ---- pins: first clean run, 2026-12-05 ----
	if len(smokeDet) == 0 || len(expire) == 0 {
		t.Fatalf("no smoke lifecycle events in the golden demo (det=%d expire=%d)", len(smokeDet), len(expire))
	}
	// The census itself: SmokeGrenade.Clear (hash 0x8289A36F) NEVER fires in
	// the golden de_cache demo — 0 occurrences among 25266 SOS messages
	// across 127 detonations and 118 natural expires, and 81 HE detonations.
	// Its trigger is not exercised by this pool (nothing to correlate).
	if len(clears) != 0 {
		t.Errorf("SmokeGrenade.Clear fired %d times — re-run the correlation, the trigger is observable now", len(clears))
	}
	if totalSOS < 25000 {
		t.Errorf("only %d SOS messages seen, want ≥25000 (census would be meaningless)", totalSOS)
	}
	if len(smokeDet) != 127 || len(expire) != 118 {
		t.Errorf("smoke det=%d expire=%d, want 127/118", len(smokeDet), len(expire))
	}
}
