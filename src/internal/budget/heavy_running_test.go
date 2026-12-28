package budget

import (
	"reflect"
	"sync"
	"testing"
)

// notes records every notify call of a running-set callback.
type notes struct {
	mu   sync.Mutex
	list [][]string
}

func (n *notes) fn(names []string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.list = append(n.list, append([]string(nil), names...))
}

func (n *notes) last() []string {
	n.mu.Lock()
	defer n.mu.Unlock()
	if len(n.list) == 0 {
		return nil
	}
	return n.list[len(n.list)-1]
}

func TestRunningHeavySetFollowsAcquireAndRelease(t *testing.T) {
	b := New(4)
	b.SetHeadroom(0)
	var n notes
	b.SetHeavyNotify(n.fn)

	a := heavyNamed(b, "map-drawing", "de_dust2")
	a.DoneGrowing() // one heavy job grows at a time
	c := heavyNamed(b, "map-drawing", "de_nuke")
	if got := n.last(); !reflect.DeepEqual(got, []string{"de_dust2", "de_nuke"}) {
		t.Fatalf("after second start notified %v", got)
	}
	a.Release()
	if got := n.last(); !reflect.DeepEqual(got, []string{"de_nuke"}) {
		t.Fatalf("after one release notified %v", got)
	}
	c.Release()
	c.Release() // idempotent: no second change
	if got := n.last(); len(got) != 0 {
		t.Fatalf("after all released notified %v", got)
	}
	if len(n.list) != 4 {
		t.Fatalf("want 4 changes (start a, start c, end a, end c), got %d: %v", len(n.list), n.list)
	}
}

func TestRunningHeavyUnnamedUsesKind(t *testing.T) {
	b := New(2)
	b.SetHeadroom(0)
	var n notes
	b.SetHeavyNotify(n.fn)
	h := heavyNamed(b, "k", "")
	if got := n.last(); !reflect.DeepEqual(got, []string{"k"}) {
		t.Fatalf("unnamed start notified %v, want the kind", got)
	}
	h.Release()
}

func TestRunningHeavyNilBudgetAndNilCallback(t *testing.T) {
	var nb *Budget
	nb.SetHeavyNotify(func([]string) { t.Fatal("nil budget must not notify") })
	b := New(2)
	b.SetHeadroom(0)
	h := heavyNamed(b, "k", "x")
	h.Release() // no callback set: must not panic
}

func TestRunningHeavyManyJobsInOrderUnderRace(t *testing.T) {
	b := New(8)
	b.SetHeadroom(0)
	var (
		mu   sync.Mutex
		last []string
		seen int
	)
	b.SetHeavyNotify(func(names []string) {
		mu.Lock()
		defer mu.Unlock()
		seen++
		last = append([]string(nil), names...)
	})
	var wg sync.WaitGroup
	for i := 0; i < 40; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			h := heavyNamed(b, "k", string(rune('a'+i%26)))
			defer h.Release()
		}(i)
	}
	wg.Wait()
	mu.Lock()
	defer mu.Unlock()
	if len(last) != 0 {
		t.Fatalf("after all jobs ended the last notice is %v, want empty", last)
	}
	if seen == 0 {
		t.Fatal("no notice delivered")
	}
}

// heavyNamed is the named heavy acquire a test waits for without a cancel: a nil done never fires.
func heavyNamed(b *Budget, kind, name string) *Heavy {
	h, _ := b.AcquireHeavyNamedWait(nil, kind, name)
	return h
}
