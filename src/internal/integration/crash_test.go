package integration_test

// The crash harness (write-back plan 7, step 3.7): a parent test
// re-executes this test binary as a child that opens its own store in a
// temp directory the parent hands it, enqueues Durable ops, and dies at
// one of internal/writeback's injection points (crashinject.go):
//
//	after-journal  after a Durable op's journal fsync, before its apply
//	mid-batch      inside a batch's transaction, some ops of the batch
//	               applied and later ones not
//	after-commit   after the commit that moved durable_seq, before the
//	               journal records are truncated (truncation runs at the
//	               next Open)
//
// On unix the child prints a marker line and SIGKILLs itself; on
// Windows it prints the marker and parks, and the parent kills it — the
// two shapes plan 7 step 3.7 describes (crashstop_unix.go /
// crashstop_windows.go). The parent then reopens the store and asserts
// that every acknowledged op — every op whose record reached the journal
// — is present EXACTLY ONCE, that both markers cover the highest
// acknowledged seq, that the journal's applied prefix was truncated, and
// that the first enqueue after the reopen takes a seq above everything
// the crash ever used (no sequence number is reused).
//
// The child's expected-op set comes from a manifest it writes before
// each enqueue (crash-ops.json in the shared directory), cross-checked
// against the crash journal: a manifest op with no journal record was
// never acknowledged (the harness's timing assumption broke), and a
// target-kind journal record with no manifest entry is a surprise.

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/store"
	"github.com/ChristianWSmith/spectra/internal/store/storetest"
	"github.com/ChristianWSmith/spectra/internal/writeback"
)

const (
	// The parent→child protocol: the parent re-executes this binary with
	// these set; the child gates on the first and reads the other two.
	// The injection-point key itself is writeback.CrashPointEnv — armed
	// by the child AFTER store.Open so Open's own repair writes never
	// trip a hook (the storetest pattern for SPECTRA_* keys: the string
	// lives in writeback and is spelled here only where noted).
	crashChildEnv    = "SPECTRA_CRASH_CHILD"
	crashScenarioEnv = "SPECTRA_CRASH_SCENARIO"
	crashDirEnv      = "SPECTRA_CRASH_DIR"
	// crashMarkerPrefix is writeback's marker-line prefix — spelled
	// here the way storetest spells writeback/store env keys: keep the
	// two in step with crashinject.go's crashMarker.
	crashMarkerPrefix = "SPECTRA-CRASH-POINT"
)

const (
	// crashChildTimeout is the child's own -test.timeout: a child that
	// wedges before the injection dies with a goroutine dump instead of
	// holding the suite. The parent's deadline below outlives it.
	crashChildTimeout = 75 * time.Second
	// crashMarkerDeadline is the parent-side bound on the whole child:
	// hung child, hung pipe, anything — it is killed and the scenario
	// fails, never the suite.
	crashMarkerDeadline = 100 * time.Second
	// crashDeathDeadline is how long the parent waits between the
	// marker and the child's death. On unix the SIGKILL is immediate;
	// on Windows the child parks at the marker and this is the window
	// before the parent's own Kill.
	crashDeathDeadline = 15 * time.Second
)

// crashScenarios are the three injection points, one child each. The
// scenario name is what the child switches on; the point is what it
// arms and what the parent expects on the marker line.
var crashScenarios = []struct {
	scenario string
	point    string
}{
	{"after-journal", writeback.CrashAfterJournal},
	{"mid-batch", writeback.CrashMidBatch},
	{"after-commit", writeback.CrashAfterCommit},
}

// TestCrashRecovery is the parent: one subtest per injection point,
// each spawning a crash child and reopening its store afterwards.
func TestCrashRecovery(t *testing.T) {
	if testing.Short() {
		t.Skip("the crash harness spawns and kills child processes; skipped in -short")
	}
	for _, sc := range crashScenarios {
		t.Run(sc.scenario, func(t *testing.T) {
			runCrashScenario(t, sc.scenario, sc.point)
		})
	}
}

// settleDrain waits for every op acknowledged so far to resolve.
//
// This exists because every write returns at its ACKNOWLEDGEMENT:
// "the call returned" no longer implies "the writer is idle". Arming an
// injection point while earlier ops are still in flight lets THEIR batch
// fire it, killing the child before the op under test ever enqueues -
// which is exactly how the mid-batch scenario started failing once
// CreateJob stopped waiting. Drain first, so the point is armed over an
// idle writer and the scenario's own batch is the one that fires.
func settleDrain(t *testing.T, st *store.Store) {
	t.Helper()
	if err := st.Fence(context.Background(), writeback.AllTables); err != nil {
		t.Fatalf("settle pending ops before proceeding: %v", err)
	}
}

// TestCrashChild is the child half: it does nothing (skips) unless
// TestCrashRecovery re-executed this binary with the protocol env set,
// so a plain `go test` never runs it standalone.
func TestCrashChild(t *testing.T) {
	if os.Getenv(crashChildEnv) == "" {
		t.Skip("the crash child runs only when TestCrashRecovery re-executes it")
	}
	scenario := os.Getenv(crashScenarioEnv)
	dir := os.Getenv(crashDirEnv)
	if dir == "" {
		t.Fatalf("%s is not set", crashDirEnv)
	}
	// Never inherit an armed point (the parent strips it too): arming
	// happens only at the scenario's designated moment, after Open.
	t.Setenv(writeback.CrashPointEnv, "")
	// Every write waits for its own apply — that is what makes "journal
	// fsynced, not yet applied" structural for after-journal instead of
	// a race with the writer goroutine.
	storetest.ManualWriteback(t)
	if scenario == "mid-batch" {
		// The window the concurrent saves use to queue behind the slow
		// pre-job's in-flight batch: without it the writer admits each
		// op alone and no batch ever holds two ops. Set before Open —
		// the writer folds the default at creation — so Open's own
		// repair writes pay the same delay (two ops, seconds).
		writeback.SetSlowApply(time.Second)
	}

	// The converted tenants' scenarios (crashreplay_test.go) run their
	// own child flow — open, settle their seeds, write the manifest,
	// arm the point, fire — through the same protocol env keys, the
	// same manifest and the same parent runner as the three scenarios
	// below.
	if spec, ok := tenantScenarios[scenario]; ok {
		runTenantCrashChild(t, spec, dir)
		return
	}

	// The ops this scenario intends to enqueue, recorded before their
	// calls: the parent asserts every one that reached the journal is
	// present exactly once after the reopen.
	var ops []crashOp
	switch scenario {
	case "after-journal":
		ops = []crashOp{
			{Kind: "create-job", Key: fmt.Sprintf("/crash/%s/pre.dem", scenario)},
			{Kind: "create-job", Key: fmt.Sprintf("/crash/%s/target.dem", scenario)},
		}
	case "mid-batch":
		ops = []crashOp{
			{Kind: "create-job", Key: fmt.Sprintf("/crash/%s/pre.dem", scenario)},
			{Kind: "create-job", Key: fmt.Sprintf("/crash/%s/job.dem", scenario)},
			{Kind: "save-component", Key: "crash-mid-batch-component"},
			{Kind: "save-query", Key: "crash-mid-batch-query"},
		}
	case "after-commit":
		ops = []crashOp{{Kind: "save-query", Key: "crash-after-commit-query"}}
	default:
		t.Fatalf("unknown crash scenario %q", scenario)
	}
	writeCrashManifest(t, dir, ops)

	st, err := store.Open(filepath.Join(dir, "spectra.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	// Open's own repair writes return at their acknowledgement too, so
	// they may still be in flight here; drain them before anything arms
	// a point.
	settleDrain(t, st)

	switch scenario {
	case "after-journal":
		// Committed BEFORE arming: its record must be skipped by the
		// reopen (durable_seq), proving the skip path beside the replay.
		if _, err := st.CreateJob("import", ops[0].Key); err != nil {
			t.Fatalf("pre-crash job: %v", err)
		}
		// CreateJob returns at its acknowledgement, so the pre-job may
		// still be pending: drain it, or the next batch to run is the
		// pre-job's and the point fires for the wrong op.
		settleDrain(t, st)
		t.Setenv(writeback.CrashPointEnv, writeback.CrashAfterJournal)
		// Dies inside the enqueue, right after this job's journal fsync
		// and before anything applies it.
		if _, err := st.CreateJob("import", ops[1].Key); err != nil {
			t.Fatalf("the %s injection never fired: the target job returned: %v", writeback.CrashAfterJournal, err)
		}
		t.Fatalf("the %s injection never fired: the target job returned without dying", writeback.CrashAfterJournal)
	case "mid-batch":
		// Committed BEFORE arming: its record must be skipped by the
		// reopen, so the scenario always has at least one op on the
		// committed side of the crash no matter which later batch the
		// kill lands in.
		if _, err := st.CreateJob("import", ops[0].Key); err != nil {
			t.Fatalf("pre-crash job: %v", err)
		}
		// Same drain as after-journal: the pre-job returns at its
		// acknowledgement, so without this the armed point fires on the
		// pre-job's (or Open's repair) batch and the child dies before any
		// of the three targets enqueues - each target then reports
		// "never acknowledged".
		settleDrain(t, st)
		t.Setenv(writeback.CrashPointEnv, writeback.CrashMidBatch)
		// Three concurrent targets: the writer admits the first alone
		// (Manual mode, idle writer) and its slow apply is the window
		// the other two queue behind — so SOME batch ends up holding
		// two of the three, and the kill lands inside that batch's
		// transaction after its first apply.
		resCh := make(chan opResult, 3)
		go func() {
			fmt.Println("child: job start")
			_, err := st.CreateJob("import", ops[1].Key)
			fmt.Printf("child: job returned err=%v\n", err)
			resCh <- opResult{"job", err}
		}()
		go func() {
			fmt.Println("child: component start")
			_, err := st.SaveComponent("", ops[2].Key, "crash harness component source", store.ComponentRefs{})
			fmt.Printf("child: component returned err=%v\n", err)
			resCh <- opResult{"component", err}
		}()
		go func() {
			fmt.Println("child: query start")
			_, err := st.SaveQuery(ops[3].Key, "SELECT 1", "crash harness")
			fmt.Printf("child: query returned err=%v\n", err)
			resCh <- opResult{"query", err}
		}()
		// The kill lands in the writer's batch; three returns mean no
		// batch ever held two ops (the errors say which op refused).
		var got []string
		for i := 0; i < 3; i++ {
			r := <-resCh
			got = append(got, fmt.Sprintf("%s: %v", r.label, r.err))
		}
		t.Fatalf("the %s injection never fired; all three ops returned: %s",
			writeback.CrashMidBatch, strings.Join(got, "; "))
	case "after-commit":
		t.Setenv(writeback.CrashPointEnv, writeback.CrashAfterCommit)
		// Dies right after this query's batch commits: the row and both
		// markers durable, the journal record still on disk.
		if _, err := st.SaveQuery(ops[0].Key, "SELECT 1", "crash harness"); err != nil {
			t.Fatalf("the %s injection never fired: the query returned: %v", writeback.CrashAfterCommit, err)
		}
		t.Fatalf("the %s injection never fired: the query returned without dying", writeback.CrashAfterCommit)
	}
}

// crashOp is one op the child intended to enqueue: its record kind plus
// the key its row is counted by (jobs.path, components.name,
// saved_queries.name). Want is the row count the reopen must show for
// that key — nil means 1 (every create-shaped op); a delete-shaped op
// records 0, its effect present exactly once reading as the row's
// absence.
type crashOp struct {
	Kind string `json:"kind"`
	Key  string `json:"key"`
	Want *int   `json:"want,omitempty"`
}

// want is the expected count: 1 unless the op says otherwise.
func (o crashOp) want() int {
	if o.Want != nil {
		return *o.Want
	}
	return 1
}

// opResult labels a concurrent op's outcome for the never-fired report.
type opResult struct {
	label string
	err   error
}

// writeCrashManifest records the scenario's intended ops where the
// parent can read them after the child dies.
func writeCrashManifest(t *testing.T, dir string, ops []crashOp) {
	t.Helper()
	b, err := json.Marshal(ops)
	if err != nil {
		t.Fatalf("marshal crash manifest: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "crash-ops.json"), b, 0o644); err != nil {
		t.Fatalf("write crash manifest: %v", err)
	}
}

func readCrashManifest(t *testing.T, dir string) []crashOp {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, "crash-ops.json"))
	if err != nil {
		t.Fatalf("read crash manifest: %v", err)
	}
	var ops []crashOp
	if err := json.Unmarshal(b, &ops); err != nil {
		t.Fatalf("parse crash manifest: %v", err)
	}
	if len(ops) == 0 {
		t.Fatal("the crash manifest is empty: the child recorded no ops")
	}
	return ops
}

// readCrashJournal opens the journal read-only in spirit: OpenJournal
// validates it (framing, crc, seq order) and returns the records; with
// every payload small enough to stay inline and no torn tail possible
// after an acknowledged fsync, this changes no bytes.
func readCrashJournal(t *testing.T, path string) []writeback.JournalRecord {
	t.Helper()
	j, err := writeback.OpenJournal(writeback.JournalOptions{Path: path})
	if err != nil {
		t.Fatalf("open the crash journal for reading: %v", err)
	}
	recs := j.Records()
	if err := j.Close(); err != nil {
		t.Fatalf("close the crash journal: %v", err)
	}
	return recs
}

// crashCountSQL is the per-kind row count an exactly-once assertion
// runs: the table each kind's apply inserts into, keyed by the column
// that identifies the row.
func crashCountSQL(kind string) (string, bool) {
	switch kind {
	case "create-job":
		return `SELECT COUNT(*) FROM jobs WHERE path = ?`, true
	case "save-component":
		return `SELECT COUNT(*) FROM components WHERE name = ?`, true
	case "save-query":
		return `SELECT COUNT(*) FROM saved_queries WHERE name = ?`, true
	}
	// The converted tenants' kinds (crashreplay_test.go): each maps to
	// the table its apply writes, keyed by the column its manifest key
	// holds — a SQL with no `?` counts whole-table (a keyless op).
	if q, ok := tenantCountSQL[kind]; ok {
		return q, true
	}
	return "", false
}

// crashKeyField is the JSON field of a kind's payload that carries the
// identifying key (createJobPayload.Path; the name-keyed payloads). A
// dotted path walks into a nested payload (Q.name); "" marks a keyless
// payload (struct{}{}), which the cross-check matches by kind alone.
func crashKeyField(kind string) string {
	if f, ok := tenantKeyField[kind]; ok {
		return f
	}
	if kind == "create-job" {
		return "Path"
	}
	return "Name"
}

// crashPayloadKey reads a journal record's identifying key out of its
// raw JSON payload: a dotted field path walks into nested payloads, and
// a numeric id (int64s do not survive JSON) stringifies the way the
// manifest records it. A keyless kind (crashKeyField "") returns "" and
// is matched by kind alone.
func crashPayloadKey(t *testing.T, rec writeback.JournalRecord) string {
	t.Helper()
	field := crashKeyField(rec.Kind)
	if field == "" {
		return ""
	}
	var m map[string]any
	if err := json.Unmarshal(rec.Payload, &m); err != nil {
		t.Fatalf("journal record seq=%d (kind %q) payload: %v", rec.Seq, rec.Kind, err)
	}
	var cur any = m
	for _, part := range strings.Split(field, ".") {
		obj, ok := cur.(map[string]any)
		if !ok {
			t.Fatalf("journal record seq=%d (kind %q) payload carries no %q", rec.Seq, rec.Kind, field)
		}
		cur, ok = obj[part]
		if !ok {
			t.Fatalf("journal record seq=%d (kind %q) payload carries no %q", rec.Seq, rec.Kind, field)
		}
	}
	switch v := cur.(type) {
	case string:
		if v == "" {
			t.Fatalf("journal record seq=%d (kind %q) payload carries an empty %q", rec.Seq, rec.Kind, field)
		}
		return v
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	}
	t.Fatalf("journal record seq=%d (kind %q) payload field %q is neither a string nor a number", rec.Seq, rec.Kind, field)
	return ""
}

// lockedBuffer is the child's combined stdout/stderr: written by exec's
// pipe copiers, read by the test goroutine.
type lockedBuffer struct {
	mu sync.Mutex
	b  strings.Builder
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// runCrashScenario spawns the child for one scenario, waits for its
// marker and death under deadlines, then reopens the store and asserts
// exactly-once replay.
func runCrashScenario(t *testing.T, scenario, point string) {
	t.Helper()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "spectra.db")
	journalPath := filepath.Join(dir, "spectra.wbj")
	out := &lockedBuffer{}

	cmd := exec.Command(os.Args[0], "-test.run=^TestCrashChild$", "-test.timeout="+crashChildTimeout.String())
	cmd.Env = buildCrashChildEnv(scenario, dir)
	cmd.Stdout = out
	cmd.Stderr = out
	if err := cmd.Start(); err != nil {
		t.Fatalf("start the crash child: %v", err)
	}
	waitCh := make(chan error, 1)
	go func() { waitCh <- cmd.Wait() }()

	// Wait for the marker — or an early exit (a child that never armed),
	// or the deadline (a child that hung): both are failures with the
	// child's output attached.
	marker := crashMarkerPrefix + " " + point
	deadline := time.After(crashMarkerDeadline)
	var exited bool
	var exitErr error
	for !strings.Contains(out.String(), marker) {
		select {
		case exitErr = <-waitCh:
			exited = true
			if !strings.Contains(out.String(), marker) {
				t.Fatalf("the crash child exited before reaching %q:\n%s", point, out.String())
			}
		case <-deadline:
			_ = cmd.Process.Kill()
			exitErr = <-waitCh
			t.Fatalf("the crash child never reached %q within %s (exit: %v):\n%s", point, crashMarkerDeadline, exitErr, out.String())
		case <-time.After(50 * time.Millisecond):
		}
	}
	// Marker seen: the child stops itself (SIGKILL on unix) or, on
	// Windows, waits here for our kill — either way it must be dead
	// before the store is reopened underneath it.
	if !exited {
		select {
		case exitErr = <-waitCh:
		case <-time.After(crashDeathDeadline):
			_ = cmd.Process.Kill()
			exitErr = <-waitCh
		}
	}
	if exitErr == nil {
		t.Fatalf("the crash child exited cleanly after the %q marker; the injection did not stop it:\n%s", point, out.String())
	}
	t.Logf("crash child output:\n%s", out.String())

	// The child's intended ops, then the journal that is the record of
	// what was actually acknowledged.
	manifest := readCrashManifest(t, dir)
	crashRecs := readCrashJournal(t, journalPath)
	var maxSeq uint64
	for _, r := range crashRecs {
		if r.Seq > maxSeq {
			maxSeq = r.Seq
		}
	}
	if maxSeq == 0 {
		t.Fatalf("the crash journal holds no records: nothing was acknowledged\nchild output:\n%s", out.String())
	}

	// Journal ↔ manifest: every intended op reached the journal (the
	// harness enqueues each before it can be killed — a miss means the
	// timing assumption broke), and every target-kind record was
	// intended (Open's own repair records carry other kinds). Counted
	// as multisets: a scenario may enqueue two records of one kind
	// under one key, and a lost second record must not hide behind the
	// first's presence.
	manifestCount := make(map[string]int, len(manifest))
	targetKinds := make(map[string]bool, len(manifest))
	for _, op := range manifest {
		manifestCount[op.Kind+"\x00"+op.Key]++
		targetKinds[op.Kind] = true
	}
	journalCount := make(map[string]int, len(manifest))
	for _, r := range crashRecs {
		if !targetKinds[r.Kind] {
			continue // repair-jobs / repair-matches / metrics.ensure-table: infrastructure
		}
		journalCount[r.Kind+"\x00"+crashPayloadKey(t, r)]++
	}
	for k, want := range manifestCount {
		got := journalCount[k]
		if got == want {
			continue
		}
		kind, key, _ := strings.Cut(k, "\x00")
		if got == 0 {
			t.Errorf("the child intended %s %q but its record never reached the journal: it was never acknowledged", kind, key)
		} else {
			t.Errorf("the journal holds %d acknowledged %s record(s) for %q, the child intended %d", got, kind, key, want)
		}
	}
	for k, got := range journalCount {
		if manifestCount[k] == 0 {
			kind, key, _ := strings.Cut(k, "\x00")
			t.Errorf("the journal holds %d acknowledged %s record(s) for %q that the child never intended", got, kind, key)
		}
	}

	// Reopen: replay must succeed (a refusal, a decode failure or a
	// double-apply colliding on a primary key all surface here)…
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("reopen after the crash (replay refused?): %v\nchild output:\n%s", err, out.String())
	}
	if err := st.Close(); err != nil {
		t.Fatalf("close after the reopen: %v", err)
	}

	// …and every acknowledged op must be present exactly once.
	db, err := sql.Open("sqlite", dbPath+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatalf("open the reopened database: %v", err)
	}
	defer func() { _ = db.Close() }()
	for _, op := range manifest {
		q, ok := crashCountSQL(op.Kind)
		if !ok {
			t.Fatalf("the manifest holds an unknown kind %q", op.Kind)
		}
		want := op.want()
		var n int
		var countErr error
		if strings.Contains(q, "?") {
			countErr = db.QueryRow(q, op.Key).Scan(&n)
		} else {
			countErr = db.QueryRow(q).Scan(&n) // keyless op: whole-table count
		}
		if countErr != nil {
			t.Fatalf("count %s %q: %v", op.Kind, op.Key, countErr)
		}
		if n != want {
			t.Errorf("%s %q is present %d time(s) after the reopen, want exactly %d — every acknowledged op exactly once", op.Kind, op.Key, n, want)
		}
	}

	// Both markers cover the highest acknowledged seq (plan 4.5 item 4,
	// fact 2): replay advanced them, so nothing above them can ever be
	// applied twice and no later enqueue can hand a used seq back out.
	var durable, batch uint64
	if err := db.QueryRow(`SELECT durable_seq, batch_seq FROM writeback_applied WHERE id = 1`).Scan(&durable, &batch); err != nil {
		t.Fatalf("read the markers: %v", err)
	}
	if durable < maxSeq || batch < maxSeq {
		t.Errorf("after the reopen markers read durable_seq=%d batch_seq=%d, both must be >= the highest acknowledged seq %d", durable, batch, maxSeq)
	}

	// The applied prefix left the journal: no record the crash ever
	// acknowledged survives the reopen's truncation (records above it
	// are the reopen's own repair writes).
	for _, r := range readCrashJournal(t, journalPath) {
		if r.Seq <= maxSeq {
			t.Errorf("after the reopen the journal still holds record seq=%d (kind %q): the applied prefix was not truncated", r.Seq, r.Kind)
		}
	}

	// No sequence number is reused: the first enqueue after the reopen
	// lands strictly above everything the crash used and strictly above
	// the markers as they read now.
	postPath := fmt.Sprintf("/crash/%s/post-reopen.dem", scenario)
	st2, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("second reopen: %v", err)
	}
	if _, err := st2.CreateJob("import", postPath); err != nil {
		t.Fatalf("post-reopen job: %v", err)
	}
	if err := st2.Close(); err != nil {
		t.Fatalf("close after the second reopen: %v", err)
	}
	var after uint64
	var postCount int
	if err := db.QueryRow(`SELECT batch_seq FROM writeback_applied WHERE id = 1`).Scan(&after); err != nil {
		t.Fatalf("read batch_seq after the post-reopen job: %v", err)
	}
	if after <= maxSeq {
		t.Errorf("the first enqueue after the reopen took seq %d, at or below the crash's highest seq %d: a sequence number was reused", after, maxSeq)
	}
	if after <= batch {
		t.Errorf("batch_seq did not advance across the reopen: %d then %d", batch, after)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM jobs WHERE path = ?`, postPath).Scan(&postCount); err != nil {
		t.Fatalf("count the post-reopen job: %v", err)
	}
	if postCount != 1 {
		t.Errorf("the post-reopen job is present %d time(s), want exactly 1", postCount)
	}
}

// buildCrashChildEnv builds the child's environment: the protocol vars,
// the shared temp dir, and never an inherited crash point (an ambient
// SPECTRA_TEST_CRASH_POINT would trip Open's own repair writes).
func buildCrashChildEnv(scenario, dir string) []string {
	env := make([]string, 0, len(os.Environ())+3)
	for _, e := range os.Environ() {
		if strings.HasPrefix(e, writeback.CrashPointEnv+"=") {
			continue
		}
		env = append(env, e)
	}
	return append(env,
		crashChildEnv+"=1",
		crashScenarioEnv+"="+scenario,
		crashDirEnv+"="+dir,
	)
}
