package extract

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/klauspost/compress/zstd"
	demoinfocs "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/events"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/option"

	"github.com/ChristianWSmith/spectra/internal/smokerule"
	"github.com/ChristianWSmith/spectra/internal/smokevox"
)

// TestSmokeGrowthEvidence is an opt-in diagnostic: it parses one demo
// (SMOKE_DEMO = path to a .dem.zst) and dumps every smoke's decoded voxel
// journal as JSON (SMOKE_GROWTH_OUT = output directory, default a temp dir)
// for offline analysis of growth speed and reach:
//
//   - observed ticks: for each journal size change, the demo tick it was
//     first seen at and how many complete frames it held, so frame n's
//     real arrival tick is the first observation with more than n frames;
//   - seed cells with their raw 5 state bytes;
//   - per-frame rejection cells (x,y,z), and the stop-seeding flag;
//   - our model's cell births (smokevox.Reconstruct at det + 7n).
//
// Capture mirrors Parse: the same smokeVoxSampler (generations, lifecycle
// pairing) drives the journal; a parallel observer records size changes.
// Skips unless SMOKE_DEMO is set. No assertions beyond a sanity floor.
func TestSmokeGrowthEvidence(t *testing.T) {
	demoPath := os.Getenv("SMOKE_DEMO")
	if demoPath == "" {
		t.Skip("SMOKE_DEMO not set")
	}
	outDir := os.Getenv("SMOKE_GROWTH_OUT")
	if outDir == "" {
		outDir = t.TempDir()
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatal(err)
	}

	f, err := os.Open(demoPath)
	if err != nil {
		t.Fatalf("open demo: %v", err)
	}
	defer f.Close()
	zr, err := zstd.NewReader(f)
	if err != nil {
		t.Fatalf("zstd.NewReader: %v", err)
	}
	defer zr.Close()

	p := demoinfocs.NewParser(zr,
		option.IgnorePacketEntitiesPanic(true),
		option.MsgQueueBufferSize(0),
	)
	defer func() { _ = p.Close() }()

	voxSampler := &smokeVoxSampler{}
	round := 0
	obs := map[*smokeVoxGen]*growthObs{}

	p.RegisterEventHandler(func(events.RoundStart) { round++ })
	p.RegisterEventHandler(func(e events.SmokeStart) {
		voxSampler.noteDet(e, p.GameState().IngameTick())
	})
	p.RegisterEventHandler(func(e events.SmokeExpired) {
		voxSampler.noteExp(e, p.GameState().IngameTick())
	})
	p.RegisterEventHandler(func(events.FrameDone) {
		tick := p.GameState().IngameTick()
		gs := p.GameState()
		voxSampler.frame(round, tick, gs)
		for _, g := range voxSampler.alive {
			proj, ok := gs.GrenadeProjectiles()[g.id]
			if !ok || proj.Entity == nil {
				continue
			}
			o := obs[g]
			if o == nil {
				o = &growthObs{}
				obs[g] = o
			}
			size, ok := smokeVoxNumProp(proj.Entity, "m_nVoxelFrameDataSize")
			if !ok || size <= o.lastSize {
				continue
			}
			buf := readSmokeVoxBuf(proj.Entity)
			if buf == nil || int64(len(buf)) < size {
				continue
			}
			o.lastSize = size
			o.changes = append(o.changes, [3]int{tick, int(size), completeFrames(buf[:size])})
		}
	})

	if err := p.ParseToEnd(context.Background()); err != nil {
		t.Fatalf("ParseToEnd: %v", err)
	}

	dump := growthDump{Demo: filepath.Base(demoPath), TickRate: p.TickRate()}
	for _, g := range voxSampler.gens {
		if g.size <= 0 || int64(len(g.buf)) < g.size {
			continue
		}
		det := smokerule.NearestLifecycle(lifeRecs(voxSampler.dets), g.raw(), -64, 0)
		sm := growthSmoke{Entity: g.id, Round: g.round, DetTick: det.Tick, FirstTick: g.firstTick, LastTick: g.lastTick}
		if det.Tick == 0 {
			sm.DetTick = g.firstTick
		}
		if det.HasPos {
			sm.Det = [3]float64{det.X, det.Y, det.Z}
		} else if g.haveOrigin {
			sm.Det = [3]float64{g.lastX, g.lastY, g.lastZ}
			sm.DetFromObs = true
		} else {
			continue
		}
		if exp := smokerule.NearestLifecycle(lifeRecs(voxSampler.exps), g.raw(), 0, 64); exp.Tick != 0 {
			sm.ExpTick = exp.Tick
		}
		log := g.buf[:g.size]
		sm.Size = int(g.size)
		if o := obs[g]; o != nil {
			sm.Changes = o.changes
		}
		sm.Seed = rawSeedCells(log)

		frames, err := smokevox.DecodeLog(log)
		if err != nil {
			sm.DecodeErr = err.Error()
			dump.Smokes = append(dump.Smokes, sm)
			continue
		}
		for _, fr := range frames {
			gf := growthFrame{Ord: fr.Ord, Stop: fr.Stop, ObsTick: -1, Cells: len(fr.Cells)}
			for _, r := range fr.Rejs {
				for b := 0; b < 64; b++ {
					if r.Mask&(1<<b) != 0 {
						x, y, z := smokevox.Decode(smokevox.Cell(r.Word*64 + b))
						gf.Rejs = append(gf.Rejs, [3]int{x, y, z})
					}
				}
			}
			for _, c := range sm.Changes {
				if c[2] > fr.Ord {
					gf.ObsTick = c[0]
					break
				}
			}
			sm.Frames = append(sm.Frames, gf)
		}

		tl := smokevox.Reconstruct(frames, sm.DetTick)
		if tl != nil {
			seen := map[smokevox.Cell]bool{}
			for _, fr := range frames {
				cur := tl.CellsAt(sm.DetTick + smokevox.FrameTicks*fr.Ord)
				for _, c := range cur {
					if !seen[c] {
						seen[c] = true
						x, y, z := smokevox.Decode(c)
						sm.Model = append(sm.Model, [4]int{x, y, z, fr.Ord})
					}
				}
				sm.ModelCount = append(sm.ModelCount, len(cur))
			}
		}
		dump.Smokes = append(dump.Smokes, sm)
	}

	raw, err := json.Marshal(dump)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	out := filepath.Join(outDir, "smokes.json")
	if err := os.WriteFile(out, raw, 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	decoded, withModel := 0, 0
	for _, s := range dump.Smokes {
		if s.DecodeErr == "" {
			decoded++
		}
		if len(s.Model) > 0 {
			withModel++
		}
	}
	t.Logf("wrote %s: %d smokes (%d decoded, %d with a model), %d bytes, tickrate %.1f",
		out, len(dump.Smokes), decoded, withModel, len(raw), dump.TickRate)
	if len(dump.Smokes) == 0 {
		t.Fatal("no smoke journals captured")
	}
}

type growthObs struct {
	lastSize int64
	changes  [][3]int // tick, size, complete frames
}

type growthDump struct {
	Demo     string        `json:"demo"`
	TickRate float64       `json:"tickrate"`
	Smokes   []growthSmoke `json:"smokes"`
}

type growthSmoke struct {
	Entity     int           `json:"entity"`
	Round      int           `json:"round"`
	DetTick    int           `json:"det_tick"`
	FirstTick  int           `json:"first_tick"`
	LastTick   int           `json:"last_tick"`
	ExpTick    int           `json:"exp_tick"`
	Det        [3]float64    `json:"det"`
	DetFromObs bool          `json:"det_from_obs"`
	Size       int           `json:"size"`
	Changes    [][3]int      `json:"changes"`
	Seed       [][8]int      `json:"seed"`
	Frames     []growthFrame `json:"frames"`
	DecodeErr  string        `json:"decode_err,omitempty"`
	Model      [][4]int      `json:"model"`
	ModelCount []int         `json:"model_count"`
}

type growthFrame struct {
	Ord     int      `json:"ord"`
	Stop    bool     `json:"stop"`
	ObsTick int      `json:"obs_tick"`
	Cells   int      `json:"seed_cells"`
	Rejs    [][3]int `json:"rejs"`
}

// completeFrames counts the whole frames (u16 ordinal, u16 length, payload)
// a prefix of the append-only journal holds.
func completeFrames(b []byte) int {
	n, pos := 0, 0
	for pos+4 <= len(b) {
		pl := int(b[pos+2]) | int(b[pos+3])<<8
		if pos+4+pl > len(b) {
			break
		}
		pos += 4 + pl
		n++
	}
	return n
}

// rawSeedCells returns the first occupancy list's cells as [x y z s0..s4],
// the five state bytes raw (DecodeLog keeps only the coordinates).
func rawSeedCells(log []byte) [][8]int {
	pos := 0
	for pos+4 <= len(log) {
		pl := int(log[pos+2]) | int(log[pos+3])<<8
		if pos+4+pl > len(log) {
			return nil
		}
		p := log[pos+4 : pos+4+pl]
		if len(p) >= 3 && p[1]&1 != 0 {
			cnt := int(p[2])
			var out [][8]int
			for i := 0; i < cnt && 3+i*8+8 <= len(p); i++ {
				b := p[3+i*8:]
				out = append(out, [8]int{int(b[0]), int(b[1]), int(b[2]), int(b[3]), int(b[4]), int(b[5]), int(b[6]), int(b[7])})
			}
			return out
		}
		pos += 4 + pl
	}
	return nil
}
