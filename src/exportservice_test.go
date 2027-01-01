package main

import (
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/budget/budgettest"
	"github.com/ChristianWSmith/spectra/internal/exportsession"
)

// newExportTestService returns an ExportService over a real exportsession
// Manager on a fresh temp dir, with a one-token budget (headroom gate off) so
// the session activates without waiting. progress collects every report the
// manager emits, so a test can read the manager's own byte accounting.
func newExportTestService(t *testing.T) (*ExportService, *exportsession.Manager, string, *progressLog) {
	t.Helper()
	dir := t.TempDir()
	b := budgettest.New(1)
	b.SetHeadroom(0)
	pl := &progressLog{}
	// The manager throttles non-final reports to one per ProgressMinGap. A clock
	// that advances a full second per call lets every report through, so the
	// last report reflects the latest accepted chunk.
	var ticks atomic.Int64
	base := time.Unix(0, 0)
	m, err := exportsession.NewManager(t.Context(), exportsession.Config{
		Dir:      dir,
		Budget:   b,
		Progress: pl.add,
		Now:      func() time.Time { return base.Add(time.Duration(ticks.Add(1)) * time.Second) },
	})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	return &ExportService{mgr: m}, m, dir, pl
}

// progressLog is a concurrency-safe sink for the manager's progress reports.
type progressLog struct {
	mu   sync.Mutex
	list []exportsession.Progress
}

func (p *progressLog) add(r exportsession.Progress) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.list = append(p.list, r)
}

// last returns the most recent report, or false when none arrived.
func (p *progressLog) last() (exportsession.Progress, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.list) == 0 {
		return exportsession.Progress{}, false
	}
	return p.list[len(p.list)-1], true
}

// postChunk drives handleExportChunk the way the asset server does: p is the
// path after /api/export/session/, and the body is the raw chunk bytes.
func postChunk(mgr *exportsession.Manager, p, index string, body []byte) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/api/export/session/"+p+"?index="+index, bytes.NewReader(body))
	rec := httptest.NewRecorder()
	handleExportChunk(mgr, rec, req, p)
	return rec
}

// TestHandleExportChunkNilManagerAnswers503 pins that a chunk POST with no
// export sink (the directory could not be created at start-up) answers 503
// Service Unavailable, not 200 or a 4xx. Must-fail: if the nil guard at the top
// of handleExportChunk is removed, mgr.MaxChunkBytes() dereferences nil and the
// test panics; if the guard returns 200 or 404 instead of 503, the status check fails.
func TestHandleExportChunkNilManagerAnswers503(t *testing.T) {
	rec := postChunk(nil, "abc/chunk", "0", []byte("data"))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("nil manager: status = %d, want %d (body %q)", rec.Code, http.StatusServiceUnavailable, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), errExportUnavailable.Error()) {
		t.Errorf("nil manager: body = %q, want it to name %q", rec.Body.String(), errExportUnavailable.Error())
	}
}

// TestHandleExportChunkNonNumericIndexIs400 pins that an index query value that
// is not a non-negative integer is refused with 400 Bad Request before the chunk
// reaches the session. The session must not receive the bytes: no progress
// report may show a chunk. Must-fail: if the strconv.Atoi error check is dropped
// (or the 400 becomes 200/204), the status check fails; if the index is passed
// through as 0, the progress check below sees chunks=1 and fails.
func TestHandleExportChunkNonNumericIndexIs400(t *testing.T) {
	for _, bad := range []string{"abc", "", "1.5", "-1", "0x1"} {
		t.Run("index="+bad, func(t *testing.T) {
			svc, mgr, _, pl := newExportTestService(t)
			id, err := svc.StartExport(testExportDest, "")
			if err != nil {
				t.Fatalf("StartExport: %v", err)
			}
			rec := postChunk(mgr, id+"/chunk", bad, []byte("data"))
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("index %q: status = %d, want %d", bad, rec.Code, http.StatusBadRequest)
			}
			if p, ok := pl.last(); ok && p.Chunks != 0 {
				t.Errorf("index %q: session accepted %d chunk(s) after a refused index", bad, p.Chunks)
			}
		})
	}
}

// TestHandleExportChunkValidChunkReachesManager pins that a well-formed POST
// (index 0, the live session id) is handed to the manager and written: the 204
// answer, the manager's own progress accounting (Bytes, Chunks), and the temp
// file on disk all agree on the chunk. Must-fail: if handleExportChunk stops
// calling mgr.Append (or drops the body), the status is still 204 but the byte
// and chunk counts and the file size are zero, so the checks fail; if the body is
// not read, the file size check fails.
func TestHandleExportChunkValidChunkReachesManager(t *testing.T) {
	svc, mgr, dir, pl := newExportTestService(t)
	id, err := svc.StartExport(testExportDest, "")
	if err != nil {
		t.Fatalf("StartExport: %v", err)
	}
	chunk := []byte("hello")
	rec := postChunk(mgr, id+"/chunk", "0", chunk)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("valid chunk: status = %d, want %d (body %q)", rec.Code, http.StatusNoContent, rec.Body.String())
	}
	p, ok := pl.last()
	if !ok {
		t.Fatalf("no progress report after an accepted chunk")
	}
	if p.Bytes != int64(len(chunk)) || p.Chunks != 1 {
		t.Errorf("manager accounting: bytes=%d chunks=%d, want bytes=%d chunks=1", p.Bytes, p.Chunks, len(chunk))
	}
	parts, err := filepath.Glob(filepath.Join(dir, "export-*.part"))
	if err != nil {
		t.Fatalf("glob: %v", err)
	}
	if len(parts) != 1 {
		t.Fatalf("temp files = %d, want 1", len(parts))
	}
	got, err := os.ReadFile(parts[0])
	if err != nil {
		t.Fatalf("read temp file: %v", err)
	}
	if !bytes.Equal(got, chunk) {
		t.Errorf("temp file = %q, want %q", got, chunk)
	}
}

// TestHandleExportChunkOutOfOrderIs409 pins that an index other than the next
// expected one (here 1 before 0) is refused with 409 Conflict, the mapping
// exportChunkStatus uses for exportsession.ErrOutOfOrder. The refusal is not
// fatal: the expected chunk 0 is still accepted afterwards. Must-fail: if
// exportChunkStatus maps ErrOutOfOrder to anything but 409 (or the errors.Is case
// is removed so it falls to 500), the status check fails; if the manager treats
// the refusal as fatal, the follow-up chunk 0 is refused and the second check fails.
func TestHandleExportChunkOutOfOrderIs409(t *testing.T) {
	svc, mgr, _, _ := newExportTestService(t)
	id, err := svc.StartExport(testExportDest, "")
	if err != nil {
		t.Fatalf("StartExport: %v", err)
	}
	rec := postChunk(mgr, id+"/chunk", "1", []byte("late"))
	if rec.Code != http.StatusConflict {
		t.Fatalf("out-of-order chunk: status = %d, want %d (body %q)", rec.Code, http.StatusConflict, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "out of order") {
		t.Errorf("out-of-order body = %q, want it to say %q", rec.Body.String(), "out of order")
	}
	rec = postChunk(mgr, id+"/chunk", "0", []byte("first"))
	if rec.Code != http.StatusNoContent {
		t.Errorf("expected chunk 0 after a refused chunk: status = %d, want %d (refusal must not end the session)", rec.Code, http.StatusNoContent)
	}
}

// TestHandleExportChunkUnknownSessionIs404 pins that a chunk for an id that is
// not the current session answers 404, not 204, so a stale page cannot write
// into a newer export. Must-fail: if the exportsession.ErrNotFound case is
// dropped from exportChunkStatus, the 500 default fails the status check; if
// Manager.session stops comparing ids, the chunk is accepted and the check fails.
func TestHandleExportChunkUnknownSessionIs404(t *testing.T) {
	svc, mgr, _, _ := newExportTestService(t)
	if _, err := svc.StartExport(testExportDest, ""); err != nil {
		t.Fatalf("StartExport: %v", err)
	}
	rec := postChunk(mgr, "deadbeef/chunk", "0", []byte("data"))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown session: status = %d, want %d", rec.Code, http.StatusNotFound)
	}
}

// TestExportServiceStartWithNilManagerReturnsUnavailable pins that StartExport
// with no manager returns errExportUnavailable (and an empty id), so the
// frontend binding reports the sink as unavailable rather than starting a
// session. Must-fail: if the nil guard is removed, the call panics on s.mgr.Start;
// if it returns a different error or a non-empty id, the checks fail.
func TestExportServiceStartWithNilManagerReturnsUnavailable(t *testing.T) {
	svc := &ExportService{}
	id, err := svc.StartExport(testExportDest, "")
	if !errors.Is(err, errExportUnavailable) {
		t.Fatalf("StartExport with nil manager: err = %v, want errExportUnavailable", err)
	}
	if id != "" {
		t.Errorf("StartExport with nil manager: id = %q, want empty", id)
	}
}

// TestExportServiceFinishAndCancelWithNilManagerReturnUnavailable pins that
// FinishExport and CancelExport share the same nil-manager refusal as
// StartExport. Must-fail: removing either nil guard makes that call panic
// on the nil manager, and returning a different error fails the errors.Is check.
func TestExportServiceFinishAndCancelWithNilManagerReturnUnavailable(t *testing.T) {
	svc := &ExportService{}
	if _, err := svc.FinishExport("x", filepath.Join(t.TempDir(), "out.mp4")); !errors.Is(err, errExportUnavailable) {
		t.Errorf("FinishExport with nil manager: err = %v, want errExportUnavailable", err)
	}
	if err := svc.CancelExport("x"); !errors.Is(err, errExportUnavailable) {
		t.Errorf("CancelExport with nil manager: err = %v, want errExportUnavailable", err)
	}
}

// testExportDest is a valid export destination for StartExport.
const testExportDest = "out.mp4"

// TestExportServiceStartRefusesNonMp4DestinationBeforeAnyTempFile: StartExport
// refuses a destination that does not end in .mp4 (.webm, no extension, a .webm
// hidden after .mp4) with ErrBadDestination, and creates no temp file, so the
// export directory is unchanged. A .mp4 start afterwards still works.
func TestExportServiceStartRefusesNonMp4DestinationBeforeAnyTempFile(t *testing.T) {
	svc, _, dir, _ := newExportTestService(t)
	before, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	for _, name := range []string{"clip.webm", "clip", "clip.mp4.webm", "clip.WEBM.txt"} {
		id, err := svc.StartExport(filepath.Join(t.TempDir(), name), "")
		if !errors.Is(err, exportsession.ErrBadDestination) {
			t.Errorf("StartExport(%s): err = %v, want ErrBadDestination", name, err)
		}
		if id != "" {
			t.Errorf("StartExport(%s): id = %q, want empty", name, id)
		}
	}
	after, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	if len(after) != len(before) {
		t.Errorf("refused starts left %d entries in the export dir, want %d", len(after), len(before))
	}
	id, err := svc.StartExport(filepath.Join(t.TempDir(), "clip.MP4"), "")
	if err != nil {
		t.Fatalf("StartExport(.MP4): %v", err)
	}
	if err := svc.CancelExport(id); err != nil {
		t.Fatalf("CancelExport: %v", err)
	}
}

// TestExportServiceFinishDoesNotRecheckDestination records a finding. The
// extension is checked when the session starts (StartExport), not when it
// finishes: FinishExport moves the file to any dest it is given, so a finish to
// out.txt on a session started for out.mp4 succeeds. The frontend passes the same
// destination to both calls, so this is not reachable from the app; it is a gap
// in the backend's contract. This test pins current behaviour so it fails loudly
// if Finish starts checking the destination (then flip it to a refusal).
func TestExportServiceFinishDoesNotRecheckDestination(t *testing.T) {
	svc, mgr, dir, _ := newExportTestService(t)
	id, err := svc.StartExport(testExportDest, "")
	if err != nil {
		t.Fatalf("StartExport: %v", err)
	}
	if rec := postChunk(mgr, id+"/chunk", "0", []byte("payload")); rec.Code != http.StatusNoContent {
		t.Fatalf("chunk: status = %d", rec.Code)
	}
	dest := filepath.Join(t.TempDir(), "out.txt")
	res, err := svc.FinishExport(id, dest)
	if err != nil {
		t.Fatalf("FinishExport to .txt: err = %v; current behaviour is to accept it (see finding)", err)
	}
	if res.Path != dest {
		t.Errorf("Result.Path = %q, want %q", res.Path, dest)
	}
	got, err := os.ReadFile(dest)
	if err != nil {
		t.Fatalf("read destination: %v", err)
	}
	if string(got) != "payload" {
		t.Errorf("destination = %q, want %q", got, "payload")
	}
	if parts, _ := filepath.Glob(filepath.Join(dir, "export-*.part")); len(parts) != 0 {
		t.Errorf("temp files after finish = %d, want 0", len(parts))
	}
}

// TestExportServiceFinishRefusesEmptyDestination pins that FinishExport with an
// empty destination is refused with exportsession.ErrNoDestination and the session
// stays live (the caller may still finish or cancel it). Must-fail: if the
// dest == "" check in Manager.Finish is removed, the empty path reaches os.Rename and
// the errors.Is check fails.
func TestExportServiceFinishRefusesEmptyDestination(t *testing.T) {
	svc, mgr, _, _ := newExportTestService(t)
	id, err := svc.StartExport(testExportDest, "")
	if err != nil {
		t.Fatalf("StartExport: %v", err)
	}
	if _, err := svc.FinishExport(id, ""); !errors.Is(err, exportsession.ErrNoDestination) {
		t.Fatalf("FinishExport empty dest: err = %v, want ErrNoDestination", err)
	}
	if rec := postChunk(mgr, id+"/chunk", "0", []byte("still live")); rec.Code != http.StatusNoContent {
		t.Errorf("session after refused finish: chunk status = %d, want %d", rec.Code, http.StatusNoContent)
	}
}

// TestExportServiceCancelIsIdempotent pins that a second CancelExport on the same
// session returns nil, not an error, and that the temp file is gone after the
// first cancel. Must-fail: if Manager.Cancel reports ErrClosed for a terminal
// session (or terminateLocked stops being a no-op on a second call), the second
// err check fails; if the temp file is not removed, the glob check fails.
func TestExportServiceCancelIsIdempotent(t *testing.T) {
	svc, _, dir, _ := newExportTestService(t)
	id, err := svc.StartExport(testExportDest, "")
	if err != nil {
		t.Fatalf("StartExport: %v", err)
	}
	if err := svc.CancelExport(id); err != nil {
		t.Fatalf("first CancelExport: %v", err)
	}
	if err := svc.CancelExport(id); err != nil {
		t.Errorf("second CancelExport: err = %v, want nil (cancel is idempotent)", err)
	}
	if parts, _ := filepath.Glob(filepath.Join(dir, "export-*.part")); len(parts) != 0 {
		t.Errorf("temp files after cancel = %d, want 0", len(parts))
	}
}

// Sweep removes stale temp files, so it runs once at start-up and nowhere else.
// A second call site could sweep a live session's temp file mid-export.
func TestExportSweepIsOnlyCalledAtStartup(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatalf("glob: %v", err)
	}
	var sites []string
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatalf("read %s: %v", f, err)
		}
		if strings.Contains(string(src), ".Sweep(") {
			sites = append(sites, f)
		}
	}
	if len(sites) != 1 || sites[0] != "main.go" {
		t.Fatalf("Sweep call sites = %v, want only main.go (start-up)", sites)
	}
}
