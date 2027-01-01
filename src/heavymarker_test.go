package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/budget"
	"github.com/ChristianWSmith/spectra/internal/budget/budgettest"
)

// heavyTestBudget is a budget with the memory gate off, wired to a keeper
// in dir, the way main wires it.
func heavyTestBudget(t *testing.T, dir string) (*budget.Budget, *heavyMarkerKeeper) {
	t.Helper()
	// A measured map-drawing peak: two renders may run at once (an unmeasured render runs alone first).
	b := budgettest.Machine(8, budgettest.Generous, map[string]int64{budget.KindMapDrawing: 1 << 30})
	b.SetHeadroom(0)
	k := &heavyMarkerKeeper{path: heavyMarkerPath(dir), self: os.Getpid()}
	b.SetHeavyNotify(k.update)
	return b, k
}

func readMarkerJobs(t *testing.T, dir string) ([]string, bool) {
	t.Helper()
	m, present, err := readHeavyMarkerFile(heavyMarkerPath(dir))
	if err != nil {
		t.Fatalf("read marker: %v", err)
	}
	return m.Jobs, present
}

func TestMarkerAppearsChangesAndDisappears(t *testing.T) {
	dir := t.TempDir()
	b, k := heavyTestBudget(t, dir)

	a := heavyNamed(b, "map-drawing", "de_dust2")
	if jobs, ok := readMarkerJobs(t, dir); !ok || !reflect.DeepEqual(jobs, []string{"de_dust2"}) {
		t.Fatalf("after first job: present=%v jobs=%v", ok, jobs)
	}
	c := heavyNamed(b, "map-drawing", "de_nuke")
	if jobs, _ := readMarkerJobs(t, dir); !reflect.DeepEqual(jobs, []string{"de_dust2", "de_nuke"}) {
		t.Fatalf("after second job: jobs=%v", jobs)
	}
	a.Release()
	if jobs, _ := readMarkerJobs(t, dir); !reflect.DeepEqual(jobs, []string{"de_nuke"}) {
		t.Fatalf("after first ends: jobs=%v", jobs)
	}
	c.Release()
	if _, ok := readMarkerJobs(t, dir); ok {
		t.Fatal("marker still there after the last job ended")
	}
	k.clear() // a normal quit with nothing running is a no-op
}

func TestMarkerRemovedOnPanicAndFailure(t *testing.T) {
	dir := t.TempDir()
	b, _ := heavyTestBudget(t, dir)
	func() {
		defer func() { _ = recover() }()
		h := heavyNamed(b, "map-drawing", "de_mirage")
		defer h.Release()
		panic("boom")
	}()
	if _, ok := readMarkerJobs(t, dir); ok {
		t.Fatal("marker left behind by a panicking job")
	}
	h := heavyNamed(b, "map-drawing", "de_inferno")
	h.Release() // a failed job ends the same way
	if _, ok := readMarkerJobs(t, dir); ok {
		t.Fatal("marker left behind by a failed job")
	}
}

func TestMarkerNormalQuitInTheMiddle(t *testing.T) {
	dir := t.TempDir()
	b, k := heavyTestBudget(t, dir)
	h := heavyNamed(b, "map-drawing", "de_cache")
	_ = heavyNamed(b, "map-drawing", "de_train")
	if _, ok := readMarkerJobs(t, dir); !ok {
		t.Fatal("no marker while a job runs")
	}
	k.clear() // the quit path, the job still holds its token
	if _, ok := readMarkerJobs(t, dir); ok {
		t.Fatal("a normal quit left the marker")
	}
	h.Release() // the other job still runs: the change must not bring the marker back
	if _, ok := readMarkerJobs(t, dir); ok {
		t.Fatal("a job's end after the quit wrote the marker again")
	}
}

func TestMarkerManyJobsUnderRace(t *testing.T) {
	dir := t.TempDir()
	b, _ := heavyTestBudget(t, dir)
	var wg sync.WaitGroup
	for i := 0; i < 60; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			h := heavyNamed(b, "map-drawing", fmt.Sprintf("de_map%02d", i))
			defer h.Release()
		}(i)
	}
	wg.Wait()
	if _, ok := readMarkerJobs(t, dir); ok {
		t.Fatal("marker left behind after many jobs")
	}
}

func TestMarkerUnwritableFolderNeverDisturbsJob(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "no", "such", "folder")
	b := budgettest.New(2)
	b.SetHeadroom(0)
	k := &heavyMarkerKeeper{path: heavyMarkerPath(missing), self: os.Getpid()}
	b.SetHeavyNotify(k.update)
	h := heavyNamed(b, "map-drawing", "de_ancient")
	if h == nil {
		t.Fatal("the job was not granted")
	}
	h.Release()
	k.clear()
}

func TestTakeMarkerBrokenOrEmptyStillNotices(t *testing.T) {
	for name, content := range map[string]string{"empty": "", "broken": "{not json"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			path := heavyMarkerPath(dir)
			if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
			c, err := takeHeavyCrashMarker(path, 1, nil)
			if err != nil {
				t.Fatalf("empty marker: %v", err)
			}
			if !c.Crashed || len(c.Jobs) != 0 {
				t.Fatalf("crash = %+v, want crashed with no names", c)
			}
			if _, ok := readMarkerJobs2(path); ok {
				t.Fatal("the marker was not deleted")
			}
		})
	}
}

// readMarkerJobs2 reports whether the marker file exists (a parse error still
// counts as there).
func readMarkerJobs2(path string) (heavyMarker, bool) {
	m, present, _ := readHeavyMarkerFile(path)
	return m, present
}

func TestTakeMarkerNoticesOnceAndNamesMaps(t *testing.T) {
	dir := t.TempDir()
	path := heavyMarkerPath(dir)
	if err := writeHeavyMarkerFile(path, heavyMarker{PID: 999999, Jobs: []string{"de_dust2", "de_nuke"}}); err != nil {
		t.Fatal(err)
	}
	n := &crashNoticeState{}
	if err := checkHeavyCrash(dir, n); err != nil {
		t.Fatal(err)
	}
	got := (&AppService{crash: n}).CrashNotice()
	if !got.Show || !reflect.DeepEqual(got.Jobs, []string{"de_dust2", "de_nuke"}) {
		t.Fatalf("notice = %+v", got)
	}
	// The second start finds no marker: no notice.
	n2 := &crashNoticeState{}
	if err := checkHeavyCrash(dir, n2); err != nil {
		t.Fatal(err)
	}
	if (&AppService{crash: n2}).CrashNotice().Show {
		t.Fatal("the notice came twice")
	}
	// Closing it keeps it closed for this run.
	(&AppService{crash: n}).DismissCrashNotice()
	if (&AppService{crash: n}).CrashNotice().Show {
		t.Fatal("a closed notice came back")
	}
}

func TestTakeMarkerLeavesLiveOtherInstanceAlone(t *testing.T) {
	dir := t.TempDir()
	path := heavyMarkerPath(dir)
	if err := writeHeavyMarkerFile(path, heavyMarker{PID: 4242, Jobs: []string{"de_dust2"}}); err != nil {
		t.Fatal(err)
	}
	c, err := takeHeavyCrashMarker(path, 1, func(pid int) bool { return pid == 4242 })
	if err != nil || c.Crashed {
		t.Fatalf("second instance: crash=%+v err=%v, want nothing", c, err)
	}
	if _, ok := readMarkerJobs2(path); !ok {
		t.Fatal("the other instance's marker was taken")
	}
	// The same pid, gone now: a crash.
	c, _ = takeHeavyCrashMarker(path, 1, func(int) bool { return false })
	if !c.Crashed {
		t.Fatal("a dead writer's marker was not a crash")
	}
}

func TestSpectraProcessAliveSelf(t *testing.T) {
	if !spectraProcessAlive(os.Getpid()) {
		t.Fatal("this process is not seen as a running Spectra")
	}
	if spectraProcessAlive(0x7ffffff0) {
		t.Fatal("a pid that does not exist is alive")
	}
}

// The child helper: when the env var names a folder, it is a fake app
// session that runs one heavy job and waits to be killed.
func TestHeavyMarkerChildHelper(t *testing.T) {
	dir := os.Getenv("SPECTRA_HEAVY_CHILD_DIR")
	if dir == "" {
		t.Skip("helper only")
	}
	b, _ := heavyTestBudget(t, dir)
	h := heavyNamed(b, "map-drawing", "de_ancient")
	defer h.Release()
	time.Sleep(time.Hour)
}

// TestHeavyMarkerSurvivesSIGKILL is the real end-to-end check: a child process
// (this test binary) holds a heavy job and writes the marker; the test ends it
// with SIGKILL, and the next start sees the marker and notices once.
func TestHeavyMarkerSurvivesSIGKILL(t *testing.T) {
	if testing.Short() {
		t.Skip("spawns a child process")
	}
	dir := t.TempDir()
	cmd := exec.Command(os.Args[0], "-test.run=^TestHeavyMarkerChildHelper$")
	cmd.Env = append(os.Environ(), "SPECTRA_HEAVY_CHILD_DIR="+dir)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	waited := false
	defer func() {
		if !waited {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	}()

	deadline := time.Now().Add(20 * time.Second)
	for {
		if _, ok := readMarkerJobs2(heavyMarkerPath(dir)); ok {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the child never wrote the marker")
		}
		time.Sleep(20 * time.Millisecond)
	}
	// A second instance while the child lives: nothing is taken.
	if c, _ := takeHeavyCrashMarker(heavyMarkerPath(dir), os.Getpid(), spectraProcessAlive); c.Crashed {
		t.Fatal("a live child was taken for a crash")
	}
	if err := cmd.Process.Kill(); err != nil { // SIGKILL on Linux
		t.Fatal(err)
	}
	_ = cmd.Wait()
	waited = true

	n := &crashNoticeState{}
	if err := checkHeavyCrash(dir, n); err != nil {
		t.Fatal(err)
	}
	got := (&AppService{crash: n}).CrashNotice()
	if !got.Show || !reflect.DeepEqual(got.Jobs, []string{"de_ancient"}) {
		t.Fatalf("after SIGKILL the notice is %+v", got)
	}
	if _, ok := readMarkerJobs2(heavyMarkerPath(dir)); ok {
		t.Fatal("the marker was not deleted at the start")
	}
}

// heavyNamed is the named acquire a test waits for without a cancel: a nil done never fires.
func heavyNamed(b *budget.Budget, kind, name string) *budget.Job {
	h, _ := b.Acquire(nil, kind, name)
	return h
}
