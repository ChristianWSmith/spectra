package extract

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/klauspost/compress/zstd"
	demoinfocs "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/events"
)

// Opt-in diagnostic (not a regression test): one parse of a demo that dumps
// every weapon_fire (knife included) with the shooter's eye origin and view
// angles, for offline analysis of what shoots at doors. Needs DOOR_DEMO (a
// .dem.zst path) and writes shots.json to DOOR_OUT (default: a directory
// under os.TempDir). Skips when DOOR_DEMO is unset.
type dShot struct {
	Tick   int        `json:"t"`
	Shoot  string     `json:"s"`
	Weapon string     `json:"w"`
	Eye    [3]float64 `json:"e"`
	Yaw    float64    `json:"yaw"`
	Pitch  float64    `json:"pitch"`
}

func TestDoorShotDump(t *testing.T) {
	demoPath := os.Getenv("DOOR_DEMO")
	if demoPath == "" {
		t.Skip("DOOR_DEMO unset: opt-in door shot dump")
	}
	outDir := os.Getenv("DOOR_OUT")
	if outDir == "" {
		outDir = filepath.Join(os.TempDir(), "door-shots")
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
	dec, err := zstd.NewReader(io.MultiReader(magicReader(magic), f))
	if err != nil {
		t.Fatal(err)
	}
	defer dec.Close()
	p := demoinfocs.NewParser(dec)
	defer func() { _ = p.Close() }()

	var shots []dShot
	type dBlast struct {
		Tick int        `json:"t"`
		Kind string     `json:"k"`
		Pos  [3]float64 `json:"p"`
	}
	var blasts []dBlast
	p.RegisterEventHandler(func(e events.BombExplode) {
		blasts = append(blasts, dBlast{Tick: p.GameState().IngameTick(), Kind: "bomb"})
	})
	p.RegisterEventHandler(func(e events.FlashExplode) {
		pos := e.Position
		blasts = append(blasts, dBlast{Tick: p.GameState().IngameTick(), Kind: "flash",
			Pos: [3]float64{float64(pos.X), float64(pos.Y), float64(pos.Z)}})
	})
	p.RegisterEventHandler(func(e events.HeExplode) {
		pos := e.Position
		blasts = append(blasts, dBlast{Tick: p.GameState().IngameTick(), Kind: "he",
			Pos: [3]float64{float64(pos.X), float64(pos.Y), float64(pos.Z)}})
	})
	p.RegisterEventHandler(func(e events.WeaponFire) {
		if e.Shooter == nil {
			return
		}
		pos := e.Shooter.Position()
		shots = append(shots, dShot{
			Tick:   p.GameState().IngameTick(),
			Shoot:  e.Shooter.Name,
			Weapon: e.Weapon.String(),
			Eye:    [3]float64{float64(pos.X), float64(pos.Y), float64(pos.Z) + 64},
			Yaw:    float64(e.Shooter.ViewDirectionX()),
			Pitch:  float64(e.Shooter.ViewDirectionY()),
		})
	})
	if err := p.ParseToEnd(context.Background()); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(shots)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outDir, "shots.json"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	raw, err = json.Marshal(blasts)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outDir, "blasts.json"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Logf("weapon_fire events: %d", len(shots))
}
