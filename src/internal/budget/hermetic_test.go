package budget

// Hermetic defaults for this package's tests. The free-memory gate reads
// the machine's real free memory unless a test injects one, so TestMain
// installs a generous fake for every test; the tests that exercise memory
// install their own (headroom_test.go) and restore this one.
//
// A blocking Acquire in a test must never be able to hang the run: the
// helpers below give every acquire a deadline and panic (failing the test)
// when it is missed, instead of waiting forever for a token.

import (
	"os"
	"testing"
	"time"
)

// acquireDeadline bounds how long a test waits for a token it expects to
// be granted. Every grant in these tests is immediate or follows another
// test-owned release, so this is generous.
const acquireDeadline = 10 * time.Second

// generousRAM is the default free memory: far above any headroom a test uses.
const generousRAM int64 = 64 << 30

func TestMain(m *testing.M) {
	prev := availableRAM
	availableRAM = func() (int64, bool) { return generousRAM, true }
	code := m.Run()
	availableRAM = prev
	os.Exit(code)
}

// tryAcquireNil is Acquire(nil, ...) with a deadline: it reports whether
// the token was granted. A wait that runs out panics, which fails the test
// with the request named, instead of blocking the whole test run.
func tryAcquireNil(b *Budget, kind, name string) (*Job, bool) {
	done := make(chan struct{})
	timer := time.AfterFunc(acquireDeadline, func() { close(done) })
	defer timer.Stop()
	j, ok := b.Acquire(done, kind, name)
	if !ok {
		panic("budget test: Acquire(" + kind + ", " + name + ") not granted within " + acquireDeadline.String())
	}
	return j, ok
}

// mustAcquire is tryAcquireNil for a request the test needs granted.
func mustAcquire(b *Budget, kind, name string) *Job {
	j, _ := tryAcquireNil(b, kind, name)
	return j
}
