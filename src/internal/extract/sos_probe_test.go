package extract

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/klauspost/compress/zstd"
	demoinfocs "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/events"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/msg"
	st "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/sendtables"

	"github.com/ChristianWSmith/spectra/internal/mappack"
)

// TestProbeSOSNames is a dev-only probe (never a production path): it parses
// every golden demo, counts EVERY CMsgSosStartSoundEvent by its soundevent
// name (resolved against a names file dumped from the local install), and
// measures how often each sound sits near a kill-victim position (the
// death-drop source, drops.go). Columns: near-kill = within probeDropRadius
// of a kill victim in the same round; win = the sound is 0..probeWindowTicks
// after that kill; base = the same distance test against the round
// probeShiftRounds later (a control for map geography). item_drop never
// fires in the goldens, and voluntary drops are not covered. Run with:
//
//	SPECTRA_SOS_PROBE=1 SPECTRA_SOS_NAMES=<names.txt> \
//	  [SPECTRA_SOS_PROBE_OUT=<all-names.tsv>] \
//	  go test ./internal/extract -run TestProbeSOSNames -v -timeout 30m
//
// names.txt is `cs2find events` output (first tab field = soundevent name).
// Position per occurrence: the packed_params origin when its header parses
// (sosOrigin), else the source entity's world position when it has one.
func TestProbeSOSNames(t *testing.T) {
	if os.Getenv("SPECTRA_SOS_PROBE") == "" {
		t.Skip("set SPECTRA_SOS_PROBE=1 and SPECTRA_SOS_NAMES=<names file>")
	}
	namesPath := os.Getenv("SPECTRA_SOS_NAMES")
	if namesPath == "" {
		t.Fatal("SPECTRA_SOS_NAMES must name a cs2find events dump")
	}
	hashName, err := probeLoadNames(namesPath)
	if err != nil {
		t.Fatal(err)
	}
	demos, _ := filepath.Glob("../../../golden/*.dem.zst")
	sort.Strings(demos)
	if len(demos) == 0 {
		t.Fatal("no goldens found")
	}

	// stats[name] aggregates every occurrence of a resolved name.
	stats := map[string]*probeStat{}
	mapNames := []string{}
	unresolved := map[string]int{}
	for _, path := range demos {
		mapName := strings.TrimSuffix(filepath.Base(path), ".dem.zst")
		mapName = strings.TrimPrefix(mapName, "de_")
		mapNames = append(mapNames, mapName)
		occs, drops, total := probeDemo(t, path)
		dropsByRound := map[int][]probeDrop{}
		for _, d := range drops {
			dropsByRound[d.round] = append(dropsByRound[d.round], d)
		}
		fmt.Printf("%s: sos messages=%d occurrences-kept=%d kill-victim-drop-positions=%d\n",
			mapName, total, len(occs), len(drops))
		for _, o := range occs {
			name, ok := hashName[o.hash]
			if !ok {
				unresolved[mapName]++
				continue
			}
			s := stats[name]
			if s == nil {
				s = &probeStat{perMap: map[string]int{}, classes: map[string]int{}, posSrc: map[string]int{}}
				stats[name] = s
			}
			s.total++
			s.perMap[mapName]++
			s.classes[o.cls]++
			pos, src, hasPos := o.origin, "pkt", o.hasOrig
			if !hasPos && o.hasEnt {
				pos, src, hasPos = o.ent, "ent", true
			}
			if !hasPos {
				continue
			}
			s.posKnown++
			s.posSrc[src]++
			for _, dp := range dropsByRound[o.round] {
				if probeDist(pos, dp.pos) > probeDropRadius {
					continue
				}
				s.nearKill++
				if o.tick >= dp.tick && o.tick-dp.tick <= probeWindowTicks {
					s.nearWin++
					break
				}
			}
			for _, dp := range dropsByRound[o.round+probeShiftRounds] {
				if probeDist(pos, dp.pos) <= probeDropRadius {
					s.nearBase++
					break
				}
			}
		}
	}

	if out := os.Getenv("SPECTRA_SOS_PROBE_OUT"); out != "" {
		if err := probeWriteAll(out, stats, mapNames); err != nil {
			t.Fatal(err)
		}
		fmt.Println("all names written to", out)
	}
	fmt.Printf("unresolved (hash not in names file): %v\n", unresolved)
	fmt.Printf("names seen total=%d\n", len(stats))
	fmt.Println("== keyword matches ==")
	names := make([]string, 0, len(stats))
	for n := range stats {
		if probeKeywordMatch(n) {
			names = append(names, n)
		}
	}
	sort.Strings(names)
	fmt.Printf("%-40s %6s  %s  near-kill win3s base  pos(pkt/ent)  src-classes\n",
		"name", "total", strings.Join(mapNames, " "))
	for _, n := range names {
		s := stats[n]
		per := make([]string, len(mapNames))
		for i, m := range mapNames {
			per[i] = fmt.Sprintf("%s=%d", m, s.perMap[m])
		}
		fmt.Printf("%-40s %6d  %s  %6d %5d %4d  pos=%d/%d  %s\n",
			n, s.total, strings.Join(per, " "), s.nearKill, s.nearWin, s.nearBase, s.posSrc["pkt"], s.posSrc["ent"], probeAllClasses(s.classes))
	}
}

const (
	probeDropRadius  = 80.0
	probeWindowTicks = 192 // ~3 s at the 64-tick demo rate
	probeShiftRounds = 3   // control round offset for the baseline
)

// probeKeywords are the substrings the owner asked the probe to surface.
var probeKeywords = []string{
	"bounce", "drop", "land", "impact", "weapon", "item", "physics", "collide",
	"glass", "wood", "metal", "concrete", "dirt", "grass", "tile", "carpet", "plastic",
}

func probeKeywordMatch(name string) bool {
	l := strings.ToLower(name)
	for _, k := range probeKeywords {
		if strings.Contains(l, k) {
			return true
		}
	}
	return false
}

type probeStat struct {
	total    int
	perMap   map[string]int
	classes  map[string]int
	posKnown int
	posSrc   map[string]int
	nearKill int // within probeDropRadius of a kill-victim position, same round
	nearWin  int // as nearKill, and the sound is 0..probeWindowTicks after that kill
	nearBase int // control: as nearKill but against the round probeShiftRounds later
}

type probeOcc struct {
	round   int
	tick    int
	hash    uint32
	cls     string
	origin  [3]float64
	hasOrig bool
	ent     [3]float64
	hasEnt  bool
}

type probeDrop struct {
	round int
	tick  int
	pos   [3]float64
}

func probeDist(a, b [3]float64) float64 {
	dx, dy, dz := a[0]-b[0], a[1]-b[1], a[2]-b[2]
	return math.Sqrt(dx*dx + dy*dy + dz*dz)
}

// probeAllClasses renders the source entity classes of one name, most
// frequent first (ties by name), as "Class=n" pairs.
func probeAllClasses(c map[string]int) string {
	keys := make([]string, 0, len(c))
	for k := range c {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if c[keys[i]] != c[keys[j]] {
			return c[keys[i]] > c[keys[j]]
		}
		return keys[i] < keys[j]
	})
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%s=%d", k, c[k]))
	}
	return strings.Join(parts, ",")
}

// probeLoadNames hashes every name in a cs2find events dump into a
// hash -> name map (MurmurHash2 via mappack.SoundEventHash, the one rule).
func probeLoadNames(path string) (map[uint32]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	out := map[uint32]string{}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<24)
	for sc.Scan() {
		name, _, _ := strings.Cut(sc.Text(), "\t")
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		out[mappack.SoundEventHash(name)] = name
	}
	return out, sc.Err()
}

// probeDemo parses one golden and returns its SOS occurrences and drop
// positions (round-tagged) plus the raw message count.
func probeDemo(t *testing.T, path string) ([]probeOcc, []probeDrop, int) {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("open %s: %v", path, err)
	}
	defer f.Close()
	magic := make([]byte, 4)
	if _, err := io.ReadFull(f, magic); err != nil {
		t.Fatal(err)
	}
	r := io.MultiReader(magicReader(magic), f)
	if magic[0] == 0x28 && magic[1] == 0xb5 && magic[2] == 0x2f && magic[3] == 0xfd {
		dec, err := zstd.NewReader(r)
		if err != nil {
			t.Fatal(err)
		}
		defer dec.Close()
		r = dec
	}
	p := demoinfocs.NewParser(r)
	defer func() { _ = p.Close() }()

	var occs []probeOcc
	var drops []probeDrop
	total := 0
	p.RegisterNetMessageHandler(func(m *msg.CMsgSosStartSoundEvent) {
		total++
		gs := p.GameState()
		o := probeOcc{round: gs.TotalRoundsPlayed(), tick: gs.IngameTick(), hash: m.GetSoundeventHash()}
		packed := m.GetPackedParams()
		if x, y, z, ok := sosOrigin(packed); ok {
			o.origin, o.hasOrig = [3]float64{x, y, z}, true
		}
		if ent := gs.Entities()[int(m.GetSourceEntityIndex())]; ent != nil {
			if sc := ent.ServerClass(); sc != nil {
				o.cls = sc.Name()
			}
			if probeBodyPositioned(ent) {
				v := ent.Position()
				o.ent, o.hasEnt = [3]float64{v.X, v.Y, v.Z}, true
			}
		}
		if o.cls == "" {
			o.cls = "none"
		}
		occs = append(occs, o)
	})
	p.RegisterEventHandler(func(e events.Kill) {
		if e.Victim == nil {
			return
		}
		v := e.Victim.Position()
		if v.X == 0 && v.Y == 0 && v.Z == 0 {
			return
		}
		drops = append(drops, probeDrop{round: p.GameState().TotalRoundsPlayed(), tick: p.GameState().IngameTick(), pos: [3]float64{v.X, v.Y, v.Z}})
	})
	if err := p.ParseToEnd(context.Background()); err != nil && err != demoinfocs.ErrUnexpectedEndOfDemo {
		t.Fatalf("parse %s: %v", path, err)
	}
	return occs, drops, total
}

// probeBodyPositioned mirrors bodyPositioned (doors.go): Entity.Position
// dereferences the body properties unguarded.
func probeBodyPositioned(ent *st.Entity) bool { return bodyPositioned(ent) }

// probeWriteAll dumps every resolved name with its per-map counts (TSV), so
// the owner can grep the whole vocabulary, not only the keyword matches.
func probeWriteAll(path string, stats map[string]*probeStat, mapNames []string) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	w := bufio.NewWriter(f)
	if _, err := fmt.Fprintf(w, "name\ttotal\t%s\tnear_kill\tnear_kill_window\tnear_kill_base\tsrc_classes\n", strings.Join(mapNames, "\t")); err != nil {
		return err
	}
	names := make([]string, 0, len(stats))
	for n := range stats {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		s := stats[n]
		cols := make([]string, len(mapNames))
		for i, m := range mapNames {
			cols[i] = fmt.Sprint(s.perMap[m])
		}
		if _, err := fmt.Fprintf(w, "%s\t%d\t%s\t%d\t%d\t%d\t%s\n", n, s.total, strings.Join(cols, "\t"), s.nearKill, s.nearWin, s.nearBase, probeAllClasses(s.classes)); err != nil {
			return err
		}
	}
	return w.Flush()
}
