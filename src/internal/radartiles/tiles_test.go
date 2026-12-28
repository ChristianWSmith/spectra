package radartiles

import (
	"context"
	"encoding/json"
	"fmt"
	"image"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/orthodraw"
)

func TestCoarserFromFourTiles(t *testing.T) {
	colours := [4][4]uint8{{200, 0, 0, 255}, {0, 200, 0, 255}, {0, 0, 200, 255}, {200, 200, 0, 255}}
	low := map[[2]int]*image.NRGBA{}
	for i, p := range [4][2]int{{0, 0}, {1, 0}, {0, 1}, {1, 1}} {
		im := image.NewNRGBA(image.Rect(0, 0, TileSize, TileSize))
		for j := 0; j < len(im.Pix); j += 4 {
			copy(im.Pix[j:j+4], colours[i][:])
		}
		low[p] = im
	}
	up := coarser(low)
	if len(up) != 1 {
		t.Fatalf("%d tiles of the next level, want 1", len(up))
	}
	top := up[[2]int{0, 0}]
	if top.Rect.Dx() != TileSize {
		t.Fatalf("next level tile is %d px, want %d", top.Rect.Dx(), TileSize)
	}
	for i, p := range [4][2]int{{100, 100}, {400, 100}, {100, 400}, {400, 400}} {
		j := p[1]*top.Stride + 4*p[0]
		if got := top.Pix[j : j+4]; got[0] != colours[i][0] || got[1] != colours[i][1] || got[2] != colours[i][2] {
			t.Fatalf("quadrant %d is %v, want %v", i, got, colours[i])
		}
	}
}

func TestEmptyTilesAreSkipped(t *testing.T) {
	var sent []string
	o := &tileOut{sink: func(level, x, y int, im *image.NRGBA) error {
		sent = append(sent, fmt.Sprintf("%d/%d_%d", level, x, y))
		return nil
	}}
	empty := image.NewNRGBA(image.Rect(0, 0, TileSize, TileSize))
	if err := o.emit(0, 0, 0, empty); err != nil {
		t.Fatal(err)
	}
	ink := image.NewNRGBA(image.Rect(0, 0, TileSize, TileSize))
	ink.Pix[3] = 255
	if err := o.emit(2, 3, 1, ink); err != nil {
		t.Fatal(err)
	}
	if len(sent) != 1 || sent[0] != "2/3_1" {
		t.Fatalf("sent %v, want only the drawn tile 2/3_1", sent)
	}
	if len(o.have) != 3 || len(o.have[0]) != 0 || o.have[2][0] != "3_1" || o.levels != 3 {
		t.Fatalf("have %v levels %d", o.have, o.levels)
	}
}

func TestCancelledRunStops(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	m := &Map{Scale: 1}
	if _, err := m.Render(ctx, 1, func(int, int, int, *image.NRGBA) error { return nil }, nil); err != context.Canceled {
		t.Fatalf("Render with a cancelled ctx: %v", err)
	}
	if _, err := NewMapAt(ctx, 0, synthInput(), synthWalk(), orthodraw.Geometry{}, nil, nil, nil, nil, nil); err != context.Canceled {
		t.Fatalf("NewMapAt with a cancelled ctx: %v", err)
	}
}

func TestIndexKeys(t *testing.T) {
	b, err := json.Marshal(Index{Tile: 512, Upp: .35, Width: 2857, Height: 2857, Levels: 2, Have: [][]string{{"0_0"}, {}}})
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"tile", "upp", "width", "height", "levels", "have"} {
		if _, ok := got[k]; !ok {
			t.Fatalf("index.json has no %q: %s", k, b)
		}
	}
}

// index.json lists tiles by y, then x, numerically: map iteration order must not reach the file.
func TestTileListsAreSortedByRowThenColumn(t *testing.T) {
	names := []string{"10_0", "2_1", "2_0", "0_1"}
	sortTiles(names)
	if want := []string{"2_0", "10_0", "0_1", "2_1"}; fmt.Sprint(names) != fmt.Sprint(want) {
		t.Fatalf("sortTiles = %v, want %v", names, want)
	}
	low := map[[2]int]*image.NRGBA{{3, 1}: nil, {0, 1}: nil, {5, 0}: nil}
	keys := sortedKeys(low)
	if want := [][2]int{{5, 0}, {0, 1}, {3, 1}}; fmt.Sprint(keys) != fmt.Sprint(want) {
		t.Fatalf("sortedKeys = %v, want %v", keys, want)
	}
}
