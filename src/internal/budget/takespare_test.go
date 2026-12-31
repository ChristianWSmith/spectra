package budget

import "testing"

// TestTakeSpareCountsAgainstPool checks that spare tokens come only from the free part of the pool, never
// wait, count as held while taken, and go back once (a second give is a no-op).
func TestTakeSpareCountsAgainstPool(t *testing.T) {
	b := New(4)
	job, ok := tryAcquireNil(b, "render", "")
	if !ok {
		t.Fatal("first job not admitted")
	}
	n, give := b.TakeSpare(10)
	if n != 3 {
		t.Fatalf("took %d spare tokens with 3 free, want 3", n)
	}
	if m, _ := b.TakeSpare(1); m != 0 {
		t.Fatalf("took %d tokens from an empty pool", m)
	}
	give()
	give()
	if m, g2 := b.TakeSpare(2); m != 2 {
		t.Fatalf("after giving back, took %d, want 2", m)
	} else {
		g2()
	}
	job.Release()
	var nilBudget *Budget
	if m, g := nilBudget.TakeSpare(3); m != 0 {
		t.Fatalf("nil budget gave %d tokens", m)
	} else {
		g()
	}
}
