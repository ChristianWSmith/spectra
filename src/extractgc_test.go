package main

import (
	"errors"
	"runtime/debug"
	"testing"
)

// The extraction run sets the GC percent and puts the previous value back on every path.
func TestTuneExtractionGCRestoresAfterError(t *testing.T) {
	prev := debug.SetGCPercent(100)
	t.Cleanup(func() { debug.SetGCPercent(prev) })
	run := func() (err error) {
		defer tuneExtractionGC()()
		if got := debug.SetGCPercent(extractGCPercent); got != extractGCPercent {
			t.Errorf("during the run GC percent = %d, want %d", got, extractGCPercent)
		}
		return errors.New("step failed")
	}
	if err := run(); err == nil {
		t.Fatal("run lost its error")
	}
	if got := debug.SetGCPercent(100); got != 100 {
		t.Errorf("after an error GC percent = %d, want the previous 100", got)
	}
}

func TestTuneExtractionGCRestoresAfterPanic(t *testing.T) {
	prev := debug.SetGCPercent(100)
	t.Cleanup(func() { debug.SetGCPercent(prev) })
	func() {
		defer func() {
			if recover() == nil {
				t.Fatal("panic was swallowed")
			}
		}()
		defer tuneExtractionGC()()
		panic("radar")
	}()
	if got := debug.SetGCPercent(100); got != 100 {
		t.Errorf("after a panic GC percent = %d, want the previous 100", got)
	}
}

// A GC percent the user set below the run's (GOGC) is kept, and nothing is changed back.
func TestTuneExtractionGCKeepsLowerUserValue(t *testing.T) {
	prev := debug.SetGCPercent(20)
	t.Cleanup(func() { debug.SetGCPercent(prev) })
	restore := tuneExtractionGC()
	if got := debug.SetGCPercent(20); got != 20 {
		t.Errorf("during the run GC percent = %d, want the user's 20", got)
	}
	restore()
	if got := debug.SetGCPercent(20); got != 20 {
		t.Errorf("after the run GC percent = %d, want the user's 20", got)
	}
}
