package main

import (
	"bufio"
	"errors"
	"fmt"
	"github.com/ChristianWSmith/spectra/internal/budget/budgettest"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/datalock"
	"github.com/wailsapp/wails/v3/pkg/updater"
)

// The self-update hand-over, without a GUI. The test binary plays all three
// roles of an update, selected by environment variables:
//
//   - the old app (SPECTRA_HANDOVER_HOLD=<data dir>): takes the data-folder
//     lock, reports "held", keeps it for a while (a slow shutdown), exits;
//   - the helper (WAILS_UPDATER_HELPER=1, set by the framework's Restart):
//     updater.HandleHelperMode waits for the old process, replaces the
//     target file with the staged one and relaunches it;
//   - the new app (SPECTRA_HANDOVER_RUN=<data dir>, inherited by the
//     relaunch): must take the lock the old app released, and records that.
//
// TestMain runs HandleHelperMode first, as main does, so the helper role
// never reaches the tests. Runs on Linux and, through Wine, on Windows:
//   GOOS=windows go test -c -o spectra-handover.exe . && wine spectra-handover.exe -test.run TestUpdateHandover

const (
	envHandoverHold = "SPECTRA_HANDOVER_HOLD"
	envHandoverRun  = "SPECTRA_HANDOVER_RUN"
	handoverMarker  = "handover-started"
	handoverHeld    = "held"
	handoverHoldFor = 1500 * time.Millisecond
)

func TestMain(m *testing.M) {
	budgetFreeMemory = func() (int64, bool) { return budgettest.Generous, true }
	updater.HandleHelperMode()
	if dir := os.Getenv(envHandoverHold); dir != "" {
		os.Exit(handoverOldApp(dir))
	}
	if dir := os.Getenv(envHandoverRun); dir != "" {
		os.Exit(handoverNewApp(dir))
	}
	os.Exit(m.Run())
}

// handoverOldApp holds the data-folder lock for handoverHoldFor, then exits.
func handoverOldApp(dir string) int {
	if err := datalock.Acquire(dir); err != nil {
		fmt.Fprintln(os.Stderr, "old app: acquire:", err)
		return 3
	}
	fmt.Println(handoverHeld)
	time.Sleep(handoverHoldFor)
	return 0
}

// handoverNewApp must get the lock the old app gave up, then records it.
func handoverNewApp(dir string) int {
	if err := datalock.Acquire(dir); err != nil {
		fmt.Fprintln(os.Stderr, "new app: acquire:", err)
		return 4
	}
	mark := fmt.Sprintf("%d %d\n", os.Getpid(), time.Now().UnixNano())
	if err := os.WriteFile(filepath.Join(dir, handoverMarker), []byte(mark), 0o600); err != nil {
		fmt.Fprintln(os.Stderr, "new app: marker:", err)
		return 5
	}
	return 0
}

func copyExecutable(t *testing.T, src, dst string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		t.Fatal(err)
	}
	in, err := os.Open(src)
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(out, in); err != nil {
		t.Fatal(err)
	}
	if err := out.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestUpdateHandover(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	data := filepath.Join(root, "data")
	ext := filepath.Ext(self)
	target := filepath.Join(root, "app", "spectra"+ext)    // the installed binary
	staged := filepath.Join(root, "staged", "spectra"+ext) // the verified new one
	copyExecutable(t, self, target)
	copyExecutable(t, self, staged)

	// The old app takes the lock and holds it for a while.
	old := exec.Command(target)
	old.Env = append(os.Environ(), envHandoverHold+"="+data)
	stdout, err := old.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := old.Start(); err != nil {
		t.Fatal(err)
	}
	// Reap the old process as soon as it ends, as a shell or the desktop would:
	// an unreaped child is a zombie, and the helper would wait for it.
	oldDone := make(chan error, 1)
	go func() { oldDone <- old.Wait() }()
	line, err := bufio.NewReader(stdout).ReadString('\n')
	if err != nil || strings.TrimSpace(line) != handoverHeld {
		t.Fatalf("old app did not take the lock: %q, %v", line, err)
	}

	// While it is held, a second start is refused, as in the app's own check.
	if err := datalock.Acquire(data); !errors.Is(err, datalock.ErrHeld) {
		t.Fatalf("second start while the old app runs: got %v, want ErrHeld", err)
	}

	// The helper: the framework's restart starts the staged binary in helper mode.
	ready := filepath.Join(root, "helper.ready")
	helper := exec.Command(staged)
	helper.Env = append(os.Environ(),
		"WAILS_UPDATER_HELPER=1",
		"WAILS_UPDATER_HELPER_TARGET="+target,
		"WAILS_UPDATER_HELPER_NEW="+staged,
		"WAILS_UPDATER_HELPER_PID="+strconv.Itoa(old.Process.Pid),
		"WAILS_UPDATER_HELPER_LOG="+filepath.Join(root, "helper.log"),
		"WAILS_UPDATER_HELPER_READY="+ready,
		envHandoverRun+"="+data,
	)
	if err := helper.Start(); err != nil {
		t.Fatal(err)
	}
	helperDone := make(chan error, 1)
	go func() { helperDone <- helper.Wait() }()

	select {
	case err := <-oldDone:
		if err != nil {
			t.Fatalf("old app exit: %v", err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("old app did not exit")
	}
	select {
	case err := <-helperDone:
		if err != nil {
			t.Fatalf("helper: %v (log: %s)", err, readFileOr(filepath.Join(root, "helper.log")))
		}
	case <-time.After(60 * time.Second):
		t.Fatalf("helper did not finish (log: %s)", readFileOr(filepath.Join(root, "helper.log")))
	}

	// The relaunch is not waited for by the helper, so the new app's marker is
	// polled for. It took the lock and recorded it.
	var marker []byte
	deadline := time.Now().Add(20 * time.Second)
	for {
		marker, err = os.ReadFile(filepath.Join(data, handoverMarker))
		if err == nil || time.Now().After(deadline) {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if err != nil {
		t.Fatalf("new app did not start: %v (helper log: %s)", err, readFileOr(filepath.Join(root, "helper.log")))
	}
	if len(strings.Fields(string(marker))) != 2 {
		t.Fatalf("bad marker %q", marker)
	}
	// The new app exits after the marker; then the data folder is takeable
	// again. The check runs in a child: a lock taken in this process would
	// keep spectra.lock open, and Windows would refuse to clean up the folder.
	for {
		check := exec.Command(target)
		check.Env = append(os.Environ(), envHandoverRun+"="+data)
		err = check.Run()
		if err == nil || time.Now().After(deadline) {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if err != nil {
		t.Fatalf("lock after the hand-over: %v", err)
	}
}

func readFileOr(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return "(none)"
	}
	return string(b)
}
