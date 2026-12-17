package integration_test

// The SIGKILL scenarios of write-back plan 3.10's COMMIT-fault table:
// every fault kind runs with a kill right after the fault executed (the
// fault's on-disk state, the halt not yet processed) and — for the six
// kinds that halt — also right after the halt, and the parent reopens
// the store to prove the plan's "expected state after restart" column
// survives the kill:
//
//   - every acknowledged Durable op (a journal record of the child's
//     kind) is present EXACTLY ONCE after replay, both markers cover
//     the highest acknowledged seq, the applied prefix is truncated and
//     no sequence number is reused;
//   - busyMarkerMissing and markerUpdateZeroRows: store.Open refuses
//     naming the missing marker, both files byte-for-byte intact — the
//     kill must not have let Open assume 0.
//
// The child re-executes this binary through the 3.7 harness's protocol
// (crash_test.go's marker line, deadlines and lockedBuffer — reused
// from this side only, the way crashkill_test.go does, never forked):
// it builds the same writer+journal prefix harness prefix_test.go runs
// in-process, arms the fault AND one of the two new points
// (writeback.CrashAfterFault / CrashAfterHalt), and dies inside
// runBatch. The armed fault fires on the first batch after the warmup,
// so no blocker choreography is needed: which ops the fired batch held
// does not matter, only the fault's own on-disk state does — which is
// exactly what each kind's restart column claims.

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/store"
	"github.com/ChristianWSmith/spectra/internal/writeback"
)

const (
	// prefixKillChildEnv carries the scenario as "<kind>:<point>"; the
	// shared directory rides crashDirEnv (crash_test.go's protocol).
	prefixKillChildEnv = "SPECTRA_PREFIX_KILL_CHILD"
	// prefixKillKind is the registered record kind of the child's
	// Durable ops — the parent's filter for "what the child
	// acknowledged".
	prefixKillKind = "prefix-kill-op"
	// prefixKillTable is the one table the child's ops write; its
	// applies column is the exactly-once counter the parent reads.
	prefixKillTable = "prefix_ops"
)

// The eight fault kinds, split by their restart column: the two refusal
// kinds must stop Open; the rest must replay exactly once. All eight
// get the after-fault kill; only the six that halt get after-halt (the
// busy kinds that do not halt never reach haltLocked, so a child armed
// with after-halt there would never print its marker).
var (
	prefixKillRefusalKinds = map[string]bool{
		"busyMarkerMissing":    true,
		"markerUpdateZeroRows": true,
	}
	prefixKillHaltKinds = []string{
		"committedButErr", "rolledBackErr", "busyMarkerReadFails",
		"busyMarkerMissing", "busyMarkerUnexpected", "markerUpdateZeroRows",
	}
	prefixKillAllKinds = []string{
		"committedButErr", "rolledBackErr", "busyRolledBack", "busyButCommitted",
		"busyMarkerReadFails", "busyMarkerMissing", "busyMarkerUnexpected",
		"markerUpdateZeroRows",
	}
)

// prefixKillPayload is the child op's data: the row key the parent
// counts applies through.
type prefixKillPayload struct {
	ID uint64 `json:"id"`
}

// prefixKillApply upserts the op's row, counting committed applies — a
// record replayed over an already-applied row shows 2, never hidden by
// the primary key.
func prefixKillApply(tx *sql.Tx, p prefixKillPayload) error {
	_, err := tx.Exec(
		`INSERT INTO `+prefixKillTable+`(id, applies) VALUES (?, 1) `+
			`ON CONFLICT(id) DO UPDATE SET applies = applies + 1`, p.ID)
	return err
}

// decodePrefixKillRecord rebuilds the op a journal record carries — the
// store's replay path reaches it at the parent's reopen.
func decodePrefixKillRecord(b []byte) (writeback.Op, error) {
	var p prefixKillPayload
	if err := json.Unmarshal(b, &p); err != nil {
		return writeback.Op{}, fmt.Errorf("prefix-kill: decode payload: %w", err)
	}
	return writeback.Durable(prefixKillKind, "prefix-kill", "", []string{prefixKillTable}, p, prefixKillApply), nil
}

func init() {
	writeback.RegisterKind(prefixKillKind, 1, decodePrefixKillRecord)
}

// TestPrefixKillRecovery is the parent: one subtest per kind/point
// pair, each spawning a kill child and reopening its store afterwards.
func TestPrefixKillRecovery(t *testing.T) {
	if testing.Short() {
		t.Skip("the kill scenarios spawn and kill child processes; skipped in -short")
	}
	type scenario struct{ kind, point string }
	var scenarios []scenario
	for _, kind := range prefixKillAllKinds {
		scenarios = append(scenarios, scenario{kind, writeback.CrashAfterFault})
	}
	for _, kind := range prefixKillHaltKinds {
		scenarios = append(scenarios, scenario{kind, writeback.CrashAfterHalt})
	}
	for _, sc := range scenarios {
		t.Run(sc.kind+"-"+sc.point, func(t *testing.T) {
			runPrefixKill(t, sc.kind, sc.point)
		})
	}
}

// runPrefixKill spawns one child and asserts its kind's restart column
// over the state the kill left behind.
func runPrefixKill(t *testing.T, kind, point string) {
	t.Helper()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "spectra.db")
	journal := filepath.Join(dir, "spectra.wbj")
	out := &lockedBuffer{}

	cmd := exec.Command(os.Args[0], "-test.run=^TestPrefixKillChild$", "-test.timeout="+crashChildTimeout.String())
	cmd.Env = buildPrefixKillChildEnv(kind+":"+point, dir)
	cmd.Stdout = out
	cmd.Stderr = out
	if err := cmd.Start(); err != nil {
		t.Fatalf("start the prefix-kill child: %v", err)
	}
	waitCh := make(chan error, 1)
	go func() { waitCh <- cmd.Wait() }()

	// The 3.7 harness's wait: the marker, or an early exit (a child
	// that never armed), or the deadline — both failures carry the
	// child's output.
	marker := crashMarkerPrefix + " " + point
	deadline := time.After(crashMarkerDeadline)
	var exited bool
	var exitErr error
	for !strings.Contains(out.String(), marker) {
		select {
		case exitErr = <-waitCh:
			exited = true
			if !strings.Contains(out.String(), marker) {
				t.Fatalf("the prefix-kill child exited before reaching %q:\n%s", point, out.String())
			}
		case <-deadline:
			_ = cmd.Process.Kill()
			exitErr = <-waitCh
			t.Fatalf("the prefix-kill child never reached %q within %s (exit: %v):\n%s",
				point, crashMarkerDeadline, exitErr, out.String())
		case <-time.After(50 * time.Millisecond):
		}
	}
	if !exited {
		select {
		case exitErr = <-waitCh:
		case <-time.After(crashDeathDeadline):
			_ = cmd.Process.Kill()
			exitErr = <-waitCh
		}
	}
	if exitErr == nil {
		t.Fatalf("the prefix-kill child exited cleanly after the %q marker; the injection did not stop it:\n%s", point, out.String())
	}
	t.Logf("prefix-kill child output:\n%s", out.String())

	// What the child acknowledged: its journal records of its own kind,
	// read before any reopen (reopening trims the applied prefix).
	var mine []writeback.JournalRecord
	var maxSeq uint64
	for _, r := range readCrashJournal(t, journal) {
		if r.Kind != prefixKillKind {
			continue
		}
		mine = append(mine, r)
		if r.Seq > maxSeq {
			maxSeq = r.Seq
		}
	}
	if len(mine) == 0 {
		t.Fatalf("the child's journal holds no %q records: nothing was acknowledged\nchild output:\n%s",
			prefixKillKind, out.String())
	}

	if prefixKillRefusalKinds[kind] {
		// The plan's refusal row, survived through the kill: Open
		// refuses naming the missing marker, both files byte-for-byte
		// as the kill left them, every acknowledged record still there
		// (it never assumes 0 — which would re-apply records that
		// already applied).
		//
		// The child died with un-checkpointed WAL frames; the first
		// connection to open the database recovers them into the
		// database file. Run that recovery BEFORE capturing the bytes,
		// so the comparison below sees only the refusing open's own
		// effect (it must write nothing).
		if warm, werr := sql.Open("sqlite", dbPath+"?_pragma=busy_timeout(5000)"); werr == nil {
			var one int
			_ = warm.QueryRow(`SELECT COUNT(*) FROM sqlite_master`).Scan(&one)
			_ = warm.Close()
		}
		dbBefore := prefixKillFileBytes(dbPath)
		journalBefore := prefixKillFileBytes(journal)
		s, err := store.Open(dbPath)
		if err == nil {
			_ = s.Close()
			t.Fatalf("store.Open succeeded after the kill; want the missing-marker refusal")
		}
		if !strings.Contains(err.Error(), "write-back marker") {
			t.Errorf("Open error = %q, want it to name the missing marker", err)
		}
		if got := prefixKillFileBytes(dbPath); string(got) != string(dbBefore) {
			t.Error("the database file changed across the refusing open")
		}
		if got := prefixKillFileBytes(journal); string(got) != string(journalBefore) {
			t.Error("the journal changed across the refusing open")
		}
		// The fault's choreography survived the kill: the marker row is
		// gone (that is what the refusal is about).
		raw, oerr := sql.Open("sqlite", dbPath+"?_pragma=busy_timeout(5000)")
		if oerr != nil {
			t.Fatalf("open the database: %v", oerr)
		}
		var one int
		if qerr := raw.QueryRow(`SELECT batch_seq FROM writeback_applied WHERE id = 1`).Scan(&one); qerr == nil {
			t.Error("the marker row is still present; the fault's DELETE did not survive the kill")
		}
		_ = raw.Close()
		// Every acknowledged record is still in the journal.
		seen := map[uint64]bool{}
		for _, r := range readCrashJournal(t, journal) {
			seen[r.Seq] = true
		}
		for _, r := range mine {
			if !seen[r.Seq] {
				t.Errorf("the refusing open lost the journal record seq=%d", r.Seq)
			}
		}
		return
	}

	// The replay row: Open succeeds and applies each Durable op once.
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("reopen after the kill (replay refused?): %v\nchild output:\n%s", err, out.String())
	}
	db, err := sql.Open("sqlite", dbPath+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatalf("open the reopened database: %v", err)
	}
	defer func() { _ = db.Close() }()

	// Exactly once: every acknowledged record's op applied exactly one
	// time — committed before the kill and skipped by durable_seq, or
	// rolled back and replayed once, never both.
	for _, r := range mine {
		var p prefixKillPayload
		if err := json.Unmarshal(r.Payload, &p); err != nil {
			t.Fatalf("decode record seq=%d: %v", r.Seq, err)
		}
		var applies int
		if err := db.QueryRow(`SELECT applies FROM `+prefixKillTable+` WHERE id = ?`, p.ID).Scan(&applies); err != nil {
			t.Fatalf("count applies of op id=%d (seq %d): %v", p.ID, r.Seq, err)
		}
		if applies != 1 {
			t.Errorf("op id=%d (seq %d) is present %d time(s) after the kill's reopen, want exactly 1", p.ID, r.Seq, applies)
		}
	}
	// Both markers cover the highest acknowledged seq.
	var durable, batch uint64
	if err := db.QueryRow(`SELECT durable_seq, batch_seq FROM writeback_applied WHERE id = 1`).Scan(&durable, &batch); err != nil {
		t.Fatalf("read the markers: %v", err)
	}
	if durable < maxSeq || batch < maxSeq {
		t.Errorf("after the reopen markers read durable_seq=%d batch_seq=%d, both must be >= the highest acknowledged seq %d", durable, batch, maxSeq)
	}
	// The applied prefix left the journal: no record of the child's
	// kind survives the reopen's truncation (records above it are the
	// reopen's own repair writes).
	for _, r := range readCrashJournal(t, journal) {
		if r.Kind == prefixKillKind {
			t.Errorf("after the reopen the journal still holds record seq=%d: the applied prefix was not truncated", r.Seq)
		}
	}
	_ = st.Close()

	// No sequence number is reused: the first enqueue after the reopen
	// lands strictly above everything the kill ever used.
	st2, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("second reopen: %v", err)
	}
	postPath := fmt.Sprintf("/prefix-kill/%s/%s/post-reopen.dem", kind, point)
	if _, err := st2.CreateJob("import", postPath); err != nil {
		t.Fatalf("post-reopen job: %v", err)
	}
	if err := st2.Close(); err != nil {
		t.Fatalf("close after the second reopen: %v", err)
	}
	var after uint64
	if err := db.QueryRow(`SELECT batch_seq FROM writeback_applied WHERE id = 1`).Scan(&after); err != nil {
		t.Fatalf("read batch_seq after the post-reopen job: %v", err)
	}
	if after <= maxSeq {
		t.Errorf("the first enqueue after the reopen took seq %d, at or below the kill's highest seq %d: a sequence number was reused", after, maxSeq)
	}
}

// TestPrefixKillChild is the child half: it does nothing (skips)
// unless TestPrefixKillRecovery re-executed this binary with the
// protocol env set, so a plain `go test` never runs it standalone.
func TestPrefixKillChild(t *testing.T) {
	spec := os.Getenv(prefixKillChildEnv)
	if spec == "" {
		t.Skip("the prefix-kill child runs only when TestPrefixKillRecovery re-executes it")
	}
	kind, point, ok := strings.Cut(spec, ":")
	if !ok {
		t.Fatalf("%s=%q, want \"<kind>:<point>\"", prefixKillChildEnv, spec)
	}
	dir := os.Getenv(crashDirEnv)
	if dir == "" {
		t.Fatalf("%s is not set", crashDirEnv)
	}
	// Never inherit an armed point or fault (the parent strips them
	// too): arming happens only after the baseline Open, so Open's own
	// repair writes never trip a hook.
	t.Setenv(writeback.CrashPointEnv, "")
	t.Setenv(writeback.CommitFaultEnv, "")

	dbPath := filepath.Join(dir, "spectra.db")
	dsn := dbPath + "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)&_txlock=immediate&_pragma=synchronous(NORMAL)"

	// The baseline through the real store: schema, marker row, journal.
	s, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("baseline open: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatalf("baseline close: %v", err)
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatalf("open writer handle: %v", err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	defer func() { _ = db.Close() }()
	if _, err := db.Exec(`CREATE TABLE ` + prefixKillTable +
		` (id INTEGER PRIMARY KEY, applies INTEGER NOT NULL)`); err != nil {
		t.Fatalf("create %s: %v", prefixKillTable, err)
	}
	var warmDurable, warmBatch uint64
	if err := db.QueryRow(`SELECT durable_seq, batch_seq FROM writeback_applied WHERE id = 1`).
		Scan(&warmDurable, &warmBatch); err != nil {
		t.Fatalf("read the markers: %v", err)
	}
	j, err := writeback.OpenJournal(writeback.JournalOptions{Path: filepath.Join(dir, "spectra.wbj")})
	if err != nil {
		t.Fatalf("open journal: %v", err)
	}
	w := writeback.New(db, writeback.Options{Mode: writeback.Deferred})
	w.SetJournal(j)
	w.InitMarkers(warmBatch)
	seed := warmDurable
	if warmBatch > seed {
		seed = warmBatch
	}
	w.SeedSeq(seed + 1)

	// Warmup: one Durable + one Derived batch, committed before the
	// fault is armed — busyMarkerUnexpected's prevBatchSeq-1 needs a
	// committed batch (commitfault.go's note), and the kill points must
	// never fire on Open's or the warmup's writes.
	if _, err := w.Enqueue(writeback.Durable(prefixKillKind, "prefix-kill", "",
		[]string{prefixKillTable}, prefixKillPayload{ID: 1}, prefixKillApply)); err != nil {
		t.Fatalf("warmup durable enqueue: %v", err)
	}
	if _, err := w.Enqueue(writeback.Derived("prefix-kill", "",
		[]string{prefixKillTable}, prefixKillPayload{ID: 2}, prefixKillApply)); err != nil {
		t.Fatalf("warmup derived enqueue: %v", err)
	}
	if err := w.Fence(context.Background(), []string{prefixKillTable}, nil); err != nil {
		t.Fatalf("warmup fence: %v", err)
	}

	// Arm the fault and the kill point over an idle writer (the
	// settleDrain rule): the next batch is the scenario's own.
	t.Setenv(writeback.CommitFaultEnv, fmt.Sprintf("%s#%d", kind, time.Now().UnixNano()))
	t.Setenv(writeback.CrashPointEnv, point)

	// The faulted batch: mixed Durable and Derived ops (ids 3..8 — the
	// warmup owns 1 and 2, and every id must be unique: the parent
	// counts applies per id). The armed fault fires on its first
	// consult and the point kills the process inside runBatch — a fence
	// that returns at all means the injection missed.
	for i := 0; i < 6; i++ {
		id := uint64(3 + i)
		var op writeback.Op
		if i%2 == 0 {
			op = writeback.Durable(prefixKillKind, "prefix-kill", "",
				[]string{prefixKillTable}, prefixKillPayload{ID: id}, prefixKillApply)
		} else {
			op = writeback.Derived("prefix-kill", "",
				[]string{prefixKillTable}, prefixKillPayload{ID: id}, prefixKillApply)
		}
		if _, err := w.Enqueue(op); err != nil {
			t.Fatalf("enqueue faulted op %d: %v", id, err)
		}
	}
	ferr := w.Fence(context.Background(), []string{prefixKillTable}, nil)
	t.Fatalf("the crash point %q did not stop the process (fence returned %v)", point, ferr)
}

// prefixKillFileBytes reads a file for the byte-for-byte refusal
// comparisons; a missing file reads as nil (a refusing open must not
// create it).
func prefixKillFileBytes(path string) []byte {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	return b
}

// prefixKillChildEnv builds the child's environment: the protocol vars,
// the shared temp dir, and never an inherited crash point or commit
// fault (either would trip Open's own repair writes).
func buildPrefixKillChildEnv(spec, dir string) []string {
	env := make([]string, 0, len(os.Environ())+3)
	for _, e := range os.Environ() {
		if strings.HasPrefix(e, writeback.CrashPointEnv+"=") ||
			strings.HasPrefix(e, writeback.CommitFaultEnv+"=") ||
			strings.HasPrefix(e, prefixKillChildEnv+"=") {
			continue
		}
		env = append(env, e)
	}
	return append(env,
		prefixKillChildEnv+"="+spec,
		crashDirEnv+"="+dir,
	)
}
