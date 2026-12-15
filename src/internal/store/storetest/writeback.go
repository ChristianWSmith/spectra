package storetest

import (
	"strings"
	"testing"
)

// This file holds the write-back switches other packages' tests need.
// internal/store's own tests reach the same switches through its
// export_test.go (an in-package test file cannot import this package —
// this one imports store — so the environment keys are spelled in both
// places; keep them in step with store/writer.go's testWritebackEnv and
// faultinject.go's testDropEnv).

// ManualWriteback puts every store this test opens into Manual mode: a
// pending write applies only when a read fences on it or its ticket
// waits, which is how a test observes the fence holding a write back
// (plan 5.9 / 6). t.Setenv restores the switch.
func ManualWriteback(t testing.TB) { t.Setenv("SPECTRA_TEST_WRITEBACK", "manual") }

// DropOps injects an apply failure into matching Derived writes, so the
// writer drops them exactly as a real apply failure would (plan §4.4's
// chain tests, step 6.8). Each selector is a writeback tenant (every
// Derived op of that tenant) or "tenant:key" (that one op; a key may
// itself contain colons). t.Setenv restores the switch.
func DropOps(t testing.TB, selectors ...string) {
	t.Setenv("SPECTRA_TEST_DROP_OPS", strings.Join(selectors, ","))
}
