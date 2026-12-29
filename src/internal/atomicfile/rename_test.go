package atomicfile

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestRenameReplacesAnExistingFile(t *testing.T) {
	dir := t.TempDir()
	dst := filepath.Join(dir, "target.bin")
	tmp := filepath.Join(dir, "target.bin.tmp")
	if err := os.WriteFile(dst, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tmp, []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Rename(tmp, dst); err != nil {
		t.Fatalf("Rename: %v", err)
	}
	got, err := os.ReadFile(dst)
	if err != nil || string(got) != "new" {
		t.Fatalf("target = %q, %v; want new", got, err)
	}
	if _, err := os.Stat(tmp); !os.IsNotExist(err) {
		t.Errorf("temp file still present after the rename (stat err = %v)", err)
	}
}

// TestRenameWaitsOutABriefHolder holds the target open for a moment, the way a
// reader or a virus scanner does. On Windows the rename must wait for the
// holder and then succeed; elsewhere it succeeds at once.
func TestRenameWaitsOutABriefHolder(t *testing.T) {
	dir := t.TempDir()
	dst := filepath.Join(dir, "held.bin")
	tmp := filepath.Join(dir, "held.bin.tmp")
	if err := os.WriteFile(dst, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tmp, []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	holder, err := os.Open(dst)
	if err != nil {
		t.Fatal(err)
	}
	released := make(chan struct{})
	go func() {
		time.Sleep(50 * time.Millisecond)
		_ = holder.Close()
		close(released)
	}()
	err = Rename(tmp, dst)
	<-released
	if err != nil {
		t.Fatalf("Rename over a briefly held target: %v", err)
	}
	got, _ := os.ReadFile(dst)
	if string(got) != "new" {
		t.Fatalf("target = %q, want new", got)
	}
}

// TestRenameFailureKeepsTheOldFile holds the target open longer than the retry
// window. Windows must give up with an error and leave the old contents; the
// rename is Windows-only in effect, so elsewhere the test has nothing to hold.
func TestRenameFailureKeepsTheOldFile(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("a rename over an open file fails only on Windows")
	}
	dir := t.TempDir()
	dst := filepath.Join(dir, "kept.bin")
	tmp := filepath.Join(dir, "kept.bin.tmp")
	if err := os.WriteFile(dst, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tmp, []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	holder, err := os.Open(dst)
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Close()
	if err := Rename(tmp, dst); err == nil {
		t.Fatal("Rename over a file held open for the whole retry window succeeded")
	}
	got, _ := os.ReadFile(dst)
	if string(got) != "old" {
		t.Errorf("target = %q after a failed rename, want the old contents", got)
	}
}
