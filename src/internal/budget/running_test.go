package budget

// The running set (SetHeavyNotify): the names of the NAMED jobs holding a
// token, sorted and published on each change. Renders are named (their
// map), imports and visibility runs are not, and they are not listed.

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

func TestRunningSetFollowsNamedAcquireAndRelease(t *testing.T) {
	b := New(4)
	b.peaks[KindMapDrawing] = gib // measured, so two renders may run at once
	var n notes
	b.SetHeavyNotify(n.fn)
	a := mustAcquire(b, KindMapDrawing, "de_dust2")
	if got := n.last(); !reflect.DeepEqual(got, []string{"de_dust2"}) {
		t.Fatalf("running set = %v, want [de_dust2]", got)
	}
	c := mustAcquire(b, KindMapDrawing, "de_nuke")
	if got := n.last(); !reflect.DeepEqual(got, []string{"de_dust2", "de_nuke"}) {
		t.Fatalf("running set = %v, want both, sorted", got)
	}
	a.Release()
	if got := n.last(); !reflect.DeepEqual(got, []string{"de_nuke"}) {
		t.Fatalf("running set after one release = %v, want [de_nuke]", got)
	}
	c.Release()
	if got := n.last(); len(got) != 0 {
		t.Fatalf("running set after all releases = %v, want empty", got)
	}
}

func TestRunningSetLeavesUnnamedJobsOut(t *testing.T) {
	b := New(4)
	var n notes
	b.SetHeavyNotify(n.fn)
	imp := mustAcquire(b, KindDemoImport, "")
	vis := mustAcquire(b, KindVisibility, "")
	if got := n.last(); len(got) != 0 {
		t.Fatalf("unnamed jobs listed in the running set: %v", got)
	}
	imp.Release()
	vis.Release()
}

func TestRunningSetNilBudgetAndNilCallback(t *testing.T) {
	var nilB *Budget
	nilB.SetHeavyNotify(func([]string) { t.Error("nil budget must not notify") })
	b := New(2)
	b.SetHeavyNotify(nil)
	j := mustAcquire(b, KindMapDrawing, "de_x")
	j.Release()
}
