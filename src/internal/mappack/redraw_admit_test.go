package mappack

import (
	"sync"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/budget/budgettest"
)

// TestSecondRenderStartsWhileFirstPlans pins the end of the one-map-growing rule at the render level: a
// map's render is still in its planning (held in renderHook) when the second map's render starts. With the
// memory gate off, only the token pool and the planning decide, so the second map has to start while the
// first one has not yet begun to draw.
func TestSecondRenderStartsWhileFirstPlans(t *testing.T) {
	if poolSize() < 2 {
		t.Skip("two renders at once need two workers")
	}
	b := budgettest.New(4)
	b.SetHeadroom(0)
	var mu sync.Mutex
	entered := map[string]bool{}
	both := make(chan struct{})
	renderHook = func(m string) {
		mu.Lock()
		entered[m] = true
		if len(entered) == 2 {
			close(both)
		}
		mu.Unlock()
		select {
		case <-both:
		case <-time.After(10 * time.Second):
		}
	}
	t.Cleanup(func() { renderHook = nil })
	RenderTiles("", t.TempDir(), []string{"de_a", "de_b"}, 0.70, WithBudget(b))
	mu.Lock()
	defer mu.Unlock()
	if len(entered) != 2 {
		t.Fatalf("maps that began their render = %v, want both: the second render waited for the first to finish planning", entered)
	}
}
