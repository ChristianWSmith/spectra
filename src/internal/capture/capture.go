// Package capture records the owner's microphone for voice notes and the settings test. It is
// the one place that opens a capture device. The device is behind Source, so the recorder and its
// callers are tested with a fake source; the system source (capture_linux.go) is the PulseAudio
// protocol in pure Go, and the other platforms report ErrUnavailable (capture_other.go).
//
// Audio goes straight to a WAV file while it is recorded, so a note has no length limit and holds
// nothing in memory. The file is the canonical layout of internal/annotation (audio.go), 16 kHz
// mono signed 16-bit, and it is complete when Stop returns.
package capture

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ChristianWSmith/spectra/internal/annotation"
)

// ErrUnavailable is what every call reports where this build cannot capture audio.
var ErrUnavailable = errors.New("recording is not available")

// ErrBusy is refused when a recording starts while another is running.
var ErrBusy = errors.New("a recording is already running")

// ErrDeviceLost is what a recording reports once its device goes away mid-take. The take is kept:
// Stop completes the file with what was captured before the loss.
//
//nolint:staticcheck // ST1005: the sentence is shown to the user as written
var ErrDeviceLost = errors.New("Microphone disconnected. Press Stop to keep what was recorded.")

// ErrNotRecording is refused when a stop or discard finds no recording.
var ErrNotRecording = errors.New("no recording is running")

// Device is a capture device: its stable ID (what the preference stores) and its name.
type Device struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Stream is one open capture. Close ends it; the sink is not called after Close returns.
type Stream interface {
	Close() error
}

// Source opens capture devices. Devices lists them; Start opens deviceID ("" is the system default)
// and calls sink with each block of samples as it arrives. The sink must copy what it keeps. lost is
// called once, when the device goes away while the stream is open; the stream is then closed by the
// recorder, and nothing more is sunk.
type Source interface {
	Devices() ([]Device, error)
	Start(deviceID string, sink func([]int16), lost func(error)) (Stream, error)
}

// ErrDeviceNotFound is returned by Start when deviceID names no device.
var ErrDeviceNotFound = errors.New("the capture device is not connected")

// Status is what a running recording shows: its elapsed time and the level of its last block as
// 0..1 (RMS, so a steady voice reads mid-scale).
type Status struct {
	Recording bool
	Elapsed   time.Duration
	Level     float64
	Err       error
}

// Recorder runs one recording at a time from a Source into a WAV file.
type Recorder struct {
	src Source

	mu  sync.Mutex
	cur *session
}

// session is one running recording.
type session struct {
	stream    Stream
	closeOnce sync.Once
	file      *os.File
	path      string
	w         *bufio.Writer
	samples   int64
	started   time.Time
	level     atomic.Uint64 // float64 bits, the last block's level
	mu        sync.Mutex    // guards writes, the stop and the error
	err       error
	stopped   bool
}

// NewRecorder returns a recorder over src.
func NewRecorder(src Source) *Recorder {
	return &Recorder{src: src}
}

// Devices lists the source's capture devices.
func (r *Recorder) Devices() ([]Device, error) {
	return r.src.Devices()
}

// Start opens deviceID and begins recording into a new file in dir. The file is a WAV whose header
// is written when the recording stops.
func (r *Recorder) Start(dir, deviceID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.cur != nil {
		return ErrBusy
	}
	f, err := os.CreateTemp(dir, "voice-*.wav.part")
	if err != nil {
		return fmt.Errorf("couldn't start the recording: %w", err)
	}
	w := bufio.NewWriter(f)
	if _, err := w.Write(annotation.WAVHeader(0)); err != nil {
		_ = f.Close()
		_ = os.Remove(f.Name())
		return fmt.Errorf("couldn't start the recording: %w", err)
	}
	s := &session{file: f, path: f.Name(), w: w, started: time.Now()}
	stream, err := r.src.Start(deviceID, s.push, s.onLost)
	if err != nil {
		_ = f.Close()
		_ = os.Remove(f.Name())
		return err
	}
	s.mu.Lock()
	s.stream = stream
	s.mu.Unlock()
	r.cur = s
	return nil
}

// push takes one block of samples: it is written to the file and its level is measured.
func (s *session) push(pcm []int16) {
	if len(pcm) == 0 {
		return
	}
	var sum float64
	buf := make([]byte, 2*len(pcm))
	for i, v := range pcm {
		binary.LittleEndian.PutUint16(buf[2*i:], uint16(v))
		f := float64(v) / 32768
		sum += f * f
	}
	s.level.Store(math.Float64bits(math.Sqrt(sum / float64(len(pcm)))))
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopped || errors.Is(s.err, ErrDeviceLost) {
		return
	}
	if _, err := s.w.Write(buf); err != nil {
		s.err = err
		return
	}
	s.samples += int64(len(pcm))
}

// onLost records that the device went away. The take stays as it is; the device is released at once.
func (s *session) onLost(error) {
	s.mu.Lock()
	if s.err != nil || s.stopped {
		s.mu.Unlock()
		return
	}
	s.err = ErrDeviceLost
	s.mu.Unlock()
	s.closeStream()
}

// Status reports the running recording; Recording is false when none runs.
func (r *Recorder) Status() Status {
	r.mu.Lock()
	s := r.cur
	r.mu.Unlock()
	if s == nil {
		return Status{}
	}
	s.mu.Lock()
	err := s.err
	s.mu.Unlock()
	return Status{Recording: true, Elapsed: time.Since(s.started), Level: math.Float64frombits(s.level.Load()), Err: err}
}

// Stop ends the recording, completes its WAV file and returns its path and sample count. The caller
// owns the file and removes it. A write error during the recording is returned here. When the device
// was lost, the file holds what was captured before the loss and the error is ErrDeviceLost.
func (r *Recorder) Stop() (string, int64, error) {
	r.mu.Lock()
	s := r.cur
	r.cur = nil
	r.mu.Unlock()
	if s == nil {
		return "", 0, ErrNotRecording
	}
	s.closeStream()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stopped = true
	fail := func(err error) (string, int64, error) {
		_ = s.file.Close()
		_ = os.Remove(s.path)
		return "", 0, fmt.Errorf("couldn't finish the recording: %w", err)
	}
	lost := errors.Is(s.err, ErrDeviceLost)
	if s.err != nil && !lost {
		return fail(s.err)
	}
	if err := s.w.Flush(); err != nil {
		return fail(err)
	}
	data := s.samples * 2
	if data > math.MaxUint32 {
		return fail(errors.New("the recording is too long for a WAV file"))
	}
	if _, err := s.file.WriteAt(annotation.WAVHeader(uint32(data)), 0); err != nil {
		return fail(err)
	}
	if err := s.file.Sync(); err != nil {
		return fail(err)
	}
	if err := s.file.Close(); err != nil {
		_ = os.Remove(s.path)
		return "", 0, fmt.Errorf("couldn't finish the recording: %w", err)
	}
	final := s.path[:len(s.path)-len(".part")]
	if err := os.Rename(s.path, final); err != nil {
		_ = os.Remove(s.path)
		return "", 0, fmt.Errorf("couldn't finish the recording: %w", err)
	}
	if lost {
		return final, s.samples, ErrDeviceLost
	}
	return final, s.samples, nil
}

// Discard ends the recording and removes its file. Without a running recording it is a no-op.
func (r *Recorder) Discard() {
	r.mu.Lock()
	s := r.cur
	r.cur = nil
	r.mu.Unlock()
	if s == nil {
		return
	}
	s.closeStream()
	s.mu.Lock()
	s.stopped = true
	_ = s.file.Close()
	s.mu.Unlock()
	_ = os.Remove(s.path)
}

// closeStream releases the device, once. It runs before the file is touched, so no block arrives after.
func (s *session) closeStream() {
	s.mu.Lock()
	st := s.stream
	s.mu.Unlock()
	s.closeOnce.Do(func() {
		if st != nil {
			_ = st.Close()
		}
	})
}
