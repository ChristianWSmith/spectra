package capture

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/annotation"
)

// fakeSource is a capture source with no device: the test drives its sink by hand.
type fakeSource struct {
	sink    func([]int16)
	lost    func(error)
	devices []Device
	err     error
	opened  string
	closed  int
}

func (f *fakeSource) Devices() ([]Device, error) { return f.devices, nil }

func (f *fakeSource) Start(id string, sink func([]int16), lost func(error)) (Stream, error) {
	if f.err != nil {
		return nil, f.err
	}
	f.opened = id
	f.sink = sink
	f.lost = lost
	return &fakeStream{f: f}, nil
}

type fakeStream struct{ f *fakeSource }

func (s *fakeStream) Close() error {
	s.f.closed++
	return nil
}

func TestRecordingIsAWholeWAVFile(t *testing.T) {
	dir := t.TempDir()
	src := &fakeSource{}
	r := NewRecorder(src)
	if err := r.Start(dir, "mic"); err != nil {
		t.Fatalf("start: %v", err)
	}
	if src.opened != "mic" {
		t.Errorf("opened %q, want mic", src.opened)
	}
	src.sink([]int16{1000, -1000, 2000, -2000})
	src.sink([]int16{500})
	if lvl := r.Status().Level; lvl <= 0 {
		t.Errorf("level after a block = %v, want > 0", lvl)
	}
	path, n, err := r.Stop()
	if err != nil {
		t.Fatalf("stop: %v", err)
	}
	if n != 5 {
		t.Errorf("samples = %d, want 5", n)
	}
	if src.closed != 1 {
		t.Errorf("device closed %d times, want 1", src.closed)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	st, _ := f.Stat()
	got, err := annotation.ReadWAVHead(f, st.Size())
	if err != nil {
		t.Fatalf("header: %v", err)
	}
	if got != 5 {
		t.Errorf("header samples = %d, want 5", got)
	}
	if filepath.Ext(path) != ".wav" {
		t.Errorf("path %q is not a .wav file", path)
	}
}

func TestOneRecordingAtATime(t *testing.T) {
	dir := t.TempDir()
	r := NewRecorder(&fakeSource{})
	if err := r.Start(dir, ""); err != nil {
		t.Fatal(err)
	}
	if err := r.Start(dir, ""); !errors.Is(err, ErrBusy) {
		t.Errorf("second start = %v, want ErrBusy", err)
	}
	r.Discard()
	if r.Status().Recording {
		t.Error("still recording after discard")
	}
}

func TestDiscardRemovesTheFile(t *testing.T) {
	dir := t.TempDir()
	src := &fakeSource{}
	r := NewRecorder(src)
	if err := r.Start(dir, ""); err != nil {
		t.Fatal(err)
	}
	src.sink([]int16{1, 2, 3})
	r.Discard()
	entries, _ := os.ReadDir(dir)
	if len(entries) != 0 {
		t.Errorf("%d files left after discard", len(entries))
	}
	if src.closed != 1 {
		t.Errorf("device closed %d times, want 1", src.closed)
	}
}

func TestStopWithoutRecording(t *testing.T) {
	r := NewRecorder(&fakeSource{})
	if _, _, err := r.Stop(); !errors.Is(err, ErrNotRecording) {
		t.Errorf("stop = %v, want ErrNotRecording", err)
	}
}

func TestStartFailureLeavesNoFile(t *testing.T) {
	dir := t.TempDir()
	r := NewRecorder(&fakeSource{err: ErrDeviceNotFound})
	if err := r.Start(dir, "gone"); !errors.Is(err, ErrDeviceNotFound) {
		t.Fatalf("start = %v, want ErrDeviceNotFound", err)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 0 {
		t.Errorf("%d files left after a failed start", len(entries))
	}
}

// TestDeviceLossKeepsTheTake: when the device goes away mid-take the device is released at once,
// the status says so, and Stop completes the file with what was captured before the loss.
func TestDeviceLossKeepsTheTake(t *testing.T) {
	dir := t.TempDir()
	src := &fakeSource{}
	r := NewRecorder(src)
	if err := r.Start(dir, ""); err != nil {
		t.Fatal(err)
	}
	src.sink([]int16{1000, 2000, 3000})
	src.lost(ErrDeviceLost)
	if src.closed != 1 {
		t.Errorf("device closed %d times at loss, want 1", src.closed)
	}
	st := r.Status()
	if !st.Recording || !errors.Is(st.Err, ErrDeviceLost) {
		t.Fatalf("status after loss = %+v, want recording with ErrDeviceLost", st)
	}
	src.sink([]int16{9, 9})
	path, n, err := r.Stop()
	if !errors.Is(err, ErrDeviceLost) {
		t.Fatalf("stop after loss = %v, want ErrDeviceLost", err)
	}
	if n != 3 {
		t.Errorf("samples kept = %d, want the 3 before the loss", n)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("the take was not kept: %v", err)
	}
	defer func() { _ = f.Close() }()
	st2, _ := f.Stat()
	if got, err := annotation.ReadWAVHead(f, st2.Size()); err != nil || got != 3 {
		t.Errorf("kept file = %d samples, %v; want a valid 3-sample WAV", got, err)
	}
	if src.closed != 1 {
		t.Errorf("device closed %d times in all, want 1", src.closed)
	}
}
