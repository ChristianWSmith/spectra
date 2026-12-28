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
	if _, err := Acquire(dir); err != nil {
		t.Fatalf("child: %v", err)
	}
	if _, err := os.Stdout.WriteString("held\n"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Hour)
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
	child := startHolder(t, dir)
	if _, err := Acquire(dir); !errors.Is(err, ErrHeld) {
		_ = child.Process.Kill()
		_ = child.Wait()
		t.Fatalf("second holder: want ErrHeld, got %v", err)
	}
	_ = child.Process.Kill()
	_ = child.Wait()
	l, err := Acquire(dir)
	if err != nil {
		t.Fatalf("after the holder died: %v", err)
	}
	if err := l.Release(); err != nil {
		t.Fatal(err)
	}
}

func TestDifferentFoldersAreIndependent(t *testing.T) {
	a, err := Acquire(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	b, err := Acquire(t.TempDir())
	if err != nil {
		t.Fatalf("second folder refused: %v", err)
	}
	_ = a.Release()
	_ = b.Release()
}

func TestLockFileIsKeptNotDeleted(t *testing.T) {
	dir := t.TempDir()
	l, err := Acquire(dir)
	if err != nil {
		t.Fatal(err)
	}
	_ = l.Release()
	if _, err := os.Stat(filepath.Join(dir, FileName)); err != nil {
		t.Fatalf("lock file gone: %v", err)
	}
}
