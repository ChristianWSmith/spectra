package datalock

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestHolderProcess is the child: it takes the lock in the folder named by
// DATALOCK_HOLD, prints "held", and sleeps until it is killed.
func TestHolderProcess(t *testing.T) {
	dir := os.Getenv("DATALOCK_HOLD")
	if dir == "" {
		t.Skip("child helper")
	}
	if err := Acquire(dir); err != nil {
		t.Fatalf("child: %v", err)
	}
	if _, err := os.Stdout.WriteString("held\n"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Hour)
}

// releaseHeld closes the locks this test process took with Acquire, at the
// end of the test. A held lock keeps its file open, and Windows will not
// remove the temp dir while it is.
func releaseHeld(t *testing.T) {
	t.Cleanup(func() {
		for _, f := range held {
			_ = f.Close()
		}
		held = nil
	})
}

func startHolder(t *testing.T, dir string) *exec.Cmd {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestHolderProcess$")
	cmd.Env = append(os.Environ(), "DATALOCK_HOLD="+dir)
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 64)
	n, _ := out.Read(buf)
	if !strings.Contains(string(buf[:n]), "held") {
		_ = cmd.Process.Kill()
		t.Fatalf("child did not take the lock: %q", buf[:n])
	}
	return cmd
}

func TestSecondHolderRefusedThenFreedByKill(t *testing.T) {
	dir := t.TempDir()
	releaseHeld(t)
	child := startHolder(t, dir)
	if err := Acquire(dir); !errors.Is(err, ErrHeld) {
		_ = child.Process.Kill()
		_ = child.Wait()
		t.Fatalf("second holder: want ErrHeld, got %v", err)
	}
	_ = child.Process.Kill()
	_ = child.Wait()
	if err := Acquire(dir); err != nil {
		t.Fatalf("after the holder died: %v", err)
	}
}

func TestDifferentFoldersAreIndependent(t *testing.T) {
	first, second := t.TempDir(), t.TempDir()
	// Registered after the temp dirs, so it runs before they are removed.
	releaseHeld(t)
	if err := Acquire(first); err != nil {
		t.Fatal(err)
	}
	if err := Acquire(second); err != nil {
		t.Fatalf("second folder refused: %v", err)
	}
}

// The file outlives its holder: deleting it would let two processes hold two files of one name.
func TestLockFileIsKeptNotDeleted(t *testing.T) {
	dir := t.TempDir()
	child := startHolder(t, dir)
	_ = child.Process.Kill()
	_ = child.Wait()
	if _, err := os.Stat(filepath.Join(dir, FileName)); err != nil {
		t.Fatalf("lock file gone: %v", err)
	}
}
