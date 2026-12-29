package main

// The heavy-job marker: a small file in the data folder that names the heavy
// jobs running now (the map jobs, budget.SetHeavyNotify). It exists while a
// heavy job runs and is removed when the last one ends, on a normal quit, and
// at the next start it tells the app that the last session ended in the middle
// of heavy work (out of memory, a crash, a power loss). Only the app uses it:
// the headless modes return before any of this runs.
//
// Two instances of the app do not share the marker: the file names the process
// id of the writer, and a start that finds a live Spectra process under that id
// leaves the file alone and shows nothing.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"sync"

	"github.com/ChristianWSmith/spectra/internal/atomicfile"
)

// heavyMarkerName is the marker's file name in the data folder.
const heavyMarkerName = "heavy-running.json"

// heavyMarker is the marker's content. PID is the writing process; Jobs are
// the names of the heavy jobs (map names) running when it was written.
type heavyMarker struct {
	PID  int      `json:"pid"`
	Jobs []string `json:"jobs"`
}

// heavyMarkerPath is the marker's path in the data folder dir.
func heavyMarkerPath(dir string) string {
	return filepath.Join(dir, heavyMarkerName)
}

// writeHeavyMarkerFile writes m to path atomically: a temporary file in the
// same folder, synced, then renamed over path. A reader sees the old content or
// the new one, never a partial file.
func writeHeavyMarkerFile(path string, m heavyMarker) (err error) {
	data, err := json.Marshal(m)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), heavyMarkerName+".*.tmp")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = tmp.Close()
			_ = os.Remove(tmp.Name())
		}
	}()
	if _, err = tmp.Write(data); err != nil {
		return err
	}
	if err = tmp.Sync(); err != nil {
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	return atomicfile.Rename(tmp.Name(), path)
}

// readHeavyMarkerFile reads the marker at path. present is false when there is
// no file. A file that is there but does not parse reports present true and an
// error: the caller still treats it as a marker, it just has no names.
func readHeavyMarkerFile(path string) (m heavyMarker, present bool, err error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return heavyMarker{}, false, nil
	}
	if err != nil {
		return heavyMarker{}, false, err
	}
	if err := json.Unmarshal(data, &m); err != nil {
		return heavyMarker{}, true, fmt.Errorf("heavy marker %s: %w", path, err)
	}
	return m, true, nil
}

// removeHeavyMarkerFile deletes the marker; a missing file is not an error.
func removeHeavyMarkerFile(path string) error {
	err := os.Remove(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// heavyCrash is what a start finds: Crashed is true when a marker of a dead
// (or unknown) session was there; Jobs are the names it carried.
type heavyCrash struct {
	Crashed bool
	Jobs    []string
}

// takeHeavyCrashMarker is the start-up check. self is this process id and
// alive reports whether another process is a running Spectra. A marker that
// names a live Spectra process other than self is another instance's: it is
// left as it is and nothing is reported. Any other marker is the crash of an
// earlier session: it is deleted at once (so the notice comes once, also when
// the rest of the start fails), and reported.
func takeHeavyCrashMarker(path string, self int, alive func(pid int) bool) (heavyCrash, error) {
	m, present, err := readHeavyMarkerFile(path)
	if !present {
		return heavyCrash{}, nil
	}
	if err == nil && m.PID != 0 && m.PID != self && alive != nil && alive(m.PID) {
		return heavyCrash{}, nil
	}
	if rmErr := removeHeavyMarkerFile(path); rmErr != nil {
		return heavyCrash{Crashed: true, Jobs: m.Jobs}, rmErr
	}
	return heavyCrash{Crashed: true, Jobs: m.Jobs}, nil
}

// heavyMarkerKeeper is the app's writer of the marker. Its update is the
// budget's running-set callback: the budget delivers the changes in order and
// outside its own mutex, so the file I/O never holds it. A failure to write is
// logged and never reaches the job.
type heavyMarkerKeeper struct {
	path string
	self int

	mu      sync.Mutex // serializes the file operations of one keeper
	written bool       // a marker of this process is on disk
	closed  bool       // clear ran: the app is quitting, nothing is written any more
}

// update writes the marker naming jobs, or removes it when no heavy job runs.
func (k *heavyMarkerKeeper) update(jobs []string) {
	if k == nil {
		return
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.closed {
		return
	}
	if len(jobs) == 0 {
		k.removeLocked()
		return
	}
	if err := writeHeavyMarkerFile(k.path, heavyMarker{PID: k.self, Jobs: jobs}); err != nil {
		log.Printf("heavy marker: write: %v", err)
		return
	}
	k.written = true
}

// clear removes the marker at a normal quit, when heavy jobs may still be
// running: the quit is not a crash. A job that ends or starts after it writes nothing.
func (k *heavyMarkerKeeper) clear() {
	if k == nil {
		return
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	k.closed = true
	k.removeLocked()
}

func (k *heavyMarkerKeeper) removeLocked() {
	if !k.written {
		return
	}
	if err := removeHeavyMarkerFile(k.path); err != nil {
		log.Printf("heavy marker: remove: %v", err)
		return
	}
	k.written = false
}

// crashNoticeState holds the one start-up notice of a session that ended
// during heavy work. It stays up until the user closes it (DismissCrashNotice);
// the marker that caused it is already gone, so a later start does not repeat it.
type crashNoticeState struct {
	mu   sync.Mutex
	show bool
	jobs []string
}

// CrashNotice is the notice the frontend shows: Show while it is open, Jobs the
// maps that were being read when the last session ended (may be empty).
type CrashNotice struct {
	Show bool     `json:"show"`
	Jobs []string `json:"jobs"`
}

// checkHeavyCrash is the start-up check of the app (not the headless modes): it
// takes the marker of an earlier session in dir and, when there was one, sets
// the notice. The error is for the log; the notice is set either way.
func checkHeavyCrash(dir string, n *crashNoticeState) error {
	c, err := takeHeavyCrashMarker(heavyMarkerPath(dir), os.Getpid(), spectraProcessAlive)
	if c.Crashed {
		n.set(c.Jobs)
	}
	return err
}

func (n *crashNoticeState) set(jobs []string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.show = true
	n.jobs = append([]string(nil), jobs...)
}

func (n *crashNoticeState) get() CrashNotice {
	if n == nil {
		return CrashNotice{}
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	return CrashNotice{Show: n.show, Jobs: append([]string(nil), n.jobs...)}
}

func (n *crashNoticeState) dismiss() {
	if n == nil {
		return
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	n.show = false
	n.jobs = nil
}

// CrashNotice reports the start-up notice of a session that ended during heavy
// work (the frontend asks once per start and shows it while Show is true).
func (s *AppService) CrashNotice() CrashNotice {
	return s.crash.get()
}

// DismissCrashNotice closes the notice for this run.
func (s *AppService) DismissCrashNotice() {
	s.crash.dismiss()
}
