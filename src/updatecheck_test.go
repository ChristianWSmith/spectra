package main

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"sync"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/updater"

	"github.com/ChristianWSmith/spectra/internal/extract"
)

// goModDemoinfocsPin reads the demoinfocs require line from go.mod (the
// test runs in src/, the module root).
func goModDemoinfocsPin(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile("go.mod")
	if err != nil {
		t.Fatalf("read go.mod: %v", err)
	}
	m := regexp.MustCompile(`(?m)^\s*github\.com/markus-wa/demoinfocs-golang/v6 (v\S+)`).FindSubmatch(data)
	if m == nil {
		t.Fatal("go.mod has no demoinfocs-golang/v6 require line")
	}
	return string(m[1])
}

// The runtime version and the go.mod pin must be the same version.
func TestDemoinfocsPinMatchesGoMod(t *testing.T) {
	if pin := goModDemoinfocsPin(t); extract.DemoinfocsVersion != pin {
		t.Fatalf("extract.DemoinfocsVersion = %q, go.mod pins %q", extract.DemoinfocsVersion, pin)
	}
	if want := "demoinfocs/v6@" + extract.DemoinfocsVersion; extract.ParserVersion != want {
		t.Fatalf("ParserVersion = %q, want %q", extract.ParserVersion, want)
	}
}

func TestUpdateCompareSemVerPrereleaseOrdering(t *testing.T) {
	ordered := []string{"v6.0.0-alpha", "v6.0.0-rc.1", "v6.0.0-rc.2", "v6.0.0-rc.10", "v6.0.0", "v6.0.1", "v6.1.0-rc.1", "v6.1.0"}
	for i := 0; i+1 < len(ordered); i++ {
		a, _ := parseSemVer(ordered[i])
		b, _ := parseSemVer(ordered[i+1])
		if got := compareSemVer(a, b); got != -1 {
			t.Errorf("compare(%s, %s) = %d, want -1", ordered[i], ordered[i+1], got)
		}
		if got := compareSemVer(b, a); got != 1 {
			t.Errorf("compare(%s, %s) = %d, want 1", ordered[i+1], ordered[i], got)
		}
	}
	a, _ := parseSemVer("v6.0.0-rc.2+incompatible")
	b, _ := parseSemVer("v6.0.0-rc.2")
	if compareSemVer(a, b) != 0 {
		t.Error("build metadata must not change precedence")
	}
	for _, bad := range []string{"6.0.0", "v6.0", "v6.0.0-", "v6.00.0", "v6.0.0-rc..1"} {
		if _, ok := parseSemVer(bad); ok {
			t.Errorf("parseSemVer(%q) accepted an invalid version", bad)
		}
	}
}

// The newest prerelease counts: @latest would skip rc versions.
func TestUpdateLatestVersionIncludesPrereleases(t *testing.T) {
	list := []string{"v5.9.9", "v6.0.0-rc.1", "v6.0.0-rc.3", "v6.0.0-rc.2", "bogus", "v7.0.0"}
	got, ok := latestVersion(list, "v6.0.0-rc.2")
	if !ok || got != "v6.0.0-rc.3" {
		t.Fatalf("latestVersion = %q, %v; want v6.0.0-rc.3", got, ok)
	}
	if _, ok := latestVersion([]string{"v5.0.0"}, "v6.0.0-rc.2"); ok {
		t.Fatal("a list with no v6 versions must report none")
	}
}

// A manual check reports a newer rc as a notice; it never installs anything.
func TestUpdateManualCheckNoticesNewerParser(t *testing.T) {
	b := &fakeUpdateBackend{}
	f, rec := newTestUpdateFlow("1.0.0", b)
	pl := &fakeParserLister{versions: []string{"v6.0.0-rc.2", "v6.0.0-rc.3"}}
	f.parserLister = pl.list
	f.checkNow()
	st, _ := rec.last()
	if st.Phase != updatePhaseUpToDate {
		t.Fatalf("phase = %q, want upToDate", st.Phase)
	}
	if st.Parser == nil || !st.Parser.Outdated || st.Parser.Latest != "v6.0.0-rc.3" || st.Parser.Pinned != extract.DemoinfocsVersion {
		t.Fatalf("parser notice = %+v, want outdated with latest v6.0.0-rc.3", st.Parser)
	}
	if pl.callCount() != 1 {
		t.Fatalf("lookups = %d, want 1", pl.callCount())
	}
}

func TestUpdateManualCheckParserCurrentOrFailed(t *testing.T) {
	b := &fakeUpdateBackend{rel: &updater.Release{Version: "1.1.0"}}
	f, rec := newTestUpdateFlow("1.0.0", b)
	pl := &fakeParserLister{err: errors.New("offline")}
	f.parserLister = pl.list
	f.checkNow()
	st, _ := rec.last()
	if st.Phase != updatePhaseAvailable || st.Version != "1.1.0" {
		t.Fatalf("phase = %q %q, want the Spectra release still offered", st.Phase, st.Version)
	}
	if st.Parser == nil || st.Parser.Outdated || st.Parser.Error == "" {
		t.Fatalf("parser notice = %+v, want a failed lookup with no outdated flag", st.Parser)
	}
	if b.checkCount() != 1 || len(b.skipped) != 1 {
		t.Fatalf("Spectra check calls = %d, skips = %q", b.checkCount(), b.skipped)
	}
}

// The launch check never looks up the parser, and a dev build does neither.
func TestUpdateParserLookupOnlyOnManualCheck(t *testing.T) {
	b := &fakeUpdateBackend{}
	pl := &fakeParserLister{versions: []string{"v6.9.0"}}
	f, _ := newTestUpdateFlow("1.0.0", b)
	f.parserLister = pl.list
	f.launchCheck()
	if pl.callCount() != 0 {
		t.Fatalf("launch check looked up the parser %d time(s), want 0", pl.callCount())
	}
	d, _ := newTestUpdateFlow("dev", b)
	d.parserLister = pl.list
	d.checkNow()
	if pl.callCount() != 0 {
		t.Fatalf("dev build looked up the parser %d time(s), want 0", pl.callCount())
	}
}

// The proxy lister requests /<module>/@v/list and parses one version per line.
func TestUpdateProxyListerReadsVersionList(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/example.com/m/v6/@v/list" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte("v6.0.0-rc.1\nv6.0.0-rc.2\n"))
	}))
	defer srv.Close()
	got, err := newProxyLister(srv.URL).list(context.Background(), "example.com/m/v6")
	if err != nil || len(got) != 2 || got[1] != "v6.0.0-rc.2" {
		t.Fatalf("list = %q, %v", got, err)
	}
	if _, err := newProxyLister(srv.URL).list(context.Background(), "missing"); err == nil {
		t.Fatal("a non-200 proxy answer must be an error")
	}
}

// fakeUpdateBackend scripts the framework updater for the flow tests.
type fakeUpdateBackend struct {
	mu        sync.Mutex
	rel       *updater.Release
	checkErr  error
	block     chan struct{} // when non-nil, Check waits for it to close
	checks    int
	skipped   []string
	installFn func(ctx context.Context) error
	// staged is what DownloadedPath reports; restartFn replaces Restart.
	staged    string
	restartFn func(ctx context.Context) error
}

func (b *fakeUpdateBackend) Check(ctx context.Context) (*updater.Release, error) {
	b.mu.Lock()
	b.checks++
	block := b.block
	rel, err := b.rel, b.checkErr
	b.mu.Unlock()
	if block != nil {
		<-block
	}
	return rel, err
}

func (b *fakeUpdateBackend) DownloadAndInstall(ctx context.Context) error {
	if b.installFn != nil {
		return b.installFn(ctx)
	}
	return nil
}

func (b *fakeUpdateBackend) Restart(ctx context.Context) error {
	if b.restartFn != nil {
		return b.restartFn(ctx)
	}
	return nil
}

func (b *fakeUpdateBackend) DownloadedPath() string { return b.staged }

func (b *fakeUpdateBackend) SkipVersion(v string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.skipped = append(b.skipped, v)
}

func (b *fakeUpdateBackend) checkCount() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.checks
}

// updateRecorder keeps every published UpdateState in order.
type updateRecorder struct {
	mu     sync.Mutex
	states []UpdateState
}

func (r *updateRecorder) emit(name string, data any) {
	if name != updateStateEvent {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.states = append(r.states, data.(UpdateState))
}

func (r *updateRecorder) last() (UpdateState, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.states) == 0 {
		return UpdateState{}, false
	}
	return r.states[len(r.states)-1], true
}

func (r *updateRecorder) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.states)
}

// fakeParserLister stands in for the Go module proxy: it returns versions,
// or err, and counts the lookups.
type fakeParserLister struct {
	mu       sync.Mutex
	versions []string
	err      error
	calls    int
}

func (l *fakeParserLister) list(context.Context, string) ([]string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.calls++
	return l.versions, l.err
}

func (l *fakeParserLister) callCount() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.calls
}

// newTestUpdateFlow wires the flow to fakes. The default parser lister lists
// only the bundled pin, so a manual check reports no notice.
func newTestUpdateFlow(current string, b *fakeUpdateBackend) (*updateFlow, *updateRecorder) {
	rec := &updateRecorder{}
	pl := &fakeParserLister{versions: []string{extract.DemoinfocsVersion}}
	return &updateFlow{backend: b, emit: rec.emit, current: current, parserLister: pl.list}, rec
}

func waitUpdate(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(time.Millisecond)
	}
}

// A dev build must never reach the framework's Check: "dev" compares older
// than every release, so the manual check would offer and install the latest.
func TestUpdateCheckNowDevBuildSkipsNetwork(t *testing.T) {
	b := &fakeUpdateBackend{rel: &updater.Release{Version: "9.9.9"}}
	f, rec := newTestUpdateFlow("dev", b)
	f.checkNow()
	if b.checkCount() != 0 {
		t.Fatalf("dev build called Check %d time(s), want 0", b.checkCount())
	}
	if st, _ := rec.last(); st.Phase != updatePhaseDev {
		t.Fatalf("phase = %q, want %q", st.Phase, updatePhaseDev)
	}
}

// The launch check is silent when the build is current or the check fails.
func TestUpdateLaunchCheckSilentUnlessReleaseFound(t *testing.T) {
	b := &fakeUpdateBackend{}
	f, rec := newTestUpdateFlow("1.0.0", b)
	f.launchCheck()
	if b.checkCount() != 1 || rec.count() != 0 {
		t.Fatalf("up to date: checks=%d emits=%d, want 1 and 0", b.checkCount(), rec.count())
	}

	b.checkErr = errors.New("offline")
	f.launchCheck()
	if rec.count() != 0 {
		t.Fatalf("failed launch check emitted %d state(s), want 0", rec.count())
	}
}

func TestUpdateLaunchCheckReportsFoundRelease(t *testing.T) {
	b := &fakeUpdateBackend{rel: &updater.Release{Version: "1.1.0", Notes: "Fixes"}}
	f, rec := newTestUpdateFlow("1.0.0", b)
	f.launchCheck()
	st, ok := rec.last()
	if !ok || st.Phase != updatePhaseAvailable || st.Version != "1.1.0" || st.Notes != "Fixes" || st.Current != "1.0.0" {
		t.Fatalf("launch state = %+v, want available 1.1.0", st)
	}
}

// A manual check lifts the framework's skip, so a version the user skipped
// is offered again.
func TestUpdateManualCheckLiftsSkip(t *testing.T) {
	b := &fakeUpdateBackend{rel: &updater.Release{Version: "1.1.0"}}
	f, rec := newTestUpdateFlow("1.0.0", b)
	f.checkNow()
	if len(b.skipped) != 1 || b.skipped[0] != "" {
		t.Fatalf("SkipVersion calls = %q, want one clear", b.skipped)
	}
	if st, _ := rec.last(); st.Phase != updatePhaseAvailable {
		t.Fatalf("phase = %q, want available", st.Phase)
	}
}

// Two checks never overlap: the second returns while the first is in flight.
func TestUpdateCheckDoesNotOverlap(t *testing.T) {
	b := &fakeUpdateBackend{block: make(chan struct{})}
	f, _ := newTestUpdateFlow("1.0.0", b)
	done := make(chan struct{})
	go func() {
		f.checkNow()
		close(done)
	}()
	waitUpdate(t, "first check to start", func() bool { return b.checkCount() == 1 })
	f.checkNow()
	if b.checkCount() != 1 {
		t.Fatalf("overlapping check reached the backend (checks=%d)", b.checkCount())
	}
	close(b.block)
	<-done
}

// Cancelling a download returns to available, with no error.
func TestUpdateInstallCancelIsNotAnError(t *testing.T) {
	b := &fakeUpdateBackend{
		rel: &updater.Release{Version: "1.1.0"},
		installFn: func(ctx context.Context) error {
			<-ctx.Done()
			return ctx.Err()
		},
	}
	f, rec := newTestUpdateFlow("1.0.0", b)
	f.launchCheck()
	f.install()
	if st, _ := rec.last(); st.Phase != updatePhaseDownloading {
		t.Fatalf("after install phase = %q, want downloading", st.Phase)
	}
	f.cancelInstall()
	waitUpdate(t, "cancel to return to available", func() bool {
		st, _ := rec.last()
		return st.Phase == updatePhaseAvailable
	})
	if st, _ := rec.last(); st.Reason != "" || st.Version != "1.1.0" {
		t.Fatalf("after cancel state = %+v, want available 1.1.0 with no error", st)
	}
}

// A failed install keeps the release, so Install can retry it.
func TestUpdateInstallFailureCanRetry(t *testing.T) {
	calls := 0
	b := &fakeUpdateBackend{rel: &updater.Release{Version: "1.1.0"}}
	b.installFn = func(context.Context) error {
		calls++
		if calls == 1 {
			return io.ErrUnexpectedEOF
		}
		return nil
	}
	f, rec := newTestUpdateFlow("1.0.0", b)
	f.launchCheck()
	f.install()
	waitUpdate(t, "failed install", func() bool {
		st, _ := rec.last()
		return st.Phase == updatePhaseError
	})
	if st, _ := rec.last(); st.Reason != updateReasonDownload || st.Version != "1.1.0" {
		t.Fatalf("error state = %+v, want reason download with version 1.1.0 kept", st)
	}
	f.install()
	waitUpdate(t, "retry to finish", func() bool {
		st, _ := rec.last()
		return st.Phase == updatePhaseReady
	})
}
