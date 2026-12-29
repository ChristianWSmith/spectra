package main

// probesink — the replay frame probe's FILE sink (frontend side:
// frontend/src/lib/replay/probereport.js). A scripted or GUI session writes
// its probe report here so the numbers can be read from disk instead of
// OCR'd off the HUD.
//
// Routes (served from the asset handler, main.go):
//
//	GET  /api/probe/config  → {"exitAfterSec": N}; the handshake an ARMED
//	                          frontend makes when a replay opens. It arms the
//	                          sink for this process (reports are refused until
//	                          then) and, when N > 0, starts the exit backstop.
//	GET  /api/probe/nav     → {"hash": "#/replay/7"} from SPECTRA_PROBE_NAV
//	                          (dev-only; "" when unset). The frontend applies
//	                          it through the router ~2 s after boot in a probe
//	                          session, so a scripted run exercises in-app
//	                          navigation (make probe-run NAV=1), not the start
//	                          route.
//	GET  /api/probe/cycle   → {"closeAfterSec": C, "reopenAfterSec": R} from
//	                          SPECTRA_PROBE_CLOSE_REOPEN=C,R (dev-only; zeros
//	                          when unset or invalid). The frontend closes the
//	                          replay C s after play start and reopens it R s
//	                          after play start (closereopenprobe.js).
//	GET  /api/probe/switch  → {"matchId": "7"} from SPECTRA_PROBE_SWITCH
//	                          (dev-only; "" when unset or invalid). The frontend
//	                          switch driver (switchprobe.js) reads it: the
//	                          match id it opens and returns to in the scripted
//	                          top-level switch sequence (make probe-run SWITCH=1).
//	GET  /api/probe/export  → the validated export probe input (matchId, dest,
//	                          and the optional span and settings; shape in
//	                          frontend/src/lib/replay/exportprobe.js) from
//	                          SPECTRA_PROBE_EXPORT, or null when unset. The
//	                          replay view starts one unattended export from it
//	                          (make probe-export).
//	POST /api/probe/export-result → the export's outcome {state, dest, bytes,
//	                          chunks, error}: logged to stdout, then the app quits.
//	                          409 when no export probe is configured.
//	POST /api/probe/report  → the JSON report. Refused (409) until armed,
//	                          413 past probeReportMaxBytes, 400 when not JSON.
//	                          Writes <dir>/latest.json (overwritten) and
//	                          <dir>/<YYYYmmdd-HHMMSS>-<matchId>.json; prints the
//	                          written path to stdout.
//
// <dir> is <data root>/probe (the dev instance's data dir under make run).
// The match id is the ONLY client-supplied value that reaches a file name,
// and it is reduced to [A-Za-z0-9_-] (see sanitizeProbeMatchID).
//
// Scripted exit (SPECTRA_PROBE_EXIT_AFTER=<seconds>, read once at start):
// the frontend schedules its 'exit' report at that many seconds after play
// start; the sink quits the app after writing it. A backstop timer quits the
// app at exit+20 seconds counted from the replay-open handshake, in case the
// exit report never comes.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ChristianWSmith/spectra/internal/exportsession"
)

// probeReportMaxBytes caps one report body (a 4000-entry timeline with marks
// is well under this; anything bigger is refused, not truncated).
const probeReportMaxBytes = 5 << 20

// probeBackstopExtraSec is the grace the backstop adds after the requested
// exit time (counted from the replay-open handshake).
const probeBackstopExtraSec = 20

// probeSinkEnv names the env var that requests a scripted exit.
const probeSinkEnv = "SPECTRA_PROBE_EXIT_AFTER"

// probeNavEnv names the dev-only env var holding a hash the frontend navigates
// to after boot (see handleNav).
const probeNavEnv = "SPECTRA_PROBE_NAV"

// probeSwitchEnv names the dev-only env var holding the match id for the
// scripted top-level switch sequence (match → library → match).
const probeSwitchEnv = "SPECTRA_PROBE_SWITCH"

// probeCloseReopenEnv names the dev-only env var "C,R": close the replay C
// seconds after play start and reopen it R seconds after play start.
const probeCloseReopenEnv = "SPECTRA_PROBE_CLOSE_REOPEN"

type probeSink struct {
	dir       string // the probe directory (created on first write)
	exitAfter int    // seconds; 0 = no scripted exit
	navHash   string // dev-only in-app navigation target ("" = none)
	switchID  string // dev-only top-level switch sequence match id ("" = off)
	export    []byte // dev-only unattended export input, validated (nil = off)
	closeAt   int    // dev-only close-and-reopen: close after this many seconds (0 = off)
	reopenAt  int    // dev-only close-and-reopen: reopen after this many seconds
	quit      func() // quits the app; nil in tests

	mu       sync.Mutex
	armed    bool
	backstop *time.Timer
}

// newProbeSink builds the sink for dir with an optional scripted exit.
func newProbeSink(dir string, exitAfter int) *probeSink {
	if exitAfter < 0 {
		exitAfter = 0
	}
	return &probeSink{dir: dir, exitAfter: exitAfter}
}

// probeExitAfterFromEnv reads SPECTRA_PROBE_EXIT_AFTER. Unset, empty or not a
// positive integer → 0 (no scripted exit); a bad value is logged, never fatal.
func probeExitAfterFromEnv() int {
	v := strings.TrimSpace(os.Getenv(probeSinkEnv))
	if v == "" {
		return 0
	}
	n, err := strconv.Atoi(v)
	if err != nil || n <= 0 {
		log.Printf("probe: %s=%q is not a positive number of seconds; no scripted exit", probeSinkEnv, v)
		return 0
	}
	return n
}

// probeNavFromEnv reads SPECTRA_PROBE_NAV with the same validation as the
// start hash (initialURL): "#" + non-empty content, no control bytes. Anything
// else is logged and ignored.
func probeNavFromEnv() string {
	v := strings.TrimSpace(os.Getenv(probeNavEnv))
	if v == "" {
		return ""
	}
	if len(v) < 2 || v[0] != '#' {
		log.Printf("probe: %s=%q is not a hash (#/...); ignored", probeNavEnv, v)
		return ""
	}
	for i := 0; i < len(v); i++ {
		if c := v[i]; c < 0x20 || c == 0x7f {
			log.Printf("probe: %s has control bytes; ignored", probeNavEnv)
			return ""
		}
	}
	return v
}

// probeSwitchFromEnv reads SPECTRA_PROBE_SWITCH: a match id (decimal digits
// only, at most 20). Unset or empty → "" (the sequence is off); anything else
// is logged and ignored, never fatal.
func probeSwitchFromEnv() string {
	v := strings.TrimSpace(os.Getenv(probeSwitchEnv))
	if v == "" {
		return ""
	}
	if len(v) > 20 {
		log.Printf("probe: %s=%q is not a match id; switch sequence off", probeSwitchEnv, v)
		return ""
	}
	for i := 0; i < len(v); i++ {
		if v[i] < '0' || v[i] > '9' {
			log.Printf("probe: %s=%q is not a match id; switch sequence off", probeSwitchEnv, v)
			return ""
		}
	}
	return v
}

// probeCloseReopenFromEnv reads SPECTRA_PROBE_CLOSE_REOPEN="C,R". Unset or
// empty → (0, 0). Anything that is not two positive integers with C < R is
// logged and ignored, never fatal.
func probeCloseReopenFromEnv() (int, int) {
	v := strings.TrimSpace(os.Getenv(probeCloseReopenEnv))
	if v == "" {
		return 0, 0
	}
	parts := strings.Split(v, ",")
	if len(parts) == 2 {
		c, errC := strconv.Atoi(strings.TrimSpace(parts[0]))
		r, errR := strconv.Atoi(strings.TrimSpace(parts[1]))
		if errC == nil && errR == nil && c > 0 && r > c {
			return c, r
		}
	}
	log.Printf("probe: %s=%q is not CLOSE,REOPEN (positive seconds, close < reopen); ignored", probeCloseReopenEnv, v)
	return 0, 0
}

// probeExportEnv names the dev-only env var holding the unattended export
// input: a JSON file path, or inline JSON (text starting with "{").
const probeExportEnv = "SPECTRA_PROBE_EXPORT"

// probeExportFromEnv reads and validates SPECTRA_PROBE_EXPORT. Unset → nil. An
// invalid input is logged and ignored (nil), never fatal.
func probeExportFromEnv() []byte {
	v := strings.TrimSpace(os.Getenv(probeExportEnv))
	if v == "" {
		return nil
	}
	raw := []byte(v)
	if !strings.HasPrefix(v, "{") {
		b, err := os.ReadFile(v)
		if err != nil {
			log.Printf("probe: %s=%q: %v; export probe off", probeExportEnv, v, err)
			return nil
		}
		raw = b
	}
	if err := validateProbeExport(raw); err != nil {
		log.Printf("probe: %s: %v; export probe off", probeExportEnv, err)
		return nil
	}
	return raw
}

// validateProbeExport checks the parts the Go side owns: the JSON object, a
// digits-only matchId (the frontend parses the rest), and an absolute dest that
// ends in .mp4 (the only container).
func validateProbeExport(raw []byte) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var in struct {
		MatchID any    `json:"matchId"`
		Dest    string `json:"dest"`
	}
	if err := dec.Decode(&in); err != nil {
		return fmt.Errorf("not JSON: %w", err)
	}
	var id string
	switch m := in.MatchID.(type) {
	case json.Number:
		id = m.String()
	case string:
		id = m
	}
	if id == "" || len(id) > 20 || strings.Trim(id, "0123456789") != "" {
		return errors.New("matchId must be a match id (digits)")
	}
	if in.Dest == "" {
		return errors.New("dest is missing")
	}
	if !filepath.IsAbs(in.Dest) {
		return errors.New("dest must be an absolute path")
	}
	if err := exportsession.CheckDestination(in.Dest); err != nil {
		return errors.New("dest must end in .mp4")
	}
	return nil
}

// serve dispatches /api/probe/<path>.
func (p *probeSink) serve(w http.ResponseWriter, r *http.Request, path string) {
	switch path {
	case "config":
		p.handleConfig(w, r)
	case "nav":
		p.handleNav(w, r)
	case "cycle":
		p.handleCycle(w, r)
	case "switch":
		p.handleSwitch(w, r)
	case "export":
		p.handleExport(w, r)
	case "export-result":
		p.handleExportResult(w, r)
	case "report":
		p.handleReport(w, r)
	default:
		http.NotFound(w, r)
	}
}

// reject answers a refused request and prints the one stdout line for it.
func reject(w http.ResponseWriter, status int, reason string) {
	fmt.Printf("probe: rejected %d %s\n", status, reason)
	http.Error(w, reason, status)
}

func (p *probeSink) handleConfig(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		reject(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	p.mu.Lock()
	p.armed = true
	if p.exitAfter > 0 && p.backstop == nil {
		p.backstop = time.AfterFunc(time.Duration(p.exitAfter+probeBackstopExtraSec)*time.Second, p.quitApp)
	}
	p.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]int{"exitAfterSec": p.exitAfter})
}

// handleNav answers the dev-only navigation target. It arms nothing and starts
// no timer: it is a plain read of the env value captured at start.
func (p *probeSink) handleNav(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		reject(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"hash": p.navHash})
}

// handleCycle answers the dev-only close-and-reopen schedule. Like handleNav it
// arms nothing: a plain read of the env values captured at start.
func (p *probeSink) handleCycle(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		reject(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]int{"closeAfterSec": p.closeAt, "reopenAfterSec": p.reopenAt})
}

// handleSwitch answers the dev-only switch-sequence match id. Like handleNav it
// arms nothing: a plain read of the env value captured at start.
func (p *probeSink) handleSwitch(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		reject(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"matchId": p.switchID})
}

// handleExport answers the validated export probe input (raw JSON), or null.
// Like handleNav it arms nothing.
func (p *probeSink) handleExport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		reject(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if p.export == nil {
		_, _ = w.Write([]byte("null"))
		return
	}
	_, _ = w.Write(p.export)
}

// probeExportResult is the frontend's report of the one unattended export.
type probeExportResult struct {
	State  string `json:"state"`
	Dest   string `json:"dest"`
	Bytes  int64  `json:"bytes"`
	Chunks int    `json:"chunks"`
	Error  string `json:"error"`
	// Replay is the replay's play state around the export (dev probe only):
	// the state at export start and end, the play events seen during it, and
	// whether pauseReplay held it paused (blocked = plays re-paused).
	Replay *probeReplayState `json:"replay,omitempty"`
}

type probeReplayState struct {
	StartPlaying bool `json:"startPlaying"`
	Held         bool `json:"held"`
	Blocked      int  `json:"blocked"`
	PlayEvents   int  `json:"playEvents"`
	EndPlaying   bool `json:"endPlaying"`
}

// handleExportResult logs the export outcome and quits the app: an unattended
// probe export is one run per process.
func (p *probeSink) handleExportResult(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		reject(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if p.export == nil {
		reject(w, http.StatusConflict, "no export probe configured")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, probeReportMaxBytes))
	if err != nil {
		reject(w, http.StatusBadRequest, "read failed")
		return
	}
	var res probeExportResult
	if err := json.Unmarshal(body, &res); err != nil {
		reject(w, http.StatusBadRequest, "export result is not JSON")
		return
	}
	fmt.Printf("probe: export %s dest=%s bytes=%d chunks=%d error=%q\n", res.State, res.Dest, res.Bytes, res.Chunks, res.Error)
	if rp := res.Replay; rp != nil {
		fmt.Printf("probe: replay startPlaying=%t held=%t blocked=%d playEvents=%d endPlaying=%t\n",
			rp.StartPlaying, rp.Held, rp.Blocked, rp.PlayEvents, rp.EndPlaying)
	}
	w.WriteHeader(http.StatusNoContent)
	// Let the response leave before the window goes away.
	time.AfterFunc(500*time.Millisecond, p.quitApp)
}

func (p *probeSink) handleReport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		reject(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	p.mu.Lock()
	armed := p.armed
	p.mu.Unlock()
	if !armed {
		reject(w, http.StatusConflict, "probe not armed")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, probeReportMaxBytes))
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			reject(w, http.StatusRequestEntityTooLarge, "probe report too large")
			return
		}
		reject(w, http.StatusBadRequest, "read failed")
		return
	}
	var meta struct {
		MatchID any    `json:"matchId"`
		Reason  string `json:"reason"`
	}
	if err := json.Unmarshal(body, &meta); err != nil {
		reject(w, http.StatusBadRequest, "probe report is not JSON")
		return
	}
	path, err := p.write(fmt.Sprint(meta.MatchID), body, time.Now())
	if err != nil {
		log.Printf("probe: write report: %v", err)
		http.Error(w, "write failed", http.StatusInternalServerError)
		return
	}
	fmt.Printf("probe: wrote %s\n", path)
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"path": path})
	if meta.Reason == "exit" && p.exitAfter > 0 {
		// Let the response leave before the window goes away.
		time.AfterFunc(500*time.Millisecond, p.quitApp)
	}
}

// write stores one report: latest.json (atomic replace) and a timestamped
// copy. It returns the timestamped path. A clash within the same second gets
// a -2, -3, … suffix instead of overwriting.
func (p *probeSink) write(matchID string, body []byte, at time.Time) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := os.MkdirAll(p.dir, 0o755); err != nil {
		return "", err
	}
	stamped, err := createUniqueProbeFile(p.dir, at.Format("20060102-150405")+"-"+sanitizeProbeMatchID(matchID), body)
	if err != nil {
		return "", err
	}
	latest := filepath.Join(p.dir, "latest.json")
	tmp := latest + ".tmp"
	if err := os.WriteFile(tmp, body, 0o644); err != nil {
		return "", err
	}
	if err := os.Rename(tmp, latest); err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	return stamped, nil
}

// createUniqueProbeFile writes body to <dir>/<base>.json without overwriting:
// O_EXCL, then <base>-2.json, <base>-3.json, …
func createUniqueProbeFile(dir, base string, body []byte) (string, error) {
	for n := 1; ; n++ {
		name := base + ".json"
		if n > 1 {
			name = fmt.Sprintf("%s-%d.json", base, n)
		}
		path := filepath.Join(dir, name)
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		if _, err := f.Write(body); err != nil {
			_ = f.Close()
			return "", err
		}
		return path, f.Close()
	}
}

// sanitizeProbeMatchID keeps [A-Za-z0-9_-] (at most 40 bytes) so the id can
// never carry a path separator or a dot-dot. Empty after cleaning → "unknown".
func sanitizeProbeMatchID(id string) string {
	var b strings.Builder
	for i := 0; i < len(id) && b.Len() < 40; i++ {
		c := id[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '-', c == '_':
			b.WriteByte(c)
		}
	}
	if b.Len() == 0 {
		return "unknown"
	}
	return b.String()
}

func (p *probeSink) quitApp() {
	if p.quit != nil {
		p.quit()
	}
}
