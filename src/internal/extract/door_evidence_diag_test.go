package extract

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/klauspost/compress/zstd"
	demoinfocs "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/events"
	st "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/sendtables"
)

// Opt-in diagnostic (not a regression test): one parse of a demo that dumps
// every door entity's observable state for offline analysis of the replay's
// door drawing. Needs DOOR_DEMO (a .dem.zst path) and writes evidence.json to
// DOOR_OUT (default: a directory under os.TempDir). Skips when DOOR_DEMO is unset.
//
// Records, in one pass:
//   - per door generation (entity index + serial): class, origin, initial
//     values of every property at first sight;
//   - every change of every door property, with tick (capped per prop);
//   - samples of (inPVS, m_eDoorState, m_angRotation) whenever they change;
//   - presence transitions: created, entered, left PVS, deleted;
//   - nearby non-door break/gib/prop entity creations and deletions;
//   - round start/end, HE detonations, and game events whose names look
//     door/break/prop/damage related, plus a count of every game event name.
type dEvGen struct {
	Idx, Serial int
	Class       string
	Origin      [3]float64
	FirstTick   int
	LastTick    int
	Initial     map[string]string
}

type dEvChange struct {
	Tick int    `json:"t"`
	Key  string `json:"k"`
	Prop string `json:"p"`
	Val  string `json:"v"`
}

type dEvSample struct {
	Tick   int        `json:"t"`
	Key    string     `json:"k"`
	InPVS  bool       `json:"pvs"`
	State  int        `json:"st"`
	Yaw    float64    `json:"yaw"`
	Ang    [3]float64 `json:"ang"`
	Origin [3]float64 `json:"o"`
}

type dEvPresence struct {
	Tick   int        `json:"t"`
	Key    string     `json:"k"`
	Kind   string     `json:"kind"`
	Class  string     `json:"c"`
	Origin [3]float64 `json:"o"`
}

type dEvOther struct {
	Tick     int        `json:"t"`
	Key      string     `json:"k"`
	Kind     string     `json:"kind"`
	Class    string     `json:"c"`
	Origin   [3]float64 `json:"o"`
	NearDoor float64    `json:"nearDoor"`
}

type dEvGameEvent struct {
	Tick int               `json:"t"`
	Name string            `json:"n"`
	Data map[string]string `json:"d,omitempty"`
}

type dEvHE struct {
	Tick int        `json:"t"`
	Pos  [3]float64 `json:"p"`
}

type dEvRound struct {
	Tick   int    `json:"t"`
	Kind   string `json:"kind"`
	Reason int    `json:"reason,omitempty"`
	Winner int    `json:"winner,omitempty"`
}

type dEvDoc struct {
	Demo        string         `json:"demo"`
	Generations []*dEvGen      `json:"generations"`
	Changes     []dEvChange    `json:"changes"`
	Samples     []dEvSample    `json:"samples"`
	Presence    []dEvPresence  `json:"presence"`
	Others      []dEvOther     `json:"others"`
	Rounds      []dEvRound     `json:"rounds"`
	HE          []dEvHE        `json:"he"`
	GameEvents  []dEvGameEvent `json:"gameEvents"`
	EventCounts map[string]int `json:"eventCounts"`
	LastTick    int            `json:"lastTick"`
}

const dEvChangeCapPerProp = 4000

// dEvIsDoor mirrors the timeline's classname rule (any class containing "door").
func dEvIsDoor(name string) bool {
	return strings.Contains(strings.ToLower(name), "door")
}

// dEvIsOther selects non-door entities whose creation/deletion near a door
// could be a break/gib/debris artifact.
func dEvIsOther(name string) bool {
	n := strings.ToLower(name)
	for _, k := range []string{"break", "gib", "debris", "shard", "prop", "dynamic"} {
		if strings.Contains(n, k) {
			return true
		}
	}
	return false
}

func dEvRaw(v st.PropertyValue) string {
	return fmt.Sprintf("%v", v.Any)
}

func dEvVec(v any) [3]float64 {
	switch a := v.(type) {
	case [3]float32:
		return [3]float64{float64(a[0]), float64(a[1]), float64(a[2])}
	}
	return [3]float64{}
}

func dEvYaw(v any) (float64, bool) {
	switch a := v.(type) {
	case [3]float32:
		return float64(a[1]), true
	case []float32:
		if len(a) >= 2 {
			return float64(a[1]), true
		}
	}
	return 0, false
}

func TestDoorEvidence(t *testing.T) {
	demoPath := os.Getenv("DOOR_DEMO")
	if demoPath == "" {
		t.Skip("DOOR_DEMO unset: opt-in door evidence dump")
	}
	outDir := os.Getenv("DOOR_OUT")
	if outDir == "" {
		outDir = filepath.Join(os.TempDir(), "door-evidence")
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(demoPath)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	magic := make([]byte, 4)
	if _, err := io.ReadFull(f, magic); err != nil {
		t.Fatal(err)
	}
	if magic[0] != 0x28 || magic[1] != 0xb5 {
		t.Fatal("DOOR_DEMO is not a zstd demo")
	}
	dec, err := zstd.NewReader(io.MultiReader(magicReader(magic), f))
	if err != nil {
		t.Fatal(err)
	}
	defer dec.Close()

	p := demoinfocs.NewParser(dec)
	defer func() { _ = p.Close() }()

	doc := &dEvDoc{Demo: filepath.Base(demoPath), EventCounts: map[string]int{}}
	gens := map[int]*dEvGen{}      // entity index -> current generation
	genKey := map[*dEvGen]string{} // generation -> stable key
	var order []*dEvGen
	lastState := map[int]dEvSample{} // index -> last emitted sample (change detection)
	presentDoor := map[int]int{}     // index -> serial of the door we last saw
	presentOther := map[int]int{}    // index -> serial of the other entity we last saw
	doorOrigins := map[int][3]float64{}
	changeCount := map[string]int{}
	var curTick int
	roundN := 0

	keyOf := func(idx int, serial int) string { return fmt.Sprintf("%d:%d", idx, serial) }

	nearDoor := func(o [3]float64) (float64, bool) {
		best := -1.0
		for _, d := range doorOrigins {
			dd := doorDist(d, o)
			if best < 0 || dd < best {
				best = dd
			}
		}
		return best, best >= 0 && best <= 300
	}

	p.RegisterEventHandler(func(e events.RoundStart) {
		roundN++
		doc.Rounds = append(doc.Rounds, dEvRound{Tick: curTick, Kind: "start"})
	})
	p.RegisterEventHandler(func(e events.RoundEnd) {
		doc.Rounds = append(doc.Rounds, dEvRound{Tick: curTick, Kind: "end", Reason: int(e.Reason), Winner: int(e.Winner)})
	})
	p.RegisterEventHandler(func(e events.HeExplode) {
		pos := e.Position
		doc.HE = append(doc.HE, dEvHE{Tick: curTick, Pos: [3]float64{pos.X, pos.Y, pos.Z}})
	})
	p.RegisterEventHandler(func(e events.GenericGameEvent) {
		doc.EventCounts[e.Name]++
		n := strings.ToLower(e.Name)
		if !(strings.Contains(n, "door") || strings.Contains(n, "break") ||
			strings.Contains(n, "prop") || strings.Contains(n, "damage")) {
			return
		}
		data := map[string]string{}
		for k, v := range e.Data {
			if v != nil {
				data[k] = v.String()
			}
		}
		doc.GameEvents = append(doc.GameEvents, dEvGameEvent{Tick: curTick, Name: e.Name, Data: data})
	})

	p.RegisterEventHandler(func(events.FrameDone) {
		gs := p.GameState()
		tick := gs.IngameTick()
		curTick = tick
		doc.LastTick = tick
		ents := gs.Entities()

		// Pass 1: door entities (all generations) and other break/prop entities.
		seenDoor := map[int]bool{}
		for idx, ent := range ents {
			if ent == nil || ent.ServerClass() == nil {
				continue
			}
			cname := ent.ServerClass().Name()
			if !dEvIsDoor(cname) {
				if dEvIsOther(cname) {
					serial := ent.SerialNum()
					if prev, ok := presentOther[idx]; !ok || prev != serial {
						pos := ent.Position()
						o := [3]float64{pos.X, pos.Y, pos.Z}
						if d, near := nearDoor(o); near {
							presentOther[idx] = serial
							doc.Others = append(doc.Others, dEvOther{Tick: tick, Key: keyOf(idx, serial),
								Kind: "created", Class: cname, Origin: o, NearDoor: d})
						}
					}
				}
				continue
			}
			serial := ent.SerialNum()
			seenDoor[idx] = true
			pos := ent.Position()
			o := [3]float64{pos.X, pos.Y, pos.Z}
			g := gens[idx]
			if g == nil || g.Serial != serial {
				g = &dEvGen{Idx: idx, Serial: serial, Class: doorServerClass(cname), Origin: o, FirstTick: tick, LastTick: tick,
					Initial: map[string]string{}}
				gens[idx] = g
				key := keyOf(idx, serial)
				genKey[g] = key
				order = append(order, g)
				doorOrigins[idx] = o
				kind := "first-sight"
				if _, seen := presentDoor[idx]; seen {
					kind = "recycled"
				}
				doc.Presence = append(doc.Presence, dEvPresence{Tick: tick, Key: key, Kind: kind, Class: cname, Origin: o})
				for _, prop := range ent.Properties() {
					name := prop.Name()
					if v, ok := ent.PropertyValue(name); ok {
						g.Initial[name] = dEvRaw(v)
					} else {
						g.Initial[name] = "<no value>"
					}
					pname := name
					key := genKey[g]
					prop.OnUpdate(func(v st.PropertyValue) {
						changeCount[key+"|"+pname]++
						if changeCount[key+"|"+pname] > dEvChangeCapPerProp {
							return
						}
						doc.Changes = append(doc.Changes, dEvChange{Tick: p.GameState().IngameTick(), Key: key, Prop: pname, Val: dEvRaw(v)})
					})
				}
			}
			g.LastTick = tick
			presentDoor[idx] = serial
			key := genKey[g]

			// Presence: left PVS vs present.
			if !ent.InPVS() {
				if prev, ok := lastState[idx]; ok && prev.InPVS {
					doc.Presence = append(doc.Presence, dEvPresence{Tick: tick, Key: key, Kind: "left-pvs", Class: cname, Origin: o})
				}
			}
			// Samples on change only.
			state := -1
			if v, ok := ent.PropertyValue("m_eDoorState"); ok && v.Any != nil {
				state = doorStateInt(v.Any)
			}
			var yaw float64
			var ang [3]float64
			if v, ok := ent.PropertyValue("CBodyComponent.m_angRotation"); ok && v.Any != nil {
				yaw, _ = dEvYaw(v.Any)
				if a, ok := v.Any.([3]float32); ok {
					ang = [3]float64{float64(a[0]), float64(a[1]), float64(a[2])}
				}
			}
			cur := dEvSample{Tick: tick, Key: key, InPVS: ent.InPVS(), State: state, Yaw: yaw, Ang: ang, Origin: o}
			prev, had := lastState[idx]
			if !had || prev.Key != cur.Key || prev.InPVS != cur.InPVS || prev.State != cur.State || prev.Yaw != cur.Yaw || prev.Ang != cur.Ang {
				doc.Samples = append(doc.Samples, cur)
				lastState[idx] = cur
			}
		}

		// Doors that vanished from the entity map (deleted), and PVS exits.
		for idx, serial := range presentDoor {
			if seenDoor[idx] {
				continue
			}
			g := gens[idx]
			key := keyOf(idx, serial)
			if g != nil && genKey[g] != "" {
				key = genKey[g]
			}
			origin := [3]float64{}
			if g != nil {
				origin = g.Origin
			}
			doc.Presence = append(doc.Presence, dEvPresence{Tick: tick, Key: key, Kind: "deleted", Class: "door", Origin: origin})
			delete(presentDoor, idx)
			delete(lastState, idx)
		}
		// Other (non-door) entities that disappeared near a door.
		for idx, serial := range presentOther {
			ent := ents[idx]
			if ent != nil && ent.ServerClass() != nil && ent.SerialNum() == serial {
				continue
			}
			doc.Others = append(doc.Others, dEvOther{Tick: tick, Key: keyOf(idx, serial), Kind: "gone"})
			delete(presentOther, idx)
		}
	})

	if err := p.ParseToEnd(context.Background()); err != nil {
		t.Fatalf("parse %s: %v", demoPath, err)
	}

	for _, g := range order {
		doc.Generations = append(doc.Generations, g)
	}
	out, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(outDir, "evidence.json")
	if err := os.WriteFile(path, out, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Logf("wrote %s: generations=%d changes=%d samples=%d presence=%d others=%d rounds=%d he=%d gameEvents=%d lastTick=%d rounds=%d",
		path, len(doc.Generations), len(doc.Changes), len(doc.Samples), len(doc.Presence), len(doc.Others),
		len(doc.Rounds), len(doc.HE), len(doc.GameEvents), doc.LastTick, roundN)
}
