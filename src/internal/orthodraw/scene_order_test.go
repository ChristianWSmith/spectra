package orthodraw

import (
	"reflect"
	"testing"
)

// orderSource is a TextureSource of 1x1 textures that records the order of its Load calls, with the
// load order given by order (nil: index order).
type orderSource struct {
	order []int
	loads []int
}

func (s *orderSource) Count() int            { return 4 }
func (s *orderSource) Size(i int) (int, int) { return 1, 1 }
func (s *orderSource) Load(i int) (Texture, error) {
	s.loads = append(s.loads, i)
	return Texture{Pix: []uint8{uint8(10 * i), 0, 0, 255}, W: 1, H: 1}, nil
}
func (s *orderSource) LoadOrder() []int { return s.order }

// plainSource is orderSource without a LoadOrder method: the textures load in index order.
type plainSource struct{ s *orderSource }

func (p plainSource) Count() int            { return p.s.Count() }
func (p plainSource) Size(i int) (int, int) { return p.s.Size(i) }
func (p plainSource) Load(i int) (Texture, error) {
	return p.s.Load(i)
}

// TestNewSceneAtLoadOrder checks that a TextureSource's LoadOrder changes the order of the Load calls
// and nothing else: each texture keeps its index and its pixels.
func TestNewSceneAtLoadOrder(t *testing.T) {
	plain := &orderSource{}
	if _, err := NewSceneAt(Geometry{}, nil, plainSource{plain}, 0); err != nil {
		t.Fatal(err)
	}
	if want := []int{0, 1, 2, 3}; !reflect.DeepEqual(plain.loads, want) {
		t.Fatalf("index order loads %v, want %v", plain.loads, want)
	}
	ordered := &orderSource{order: []int{2, 0, 3, 1}}
	sc, err := NewSceneAt(Geometry{}, nil, ordered, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(ordered.loads, []int{2, 0, 3, 1}) {
		t.Fatalf("loads %v, want the given order", ordered.loads)
	}
	for i := range sc.tex {
		if sc.tex[i].id != i || sc.tex[i].levels[0].pix[0] != uint8(10*i) {
			t.Fatalf("texture %d: id %d, pixel %d", i, sc.tex[i].id, sc.tex[i].levels[0].pix[0])
		}
	}
}

// TestNewSceneAtRejectsBadLoadOrder checks that an order which is not a permutation is an error.
func TestNewSceneAtRejectsBadLoadOrder(t *testing.T) {
	for _, order := range [][]int{{0, 1, 2}, {0, 1, 1, 3}, {0, 1, 2, 4}} {
		if _, err := NewSceneAt(Geometry{}, nil, &orderSource{order: order}, 0); err == nil {
			t.Fatalf("order %v accepted", order)
		}
	}
}
