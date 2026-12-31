//go:build linux

package capture

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/jfreymuth/pulse"

	"github.com/ChristianWSmith/spectra/internal/annotation"
)

// pulseSource captures through the sound server's PulseAudio protocol (PulseAudio, or PipeWire's
// pulse server), in pure Go. The connection opens on first use and stays open.
type pulseSource struct {
	mu     sync.Mutex
	client *pulse.Client
}

// NewSystemSource returns the system's capture source.
func NewSystemSource() Source {
	return &pulseSource{}
}

func (p *pulseSource) conn() (*pulse.Client, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.client != nil {
		return p.client, nil
	}
	c, err := pulse.NewClient(pulse.ClientApplicationName("Spectra"))
	if err != nil {
		return nil, fmt.Errorf("couldn't reach the sound server: %w", err)
	}
	p.client = c
	return c, nil
}

// Devices lists the input devices. Monitor sources (the loopback of an output) are not microphones
// and are left out.
func (p *pulseSource) Devices() ([]Device, error) {
	c, err := p.conn()
	if err != nil {
		return nil, err
	}
	srcs, err := c.ListSources()
	if err != nil {
		return nil, fmt.Errorf("couldn't list the input devices: %w", err)
	}
	out := []Device{}
	for _, s := range srcs {
		if strings.HasSuffix(s.ID(), ".monitor") {
			continue
		}
		out = append(out, Device{ID: s.ID(), Name: s.Name()})
	}
	return out, nil
}

// Start opens deviceID ("" is the default input) at the voice-note rate, mono, and begins capture.
func (p *pulseSource) Start(deviceID string, sink func([]int16), lost func(error)) (Stream, error) {
	c, err := p.conn()
	if err != nil {
		return nil, err
	}
	var src *pulse.Source
	if deviceID == "" {
		src, err = c.DefaultSource()
		if err != nil {
			return nil, fmt.Errorf("couldn't open the microphone: %w", err)
		}
	} else {
		src, err = c.SourceByID(deviceID)
		if err != nil {
			return nil, ErrDeviceNotFound
		}
	}
	w := pulse.Int16Writer(func(buf []int16) (int, error) {
		sink(buf)
		return len(buf), nil
	})
	rs, err := c.NewRecord(w, pulse.RecordSampleRate(annotation.AudioSampleRate), pulse.RecordSource(src))
	if err != nil {
		return nil, fmt.Errorf("couldn't open the microphone: %w", err)
	}
	rs.Start()
	s := &pulseStream{rs: rs, done: make(chan struct{})}
	go s.watch(lost)
	return s, nil
}

// lostPoll is how often a running stream is checked for the server dropping it.
const lostPoll = 200 * time.Millisecond

// pulseStream is one open record stream.
type pulseStream struct {
	rs       *pulse.RecordStream
	done     chan struct{}
	stopOnce sync.Once
}

// watch reports the stream lost once the server closes it or the stream fails, then stops.
func (s *pulseStream) watch(lost func(error)) {
	t := time.NewTicker(lostPoll)
	defer t.Stop()
	for {
		select {
		case <-s.done:
			return
		case <-t.C:
			if s.rs.Closed() || s.rs.Error() != nil {
				lost(ErrDeviceLost)
				return
			}
		}
	}
}

// Close stops the stream and releases its device.
func (s *pulseStream) Close() error {
	s.stopOnce.Do(func() {
		close(s.done)
		s.rs.Stop()
		s.rs.Close()
	})
	return nil
}
