// Package exportsession is the backend half of "Export video": a
// codec-agnostic, one-at-a-time sink that receives an already-encoded
// container (MP4, from the webview's WebCodecs encoder) in ordered chunks,
// writes it to a temp file under the app data directory, and atomically
// renames it to the destination the save dialog chose. Go never encodes and
// never parses the container.
//
// A session holds ONE machine-wide work token (internal/budget) from the
// moment it is queued until it reaches a terminal state, because rendering
// is heavy work (owner ruling, 2026-12-22). The token is acquired in the
// background, so a queued export can still be cancelled. Every path that
// ends a session (finish, cancel, a fatal write or commit error, and the
// owning context being cancelled) goes through terminateLocked, which
// releases the token exactly once and removes the temp file.
//
// Lock order: Manager.mu, then session.mu, then the budget's mutex (a leaf).
// Neither mutex is held while waiting for the token or for a chunk.
package exportsession

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/ChristianWSmith/spectra/internal/atomicfile"
	"github.com/ChristianWSmith/spectra/internal/budget"
)

// Defaults for the chunk cap and the progress cadence. A chunk cap of 8 MiB
// keeps one request bounded. There is no cap on the session's total size: the
// bytes stream to the temp file as they arrive, so memory does not grow with
// the output (a 4K60 full match is several gigabytes).
const (
	DefaultMaxChunkBytes  = 8 << 20
	DefaultProgressMinGap = 100 * time.Millisecond
	// DefaultIdleLease is how long an active session may go without a chunk,
	// a finish or a start before Busy treats it as abandoned and ends it.
	DefaultIdleLease = 5 * time.Minute

	tempPattern     = "export-*.part"
	tempPrefix      = "export-"
	tempSuffix      = ".part"
	destTempPattern = ".export-*.part"
	sessionIDBytes  = 8
)

// ErrBadDestination is returned by Start for a destination that does not end in
// .mp4 (any case). It is refused before any temp file exists.
var ErrBadDestination = errors.New("export: destination must end in .mp4")

// CheckDestination returns ErrBadDestination unless dest ends in .mp4 (any case).
// MP4 is the only export container; the frontend checks the same rule before it
// renders, and Start checks it again so the backend never opens a session for
// another container.
func CheckDestination(dest string) error {
	if strings.ToLower(filepath.Ext(dest)) != ".mp4" {
		return ErrBadDestination
	}
	return nil
}

// ErrNotFound is returned for a session id this process did not start.
var ErrNotFound = errors.New("export: no such session")

// ErrClosed is returned when a session has already reached a terminal state.
var ErrClosed = errors.New("export: session is closed")

// ErrOutOfOrder is returned for a chunk whose index is not the next expected
// one. It is not fatal: the caller may resend the expected chunk.
var ErrOutOfOrder = errors.New("export: chunk out of order")

// ErrChunkTooLarge is returned for a chunk over the per-chunk cap. Not fatal.
var ErrChunkTooLarge = errors.New("export: chunk too large")

// ErrDiskFull is returned when the disk holding the temp file, or the
// destination, has no room left for the write. Fatal: the session fails and its
// partial file is removed.
var ErrDiskFull = errors.New("export: the disk is full; free space and export again")

// ErrNoDestination is returned by Finish for an empty destination path.
var ErrNoDestination = errors.New("export: no destination path")

// State is a session's lifecycle position. Only the last four are terminal.
type State string

const (
	StateQueued    State = "queued"    // waiting for the budget token
	StateActive    State = "active"    // holding the token, accepting chunks
	StateDone      State = "done"      // finished: the file is at the destination
	StateCancelled State = "cancelled" // cancelled by the caller
	StateAborted   State = "aborted"   // the manager's context ended the session
	StateFailed    State = "failed"    // a write or commit error ended it
)

func (s State) terminal() bool {
	switch s {
	case StateDone, StateCancelled, StateAborted, StateFailed:
		return true
	}
	return false
}

// Progress is one progress report for the session. Final is true on the
// terminal report, which is never throttled.
type Progress struct {
	ID     string `json:"id"`
	JobID  string `json:"jobId"`
	State  State  `json:"state"`
	Bytes  int64  `json:"bytes"`
	Chunks int    `json:"chunks"`
	Final  bool   `json:"final"`
}

// Result describes a finished export.
type Result struct {
	Path   string `json:"path"`
	Bytes  int64  `json:"bytes"`
	Chunks int    `json:"chunks"`
}

// Config wires a Manager. Zero caps take the defaults above. Budget may be nil
// (unbudgeted, the test seam). Progress may be nil. Now defaults to time.Now.
type Config struct {
	Dir            string
	Budget         *budget.Budget
	MaxChunkBytes  int
	ProgressMinGap time.Duration
	Progress       func(Progress)
	Now            func() time.Time
	IdleLease      time.Duration // zero takes DefaultIdleLease
}

// Manager owns the sessions of this process. Any number may be live at once:
// each one queues for its own budget token, so the token pool, not the
// Manager, bounds how many render together.
type Manager struct {
	ctx context.Context
	cfg Config

	mu       sync.Mutex
	sessions map[string]*session // every session started by this process, by id
	// closedJobs are the jobs whose export window closed. A session started
	// for one of them after that (a start that raced the close) is refused.
	closedJobs map[string]bool
	started    uint64 // sessions started so far; a session's order is its number
}

// session is one export. Fields below mu are guarded by mu.
type session struct {
	m      *Manager
	id     string
	order  uint64 // the session's start number
	jobID  string // the job (export window) that started the session; "" when none
	ctx    context.Context
	cancel context.CancelFunc
	ready  chan struct{} // closed when the token is held and the session is active

	mu        sync.Mutex
	state     State
	path      string   // the temp file
	file      *os.File // nil once closed
	next      int      // the next chunk index expected
	bytes     int64
	chunks    int
	job       *budget.Job // this session's budget job, held from start until the session ends
	lastEmit  time.Time
	lastState State // the state in the last report, so a state change is never throttled
	// lastActive is the last start, grant or chunk: Busy's lease clock.
	lastActive time.Time
}

// NewManager creates the export directory and returns a Manager whose sessions
// all end when ctx is cancelled. Call Sweep at start-up to remove temp files
// left by a crashed run.
func NewManager(ctx context.Context, cfg Config) (*Manager, error) {
	if cfg.Dir == "" {
		return nil, errors.New("export: no directory")
	}
	if cfg.MaxChunkBytes <= 0 {
		cfg.MaxChunkBytes = DefaultMaxChunkBytes
	}
	if cfg.ProgressMinGap <= 0 {
		cfg.ProgressMinGap = DefaultProgressMinGap
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.IdleLease <= 0 {
		cfg.IdleLease = DefaultIdleLease
	}
	if err := os.MkdirAll(cfg.Dir, 0o755); err != nil {
		return nil, fmt.Errorf("export: create dir: %w", err)
	}
	return &Manager{ctx: ctx, cfg: cfg, sessions: make(map[string]*session), closedJobs: make(map[string]bool)}, nil
}

// MaxChunkBytes reports the per-chunk cap, so the HTTP route can refuse an
// oversize body before reading it.
func (m *Manager) MaxChunkBytes() int { return m.cfg.MaxChunkBytes }

// isTempName reports whether name is a temp file this package created.
func isTempName(name string) bool {
	return strings.HasPrefix(name, tempPrefix) && strings.HasSuffix(name, tempSuffix)
}

// Sweep removes temp files left in the export directory by an earlier run
// that crashed mid-export. It returns how many it removed.
func (m *Manager) Sweep() (int, error) {
	entries, err := os.ReadDir(m.cfg.Dir)
	if err != nil {
		return 0, fmt.Errorf("could not clear leftover export files: %w", err)
	}
	removed := 0
	var firstErr error
	for _, e := range entries {
		if e.IsDir() || !isTempName(e.Name()) {
			continue
		}
		if err := os.Remove(filepath.Join(m.cfg.Dir, e.Name())); err != nil {
			if firstErr == nil {
				firstErr = fmt.Errorf("could not clear leftover export file %s: %w", e.Name(), err)
			}
			continue
		}
		removed++
	}
	return removed, firstErr
}

// StartJob opens a new session for the destination dest, owned by jobID, and
// returns its id. It refuses a destination that is not an .mp4 path
// (ErrBadDestination), and a job whose window already closed (ErrClosed); both
// refusals come before any temp file is created. Other live sessions do not
// block it: the session is queued until it takes a budget token in the
// background (reported as StateQueued), and Append and Finish wait for that.
func (m *Manager) StartJob(dest, jobID string) (string, error) {
	if err := CheckDestination(dest); err != nil {
		return "", err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if jobID != "" && m.closedJobs[jobID] {
		return "", ErrClosed
	}
	f, err := os.CreateTemp(m.cfg.Dir, tempPattern)
	if err != nil {
		return "", fmt.Errorf("export: create temp file: %w", err)
	}
	idRaw := make([]byte, sessionIDBytes)
	if _, err := rand.Read(idRaw); err != nil {
		_ = f.Close()
		_ = os.Remove(f.Name())
		return "", fmt.Errorf("export: session id: %w", err)
	}
	ctx, cancel := context.WithCancel(m.ctx)
	s := &session{
		m:      m,
		id:     hex.EncodeToString(idRaw),
		jobID:  jobID,
		ctx:    ctx,
		cancel: cancel,
		ready:  make(chan struct{}),
		state:  StateQueued,
		path:   f.Name(),
		file:   f,
		// The lease starts now: a session queued for a token has no chunks yet.
		lastActive: m.cfg.Now(),
	}
	m.started++
	s.order = m.started
	m.sessions[s.id] = s

	// Ends the session when the manager's context does. terminateLocked calls
	// cancel on every path, so this goroutine always exits.
	go func() {
		<-ctx.Done()
		s.mu.Lock()
		s.terminateLocked(StateAborted)
		s.mu.Unlock()
	}()
	// Takes the token in the background. Cancelling ctx unblocks the wait.
	go func() {
		job, ok := m.cfg.Budget.Acquire(ctx.Done(), "export", "")
		if !ok {
			return // the watcher above ends the session
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.state != StateQueued {
			// Ended while the grant was in flight: the token is ours, give it back.
			job.Release()
			return
		}
		s.job = job
		s.state = StateActive
		s.lastActive = m.cfg.Now()
		close(s.ready)
		s.emitLocked(false)
	}()

	s.mu.Lock()
	s.emitLocked(false)
	s.mu.Unlock()
	return s.id, nil
}

// Append writes chunk index of the session. Chunks must arrive in order from 0.
// An out-of-order, oversize, or over-cap chunk is refused without ending the
// session. A write error is fatal: the session fails and the token is released.
func (m *Manager) Append(id string, index int, data []byte) error {
	s, err := m.session(id)
	if err != nil {
		return err
	}
	if err := s.awaitActive(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state != StateActive {
		return ErrClosed
	}
	if index != s.next {
		return fmt.Errorf("%w: want %d, got %d", ErrOutOfOrder, s.next, index)
	}
	if len(data) > m.cfg.MaxChunkBytes {
		return ErrChunkTooLarge
	}
	if _, err := s.file.Write(data); err != nil {
		s.terminateLocked(StateFailed)
		return writeError("write chunk", err)
	}
	s.next++
	s.chunks++
	s.bytes += int64(len(data))
	s.lastActive = m.cfg.Now()
	s.emitLocked(false)
	return nil
}

// Finish flushes the temp file and atomically moves it to dest, then releases
// the token. If the rename fails (for example across volumes), it copies the
// file into dest's directory under a temp name and renames that, so dest only
// ever appears complete. A commit error fails the session and removes the temp file.
func (m *Manager) Finish(id, dest string) (Result, error) {
	if dest == "" {
		return Result{}, ErrNoDestination
	}
	s, err := m.session(id)
	if err != nil {
		return Result{}, err
	}
	if err := s.awaitActive(); err != nil {
		return Result{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state != StateActive {
		return Result{}, ErrClosed
	}
	if err := s.commitLocked(dest); err != nil {
		s.terminateLocked(StateFailed)
		return Result{}, err
	}
	res := Result{Path: dest, Bytes: s.bytes, Chunks: s.chunks}
	s.terminateLocked(StateDone)
	return res, nil
}

// Cancel ends the session id, removes its temp file, and releases the token. It
// is a no-op on a session already terminal, and reports ErrNotFound for an id
// this process did not start.
func (m *Manager) Cancel(id string) error {
	s, err := m.session(id)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.terminateLocked(StateCancelled)
	return nil
}

// Busy reports whether a session is live: queued for a budget token, or active
// with a recent chunk. An active session idle for the lease is abandoned (its
// window or page went away without a cancel), so Busy ends it and frees the
// token and the CS2 read it blocks. A live session blocks a CS2 read (the
// export reads the map files), so Busy is the export side of that gap.
func (m *Manager) Busy() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.cfg.Now()
	busy := false
	for _, s := range m.sessions {
		s.mu.Lock()
		switch {
		case s.state.terminal():
		case s.state == StateActive && now.Sub(s.lastActive) >= m.cfg.IdleLease:
			s.terminateLocked(StateAborted)
		default:
			busy = true
		}
		s.mu.Unlock()
	}
	return busy
}

// CancelJob is the path for an export window that closed under its job: it
// refuses any later session for jobID (ErrClosed), and cancels every live
// session the job started, including one still queued for a token. It returns
// how many sessions it cancelled. An empty jobID cancels nothing.
func (m *Manager) CancelJob(jobID string) int {
	if jobID == "" {
		return 0
	}
	m.mu.Lock()
	m.closedJobs[jobID] = true
	var owned []*session
	for _, s := range m.sessions {
		if s.jobID == jobID {
			owned = append(owned, s)
		}
	}
	m.mu.Unlock()
	n := 0
	for _, s := range owned {
		s.mu.Lock()
		if !s.state.terminal() {
			s.terminateLocked(StateCancelled)
			n++
		}
		s.mu.Unlock()
	}
	return n
}

// session returns the session with the given id.
func (m *Manager) session(id string) (*session, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[id]
	if !ok {
		return nil, ErrNotFound
	}
	return s, nil
}

// awaitActive waits until the session holds the token, or ends first.
func (s *session) awaitActive() error {
	select {
	case <-s.ready:
		return nil
	case <-s.ctx.Done():
		return ErrClosed
	}
}

// writeError wraps a failed write as the session's error: a full disk becomes
// ErrDiskFull, anything else keeps the operation and the OS message.
func writeError(op string, err error) error {
	if errors.Is(err, syscall.ENOSPC) {
		return ErrDiskFull
	}
	return fmt.Errorf("export: %s: %w", op, err)
}

// commitLocked closes the temp file and moves it to dest. Called with s.mu held.
func (s *session) commitLocked(dest string) error {
	if err := s.file.Sync(); err != nil {
		return writeError("flush", err)
	}
	if err := s.file.Close(); err != nil {
		return writeError("close", err)
	}
	s.file = nil
	if err := atomicfile.Rename(s.path, dest); err == nil {
		return nil
	}
	return copyThenRename(s.path, dest)
}

// copyThenRename is the cross-volume fallback: copy src into dest's directory
// under a temp name, then rename that onto dest, so dest appears only complete.
func copyThenRename(src, dest string) error {
	in, err := os.Open(src)
	if err != nil {
		return fmt.Errorf("export: open temp: %w", err)
	}
	defer func() { _ = in.Close() }()
	tmp, err := os.CreateTemp(filepath.Dir(dest), destTempPattern)
	if err != nil {
		return fmt.Errorf("export: create destination temp: %w", err)
	}
	if _, err := io.Copy(tmp, in); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmp.Name())
		return writeError("copy", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmp.Name())
		return writeError("flush copy", err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmp.Name())
		return writeError("close copy", err)
	}
	if err := atomicfile.Rename(tmp.Name(), dest); err != nil {
		_ = os.Remove(tmp.Name())
		return fmt.Errorf("export: rename into place: %w", err)
	}
	return nil
}

// terminateLocked moves the session to a terminal state exactly once. It
// cancels the session context (which unblocks a token wait), closes and
// removes the temp file, releases the token if held, and emits the final
// progress report. Called with s.mu held.
func (s *session) terminateLocked(state State) {
	if s.state.terminal() {
		return
	}
	s.state = state
	s.cancel()
	if s.file != nil {
		_ = s.file.Close()
		s.file = nil
	}
	_ = os.Remove(s.path) // already renamed away on a successful finish: ENOENT is fine
	s.job.Release()
	s.job = nil
	s.emitLocked(true)
}

// emitLocked sends a progress report. Non-final reports are throttled to one
// per ProgressMinGap, except the first, which always goes out. Called with s.mu held.
func (s *session) emitLocked(final bool) {
	if s.m.cfg.Progress == nil {
		return
	}
	final = final || s.state.terminal()
	now := s.m.cfg.Now()
	changed := s.state != s.lastState
	if !final && !changed && !s.lastEmit.IsZero() && now.Sub(s.lastEmit) < s.m.cfg.ProgressMinGap {
		return
	}
	s.lastEmit = now
	s.lastState = s.state
	s.m.cfg.Progress(Progress{
		ID:     s.id,
		JobID:  s.jobID,
		State:  s.state,
		Bytes:  s.bytes,
		Chunks: s.chunks,
		Final:  final,
	})
}
