package writeback

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The spill tests exercise wbj/<seq>.bin: the payload that leaves the
// journal file for anything over SpillThreshold, its per-platform
// durability path (spill.go, syncdir_*.go) and the orphan rules open
// applies (plan 4.5 item 3).

func TestSpillPayloadRoundTrips(t *testing.T) {
	dir, path := testJournalPath(t)
	j, err := OpenJournal(JournalOptions{Path: path})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	// Exactly at the threshold the payload stays inline; one byte over
	// it spills — the decision is on the raw payload, before
	// compression.
	inline := pattern(SpillThreshold)
	big := pattern(SpillThreshold + 1)
	if err := appendRecord(t, j, 1, "tests", Record{Kind: "import", Payload: inline}); err != nil {
		t.Fatalf("append 1: %v", err)
	}
	if err := appendRecord(t, j, 2, "tests", Record{Kind: "import", Payload: big}); err != nil {
		t.Fatalf("append 2: %v", err)
	}

	// The spilled payload lives in wbj/2.bin under its final name —
	// the exact listing also proves no tmp+rename leftovers exist.
	entries, err := os.ReadDir(filepath.Join(dir, "wbj"))
	if err != nil {
		t.Fatalf("read spill dir: %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != "2.bin" {
		names := make([]string, len(entries))
		for i, e := range entries {
			names[i] = e.Name()
		}
		t.Fatalf("spill dir holds %v, want [2.bin]", names)
	}
	if err := j.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	j2, err := OpenJournal(JournalOptions{Path: path})
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	recs := j2.Records()
	if len(recs) != 2 {
		t.Fatalf("replay read %d records, want 2", len(recs))
	}
	if recs[0].Spilled {
		t.Error("the threshold payload was recorded as spilled")
	}
	if !bytes.Equal(recs[0].Payload, inline) {
		t.Error("the inline payload did not round-trip")
	}
	if !recs[1].Spilled {
		t.Fatal("the over-threshold payload was recorded as inline")
	}
	if !bytes.Equal(recs[1].Payload, big) {
		t.Error("the spilled payload did not round-trip")
	}
	if err := j2.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
}

func TestSpillFileFaultsStopReplay(t *testing.T) {
	// Each fault damages the one spill file a record depends on; each
	// must stop replay with an error naming that record, leaving the
	// journal byte-for-byte intact (plan 4.5 item 3: "Open refuses with
	// an error naming the record. The journal stays intact.").
	setup := func(t *testing.T) (spill, journal string) {
		t.Helper()
		dir, path := testJournalPath(t)
		j, err := OpenJournal(JournalOptions{Path: path})
		if err != nil {
			t.Fatalf("open: %v", err)
		}
		if err := appendRecord(t, j, 1, "tests", Record{Kind: "import", Payload: pattern(SpillThreshold + 1)}); err != nil {
			t.Fatalf("append: %v", err)
		}
		if err := j.Close(); err != nil {
			t.Fatalf("close: %v", err)
		}
		return filepath.Join(dir, "wbj", "1.bin"), path
	}
	faults := map[string]func(t *testing.T, spill string){
		"missing": func(t *testing.T, spill string) {
			if err := os.Remove(spill); err != nil {
				t.Fatalf("remove: %v", err)
			}
		},
		"short": func(t *testing.T, spill string) {
			st, err := os.Stat(spill)
			if err != nil {
				t.Fatalf("stat: %v", err)
			}
			if err := os.Truncate(spill, st.Size()-10); err != nil {
				t.Fatalf("truncate: %v", err)
			}
		},
		"crc mismatch": func(t *testing.T, spill string) {
			data, err := os.ReadFile(spill)
			if err != nil {
				t.Fatalf("read: %v", err)
			}
			data[len(data)/2] ^= 0xff // same length, different bytes
			if err := os.WriteFile(spill, data, 0o644); err != nil {
				t.Fatalf("write: %v", err)
			}
		},
	}
	for name, fault := range faults {
		t.Run(name, func(t *testing.T) {
			spill, journal := setup(t)
			fault(t, spill)
			before, err := os.ReadFile(journal)
			if err != nil {
				t.Fatalf("read journal: %v", err)
			}
			_, err = OpenJournal(JournalOptions{Path: journal})
			if err == nil {
				t.Fatal("a damaged spill file did not stop replay")
			}
			if !strings.Contains(err.Error(), "seq=1") {
				t.Errorf("error does not name the record: %v", err)
			}
			after, err := os.ReadFile(journal)
			if err != nil {
				t.Fatalf("read journal: %v", err)
			}
			if !bytes.Equal(before, after) {
				t.Error("the journal was modified by the failed open")
			}
		})
	}
}

func TestOrphanSpillFilesRemovedAtOpen(t *testing.T) {
	dir, path := testJournalPath(t)
	spillDir := filepath.Join(dir, "wbj")
	j, err := OpenJournal(JournalOptions{Path: path})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	// seq 1 inline, seq 2 spilled and applied, seq 3 spilled and still
	// pending (its record is above durable_seq).
	if err := appendRecord(t, j, 1, "tests", Record{Kind: "import", Payload: []byte(`{"n":1}`)}); err != nil {
		t.Fatalf("append 1: %v", err)
	}
	if err := appendRecord(t, j, 2, "tests", Record{Kind: "import", Payload: pattern(SpillThreshold + 1)}); err != nil {
		t.Fatalf("append 2: %v", err)
	}
	if err := appendRecord(t, j, 3, "tests", Record{Kind: "import", Payload: pattern(SpillThreshold + 1)}); err != nil {
		t.Fatalf("append 3: %v", err)
	}
	if err := j.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	// An orphan with no record: a crash between the file and the
	// record that commits it.
	if err := os.WriteFile(filepath.Join(spillDir, "99.bin"), []byte("junk"), 0o644); err != nil {
		t.Fatalf("write orphan: %v", err)
	}
	// A file the journal never wrote: not ours, left alone.
	other := filepath.Join(spillDir, "notes.txt")
	if err := os.WriteFile(other, []byte("keep"), 0o644); err != nil {
		t.Fatalf("write bystander: %v", err)
	}

	j2, err := OpenJournal(JournalOptions{Path: path, DurableSeq: 2})
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	entries, err := os.ReadDir(spillDir)
	if err != nil {
		t.Fatalf("read spill dir: %v", err)
	}
	names := make([]string, len(entries))
	for i, e := range entries {
		names[i] = e.Name()
	}
	// 99.bin has no record, 2.bin is at/below durable_seq; 3.bin is
	// replay's, and the bystander was never touched.
	if len(names) != 2 || names[0] != "3.bin" || names[1] != "notes.txt" {
		t.Errorf("spill dir holds %v, want [3.bin notes.txt]", names)
	}
	recs := j2.Records()
	if len(recs) != 3 {
		t.Fatalf("replay read %d records, want 3", len(recs))
	}
	if !bytes.Equal(recs[2].Payload, pattern(SpillThreshold+1)) {
		t.Error("the kept record's spilled payload did not round-trip")
	}
	if err := j2.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
}
