package extract

import (
	"context"
	"fmt"
	"testing"

	demoinfocs "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/events"
)

// Characterization: the fire-cell sampler (firecells.go) must agree
// with the golden per-cell pin (TestGoldenInfernoCellsNetworked, which
// reads the raw props through its own handlers). Two passes over the
// golden demo:
//
//  1. the SAMPLER pass — Parse with FireCells wired: how many fires
//     (round+entity), cells, births and deaths the change-compressed
//     stream actually delivers, plus the grenade row digest (both
//     sidecar streams ride one FrameDone block — the cell stream must
//     leave every stored row byte-identical);
//
//  2. the RAW PROBE pass — a bare demoinfocs parser over the same demo
//     that replicates the golden pin's frame-to-frame counter EXACTLY
//     (its number must come out as the published 9239), re-counts the
//     SAME props reset-free (births / ignitions / deaths), and checks
//     the observation coverage the sampler's gating depends on (PVS,
//     flag, count).
//
// Why both: the pin's 9239 counts a per-frame recount artifact — every
// time m_fireCount grows the counter's prevFlags array is re-made
// (zeroed), so every currently-burning cell is counted as a "flip"
// again (measured on golden: 6613 of the 9239 are such recounts, over
// 876 growth frames). The REAL transitions are the births and deaths,
// and the sampler delivers exactly those: its stream is the truth, the
// pin's counter is the historical total. Agreement therefore means:
// same generation count (88), full observation coverage (the probe
// never finds an inferno frame the sampler would skip), and the
// sampler's births/deaths == the probe's reset-free births/deaths.
//
// Skip-if-absent: needs the LFS-pulled golden de_cache demo, skips in
// -short (two whole-demo parses). No network.
func TestGoldenFireCellsAgreeWithPin(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping golden-demo parse in -short mode")
	}

	// ---- pass 1: the sampler ----
	sink := &recordingFireSink{}
	m, err := Parse(context.Background(), openGoldenDemo(t), ParseOptions{FireCells: sink})
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	// The stored rows are untouched by the cell stream (the digest pin
	// captured before either sidecar stream existed).
	digest, counts := grenadeRowDigest(m)
	if digest != grenadeRowDigestPin {
		t.Errorf("grenade rows changed with the fire-cell sink wired:\n got %s\nwant %s",
			digest, grenadeRowDigestPin)
	}
	t.Logf("grenade row counts: %v", counts)

	type fireKey struct{ round, entity int }
	type cellKey struct {
		fireKey
		cell int
	}
	fires := map[fireKey]bool{}
	cells := map[cellKey][]FireCellSample{}
	orderOK := true
	var sFirsts, sBirths, sDeaths, sIgnitions int
	for _, d := range sink.samples {
		s := d.Sample
		fires[fireKey{d.Round, s.Entity}] = true
		ck := cellKey{fireKey{d.Round, s.Entity}, s.Cell}
		prev := cells[ck]
		if len(prev) > 0 {
			last := prev[len(prev)-1]
			if s.Tick < last.Tick {
				orderOK = false
			}
			if s.Burning != last.Burning {
				if s.Burning {
					sIgnitions++
				} else {
					sDeaths++
				}
			}
		} else {
			sFirsts++
			if s.Burning {
				sBirths++
			}
		}
		cells[ck] = append(prev, s)
	}
	maxCells := 0
	perFireCells := map[fireKey]int{}
	for ck := range cells {
		perFireCells[ck.fireKey]++
	}
	for _, n := range perFireCells {
		if n > maxCells {
			maxCells = n
		}
	}
	t.Logf("sampler: samples=%d fires=%d cells=%d firsts=%d(burning=%d) deaths=%d ignitions=%d maxCells=%d tickOrder=%v",
		len(sink.samples), len(fires), len(cells), sFirsts, sBirths, sDeaths, sIgnitions, maxCells, orderOK)

	// ---- pass 2: the raw probe ----
	pr := probeGolden(t)
	t.Logf("probe: gens=%d goldenFlips=%d inflation=%d growthFrames=%d birthsAtGrowth=%d deathsAtGrowth=%d | births=%d ignitions=%d deaths=%d | frames=%d outPVS=%d flagMiss+countMiss=%d",
		pr.gens, pr.goldenFlips, pr.inflation, pr.growthFrames, pr.birthsAtGrowth, pr.deathsAtGrowth,
		pr.births, pr.ignitions, pr.deaths, pr.frames, pr.outPVS, pr.flagMiss+pr.countMiss)

	// ---- agreement ----
	if len(fires) != pr.gens || pr.gens != 88 {
		t.Errorf("fires: sampler=%d probe=%d, want 88/88 (the pin's generation count)",
			len(fires), pr.gens)
	}
	if pr.goldenFlips != goldenCellFlips {
		t.Errorf("probe's golden-style counter came out %d, the pin says %d (the probe no longer replicates the pin)",
			pr.goldenFlips, goldenCellFlips)
	}
	// Observation coverage: the sampler's PVS/count/flag gates must
	// never skip a frame the props were readable in — otherwise it
	// would miss a real transition (a bug, never accepted).
	if pr.outPVS != 0 {
		t.Errorf("%d inferno frames were outside the PVS — the sampler would skip them (stale-prop risk unquantified)",
			pr.outPVS)
	}
	if pr.flagMiss != 0 || pr.countMiss != 0 {
		t.Errorf("props unreadable on some frames: flagMiss=%d countMiss=%d", pr.flagMiss, pr.countMiss)
	}
	// The real transitions, both counters over the same props.
	if sBirths != pr.births || sDeaths != pr.deaths || sIgnitions != pr.ignitions {
		t.Errorf("sampler transitions (birth=%d ignite=%d death=%d) disagree with the reset-free probe (birth=%d ignite=%d death=%d)",
			sBirths, sIgnitions, sDeaths, pr.births, pr.ignitions, pr.deaths)
	}
	// Every cell's first sample is its birth (born burning), one first
	// per cell, never a mid-stream re-birth.
	if sFirsts != len(cells) {
		t.Errorf("firsts=%d over %d cells — a cell emitted more than its one birth sample", sFirsts, len(cells))
	}
	if !orderOK {
		t.Error("samples arrived out of tick order within a cell")
	}
	if maxCells > 16 {
		t.Errorf("sampler saw %d cells in one fire, the networked grid tops out at 16", maxCells)
	}
	if sDeaths == 0 {
		t.Error("no cell deaths observed — partial extinguish must be observable")
	}
	// The pin's number decomposes exactly: every counted flip is a
	// birth-at-growth, a pre-existing burning cell re-counted by the
	// prevFlags re-make, or a real ignition/death on a non-growth frame
	// (a real death AT a growth frame is invisible to the pin's counter —
	// the re-made flags read false==false — hence the double subtraction).
	if counted := pr.birthsAtGrowth + pr.inflation + pr.deaths + pr.ignitions - 2*pr.deathsAtGrowth; counted != pr.goldenFlips {
		t.Errorf("birthsAtGrowth(%d)+inflation(%d)+deaths(%d)+ignitions(%d)-2*deathsAtGrowth(%d)=%d != goldenFlips(%d) — the decomposition is wrong",
			pr.birthsAtGrowth, pr.inflation, pr.deaths, pr.ignitions, pr.deathsAtGrowth, counted, pr.goldenFlips)
	}
}

// goldenCellFlips — TestGoldenInfernoCellsNetworked's pinned total of
// per-cell m_bFireIsBurning changes over the golden demo (9239,
// captured 2026-12-05). The probe pass replicates it exactly (see the
// decomposition assertion): most of it is the prevFlags re-make recount
// at m_fireCount growth, not distinct transitions — the sampler
// delivers the distinct transitions.
const goldenCellFlips = 9239

// recordingFireSink captures the delivered samples (extract's own test
// seam — sidecar cannot be imported from this package: it imports
// extract). Round labels ride each delivery, as they do the flame-out
// stamps (AddFireOut).
type recordingFireSink struct {
	samples []deliveredFireSample
	outs    []deliveredFireOut
}

type deliveredFireSample struct {
	Round  int
	Sample FireCellSample
}

type deliveredFireOut struct {
	Round  int
	Entity int
	Tick   int
}

func (sn *recordingFireSink) AddFireCells(round int, samples []FireCellSample) error {
	for _, s := range samples {
		sn.samples = append(sn.samples, deliveredFireSample{Round: round, Sample: s})
	}
	return nil
}

func (sn *recordingFireSink) AddFireOut(round, entity, tick int) error {
	sn.outs = append(sn.outs, deliveredFireOut{Round: round, Entity: entity, Tick: tick})
	return nil
}

// probeGolden runs a bare demoinfocs parser over the golden demo with
// its own FrameDone counter: the golden pin's exact frame-to-frame
// arithmetic (prevFlags re-made at m_fireCount growth), a reset-free
// re-count of the same props, and the observation-coverage tallies.
type probeResult struct {
	gens              int
	frames            int
	outPVS            int
	flagMiss          int
	countMiss         int
	goldenFlips       int
	growthFrames      int
	inflation         int // burning cells re-counted at growth frames
	births            int
	birthsAtGrowth    int
	ignitions         int
	deaths            int
	deathsAtGrowth    int
	ignitionsAtGrowth int
}

func probeGolden(t *testing.T) probeResult {
	t.Helper()
	p := demoinfocs.NewParser(openGoldenDemo(t))
	defer func() { _ = p.Close() }()

	type gen struct {
		frames, outPVS, flagMiss, countMiss               int
		n, prevN                                          int
		growthFrames, inflation                           int
		prevCell                                          map[int]bool
		births, ignitions, deaths                         int
		birthsAtGrowth, deathsAtGrowth, ignitionsAtGrowth int
		prevFrame                                         bool
		prevFlags                                         []bool
		goldenFlips                                       int
	}
	alive := map[int]*gen{}
	all := []*gen{}

	p.RegisterEventHandler(func(events.FrameDone) {
		infs := p.GameState().Infernos()
		for id := range alive {
			if _, ok := infs[id]; !ok {
				delete(alive, id) // ids recycle: a reopened id starts fresh
			}
		}
		for _, inf := range infs {
			if inf.Entity == nil {
				continue
			}
			g := alive[inf.Entity.ID()]
			if g == nil {
				g = &gen{prevCell: map[int]bool{}}
				alive[inf.Entity.ID()] = g
				all = append(all, g)
			}
			g.frames++
			ent := inf.Entity
			if !ent.InPVS() {
				g.outPVS++
				continue
			}
			cv, ok := ent.PropertyValue("m_fireCount")
			if !ok {
				g.countMiss++
				continue
			}
			n, _ := cv.Any.(int32)
			g.n = int(n)
			prevN := g.prevN
			if n > int32(len(g.prevFlags)) {
				// The pin's counter re-makes (zeroes) prevFlags here, so
				// this frame re-counts every burning cell as a flip.
				g.prevFlags = make([]bool, n)
				if prevN > 0 {
					g.growthFrames++
					for i := 0; i < int(n); i++ {
						if existed, was := g.prevCell[i]; existed && was {
							g.inflation++ // pre-existing cell re-counted
						}
					}
				}
			}
			g.prevN = int(n)
			grew := int(n) > prevN
			flagsPresent := false
			for i := int32(0); i < n; i++ {
				fv, ok := ent.PropertyValue(fmt.Sprintf("m_bFireIsBurning.%04d", i))
				if !ok {
					g.flagMiss++
					continue
				}
				flagsPresent = true
				burning, _ := fv.Any.(bool)
				if g.prevFrame && burning != g.prevFlags[i] {
					g.goldenFlips++
				}
				g.prevFlags[i] = burning
				// Reset-free re-count over the same props: a cell index
				// not seen last frame is a BIRTH (only classifiable as a
				// growth-frame birth when n grew this frame); an existing
				// cell that changed is a real ignition/death.
				prev, existed := g.prevCell[int(i)]
				if !existed {
					if burning {
						g.births++
						if g.prevFrame && grew {
							g.birthsAtGrowth++
						}
					}
				} else if prev != burning {
					if burning {
						g.ignitions++
						if grew {
							g.ignitionsAtGrowth++
						}
					} else {
						g.deaths++
						if grew {
							g.deathsAtGrowth++
						}
					}
				}
				g.prevCell[int(i)] = burning
			}
			g.prevFrame = flagsPresent
		}
	})
	if err := p.ParseToEnd(context.Background()); err != nil {
		t.Fatalf("probe parse: %v", err)
	}

	var r probeResult
	for _, g := range all {
		r.gens++
		r.frames += g.frames
		r.outPVS += g.outPVS
		r.flagMiss += g.flagMiss
		r.countMiss += g.countMiss
		r.goldenFlips += g.goldenFlips
		r.growthFrames += g.growthFrames
		r.inflation += g.inflation
		r.births += g.births
		r.birthsAtGrowth += g.birthsAtGrowth
		r.ignitions += g.ignitions
		r.ignitionsAtGrowth += g.ignitionsAtGrowth
		r.deaths += g.deaths
		r.deathsAtGrowth += g.deathsAtGrowth
	}
	return r
}
