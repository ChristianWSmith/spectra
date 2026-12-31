package cs2data

import (
	"os"
	"path/filepath"
	"testing"
)

// progressLog records every report of one phase, in order.
type progressLog struct {
	calls [][2]int64
}

func (l *progressLog) record(done, total int64) {
	l.calls = append(l.calls, [2]int64{done, total})
}

// check fails the test unless the reports never fall, never pass the total, agree on the total, and end at
// (total, total). The total is want.
func (l *progressLog) check(t *testing.T, phase string, want int64) {
	t.Helper()
	if len(l.calls) == 0 {
		t.Fatalf("%s: no report", phase)
	}
	var last int64
	for i, c := range l.calls {
		done, total := c[0], c[1]
		if total != want {
			t.Fatalf("%s report %d: total %d, want %d", phase, i, total, want)
		}
		if done < last {
			t.Fatalf("%s report %d: done fell from %d to %d", phase, i, last, done)
		}
		if done > total {
			t.Fatalf("%s report %d: done %d passes the total %d", phase, i, done, total)
		}
		last = done
	}
	end := l.calls[len(l.calls)-1]
	if end[0] != want || end[1] != want {
		t.Fatalf("%s ended at %v, want (%d, %d)", phase, end, want, want)
	}
}

// TestTransferProgressCountsEveryPhaseToTheBytes: the export's two passes (digests, zip entries) and the
// import's two passes (check, unpack) each report monotone bytes that end at the total of the data files.
func TestTransferProgressCountsEveryPhaseToTheBytes(t *testing.T) {
	_, c := synthetic(t)
	var want int64
	for _, it := range c.Items {
		fi, err := os.Stat(it.Local)
		if err != nil {
			t.Fatal(err)
		}
		want += fi.Size()
	}
	var hashed, written progressLog
	c.Hashed, c.Written = hashed.record, written.record
	dest := filepath.Join(t.TempDir(), "data.zip")
	if err := Write(dest, c); err != nil {
		t.Fatal(err)
	}
	hashed.check(t, "hash", want)
	written.check(t, "write", want)

	a, err := Open(dest)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = a.Close() }()
	if a.Size() != want {
		t.Fatalf("Size() = %d, want %d", a.Size(), want)
	}
	var verified, unpacked progressLog
	if err := a.Check(verified.record); err != nil {
		t.Fatal(err)
	}
	verified.check(t, "verify", want)
	root := t.TempDir()
	if err := a.Unpack(root, unpacked.record); err != nil {
		t.Fatal(err)
	}
	unpacked.check(t, "unpack", want)
}

// TestTransferProgressIsSilentWithoutCallbacks: a nil report is allowed everywhere (the CLI passes none).
func TestTransferProgressIsSilentWithoutCallbacks(t *testing.T) {
	_, c := synthetic(t)
	dest := filepath.Join(t.TempDir(), "data.zip")
	if err := Write(dest, c); err != nil {
		t.Fatal(err)
	}
	a, err := Open(dest)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = a.Close() }()
	if err := a.Check(nil); err != nil {
		t.Fatal(err)
	}
	if err := a.Unpack(t.TempDir(), nil); err != nil {
		t.Fatal(err)
	}
}
