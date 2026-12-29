package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// probeArm performs the replay-open handshake (GET /api/probe/config).
func probeArm(t *testing.T, p *probeSink) {
	t.Helper()
	w := httptest.NewRecorder()
	p.serve(w, httptest.NewRequest(http.MethodGet, "/api/probe/config", nil), "config")
	if w.Code != http.StatusOK {
		t.Fatalf("config: status %d", w.Code)
	}
}

func probePost(p *probeSink, body []byte) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/api/probe/report", bytes.NewReader(body))
	p.serve(w, r, "report")
	return w
}

func TestProbeSinkWritesLatestAndTimestamped(t *testing.T) {
	dir := t.TempDir()
	p := newProbeSink(filepath.Join(dir, "probe"), 0)
	probeArm(t, p)

	body := []byte(`{"schema":1,"reason":"10s","matchId":"12/../../evil","summary":{}}`)
	w := probePost(p, body)
	if w.Code != http.StatusOK {
		t.Fatalf("report: status %d body %q", w.Code, w.Body.String())
	}

	latest, err := os.ReadFile(filepath.Join(dir, "probe", "latest.json"))
	if err != nil {
		t.Fatalf("latest.json: %v", err)
	}
	if !bytes.Equal(latest, body) {
		t.Fatalf("latest.json = %q, want the posted body", latest)
	}

	entries, err := os.ReadDir(filepath.Join(dir, "probe"))
	if err != nil {
		t.Fatal(err)
	}
	var stamped []string
	for _, e := range entries {
		if e.Name() != "latest.json" {
			stamped = append(stamped, e.Name())
		}
	}
	if len(stamped) != 1 {
		t.Fatalf("want one timestamped copy, got %v", stamped)
	}
	// The match id is sanitized: no separators, no dot-dot survive into the name.
	name := stamped[0]
	if !strings.HasSuffix(name, "-12evil.json") {
		t.Fatalf("timestamped name %q: match id not sanitized to 12evil", name)
	}
	if _, err := time.Parse("20060102-150405", strings.TrimSuffix(name, "-12evil.json")); err != nil {
		t.Fatalf("timestamped name %q has no YYYYmmdd-HHMMSS stamp: %v", name, err)
	}
	if !json.Valid(latest) {
		t.Fatal("latest.json is not JSON")
	}
}

func TestProbeSinkSameSecondDoesNotOverwrite(t *testing.T) {
	dir := t.TempDir()
	p := newProbeSink(dir, 0)
	at := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	a, err := p.write("7", []byte(`{"n":1}`), at)
	if err != nil {
		t.Fatal(err)
	}
	b, err := p.write("7", []byte(`{"n":2}`), at)
	if err != nil {
		t.Fatal(err)
	}
	if a == b {
		t.Fatalf("two writes in one second returned the same path %s", a)
	}
	if got, _ := os.ReadFile(a); string(got) != `{"n":1}` {
		t.Fatalf("first copy overwritten: %q", got)
	}
}

func TestProbeSinkRejectsOversizeBody(t *testing.T) {
	dir := t.TempDir()
	p := newProbeSink(filepath.Join(dir, "probe"), 0)
	probeArm(t, p)
	big := []byte(`{"matchId":"1","pad":"` + strings.Repeat("x", probeReportMaxBytes) + `"}`)
	w := probePost(p, big)
	if w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversize: status %d, want 413", w.Code)
	}
	if _, err := os.Stat(filepath.Join(dir, "probe")); !os.IsNotExist(err) {
		t.Fatalf("oversize body wrote a probe dir (err %v)", err)
	}
}

func TestProbeSinkRefusesUnarmedAndBadInput(t *testing.T) {
	dir := t.TempDir()
	p := newProbeSink(filepath.Join(dir, "probe"), 0)
	if w := probePost(p, []byte(`{}`)); w.Code != http.StatusConflict {
		t.Fatalf("unarmed report: status %d, want 409", w.Code)
	}
	probeArm(t, p)
	if w := probePost(p, []byte(`not json`)); w.Code != http.StatusBadRequest {
		t.Fatalf("non-JSON: status %d, want 400", w.Code)
	}
	w := httptest.NewRecorder()
	p.serve(w, httptest.NewRequest(http.MethodGet, "/api/probe/report", nil), "report")
	if w.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET report: status %d, want 405", w.Code)
	}
	w = httptest.NewRecorder()
	p.serve(w, httptest.NewRequest(http.MethodGet, "/api/probe/nope", nil), "nope")
	if w.Code != http.StatusNotFound {
		t.Fatalf("unknown route: status %d, want 404", w.Code)
	}
}

func TestSanitizeProbeMatchID(t *testing.T) {
	cases := map[string]string{
		"12":                     "12",
		"abc_DEF-9":              "abc_DEF-9",
		"../../etc":              "etc",
		"a/b\\c.d":               "abcd",
		"":                       "unknown",
		"..":                     "unknown",
		"  ":                     "unknown",
		strings.Repeat("z", 100): strings.Repeat("z", 40),
	}
	for in, want := range cases {
		if got := sanitizeProbeMatchID(in); got != want {
			t.Errorf("sanitizeProbeMatchID(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestProbeExitAfterFromEnv(t *testing.T) {
	cases := map[string]int{"": 0, "20": 20, "0": 0, "-3": 0, "x": 0}
	for in, want := range cases {
		t.Setenv(probeSinkEnv, in)
		if got := probeExitAfterFromEnv(); got != want {
			t.Errorf("%s=%q: got %d, want %d", probeSinkEnv, in, got, want)
		}
	}
}

func TestProbeSinkExitReportQuits(t *testing.T) {
	dir := t.TempDir()
	quit := make(chan struct{}, 1)
	p := newProbeSink(filepath.Join(dir, "probe"), 5)
	p.quit = func() {
		select {
		case quit <- struct{}{}:
		default:
		}
	}
	probeArm(t, p)
	if w := probePost(p, []byte(`{"reason":"10s","matchId":"1"}`)); w.Code != http.StatusOK {
		t.Fatalf("10s report: status %d", w.Code)
	}
	select {
	case <-quit:
		t.Fatal("a non-exit report must not quit the app")
	case <-time.After(700 * time.Millisecond):
	}
	if w := probePost(p, []byte(`{"reason":"exit","matchId":"1"}`)); w.Code != http.StatusOK {
		t.Fatalf("exit report: status %d", w.Code)
	}
	select {
	case <-quit:
	case <-time.After(3 * time.Second):
		t.Fatal("exit report did not quit the app")
	}
	if p.backstop == nil {
		t.Fatal("config with exitAfter > 0 must arm the backstop")
	}
	p.backstop.Stop()
}

func TestProbeNavFromEnv(t *testing.T) {
	cases := map[string]string{
		"":                   "",
		"   ":                "",
		"/replay/7":          "",
		"#":                  "",
		"#/replay/7":         "#/replay/7",
		"#/replay/7\x01":     "",
		"#/replay/7?probe=1": "#/replay/7?probe=1",
	}
	for in, want := range cases {
		t.Setenv(probeNavEnv, in)
		if got := probeNavFromEnv(); got != want {
			t.Errorf("probeNavFromEnv(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestProbeSinkNavRoute(t *testing.T) {
	p := newProbeSink(t.TempDir(), 0)
	p.navHash = "#/replay/7"
	w := httptest.NewRecorder()
	p.serve(w, httptest.NewRequest(http.MethodGet, "/api/probe/nav", nil), "nav")
	if w.Code != http.StatusOK {
		t.Fatalf("nav status %d", w.Code)
	}
	var got map[string]string
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || got["hash"] != "#/replay/7" {
		t.Fatalf("nav body %q (%v)", w.Body.String(), err)
	}
	// The nav route arms nothing: a report is still refused.
	w = httptest.NewRecorder()
	p.serve(w, httptest.NewRequest(http.MethodPost, "/api/probe/report", strings.NewReader(`{"matchId":1}`)), "report")
	if w.Code != http.StatusConflict {
		t.Fatalf("report after nav only: status %d, want 409", w.Code)
	}
}

func TestWindowStartState(t *testing.T) {
	if windowStartState("1") != application.WindowStateFullscreen {
		t.Error(`"1" should start fullscreen`)
	}
	for _, v := range []string{"", "0", "true", "yes"} {
		if windowStartState(v) != application.WindowStateNormal {
			t.Errorf("%q should keep the normal start state", v)
		}
	}
}

func TestProbeCloseReopenFromEnv(t *testing.T) {
	cases := map[string][2]int{
		"":         {0, 0},
		"8,15":     {8, 15},
		" 8 , 15 ": {8, 15},
		"15,8":     {0, 0},
		"8":        {0, 0},
		"0,5":      {0, 0},
		"a,b":      {0, 0},
		"8,15,20":  {0, 0},
	}
	for in, want := range cases {
		t.Setenv(probeCloseReopenEnv, in)
		c, r := probeCloseReopenFromEnv()
		if [2]int{c, r} != want {
			t.Errorf("probeCloseReopenFromEnv(%q) = %d,%d want %d,%d", in, c, r, want[0], want[1])
		}
	}
}

func TestProbeSwitchFromEnv(t *testing.T) {
	cases := map[string]string{
		"":                      "",
		"7":                     "7",
		" 1234 ":                "1234",
		"7a":                    "",
		"-7":                    "",
		"1,2":                   "",
		"#/match":               "",
		"123456789012345678901": "",
	}
	for in, want := range cases {
		t.Setenv(probeSwitchEnv, in)
		if got := probeSwitchFromEnv(); got != want {
			t.Errorf("probeSwitchFromEnv(%q) = %q, want %q", in, got, want)
		}
	}
}

// The digit gate is strict: only ASCII decimal digits (after trimming spaces),
// at most 20 of them. Anything else leaves the switch sequence off.
func TestProbeSwitchDigitGate(t *testing.T) {
	cases := map[string]string{
		"1x":                    "",
		"x1":                    "",
		"1 2":                   "",
		"\u0663":                "", // Arabic-Indic digit three
		"12345678901234567890":  "12345678901234567890",
		"12345678901234567890 ": "12345678901234567890",
	}
	for in, want := range cases {
		t.Setenv(probeSwitchEnv, in)
		if got := probeSwitchFromEnv(); got != want {
			t.Errorf("probeSwitchFromEnv(%q) = %q, want %q", in, got, want)
		}
	}
}

// Unset is off too: the env var is absent, not merely empty.
func TestProbeSwitchFromEnvUnset(t *testing.T) {
	t.Setenv(probeSwitchEnv, "7")
	if err := os.Unsetenv(probeSwitchEnv); err != nil {
		t.Fatalf("unset: %v", err)
	}
	if got := probeSwitchFromEnv(); got != "" {
		t.Errorf("unset probeSwitchFromEnv() = %q, want empty", got)
	}
}

// With the sequence off the route answers an empty match id (the driver's
// parseSwitchCfg turns that into null, so nothing runs).
func TestProbeSinkSwitchRouteOff(t *testing.T) {
	p := newProbeSink(t.TempDir(), 0)
	w := httptest.NewRecorder()
	p.serve(w, httptest.NewRequest(http.MethodGet, "/api/probe/switch", nil), "switch")
	var got map[string]string
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &got) != nil || got["matchId"] != "" {
		t.Fatalf("off switch body %q (status %d)", w.Body.String(), w.Code)
	}
}

func TestProbeSinkSwitchRoute(t *testing.T) {
	p := newProbeSink(t.TempDir(), 0)
	p.switchID = "7"
	w := httptest.NewRecorder()
	p.serve(w, httptest.NewRequest(http.MethodGet, "/api/probe/switch", nil), "switch")
	var got map[string]string
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got["matchId"] != "7" {
		t.Errorf("matchId = %q, want 7", got["matchId"])
	}
	// The route only reads: it must not arm the sink.
	p.mu.Lock()
	armed := p.armed
	p.mu.Unlock()
	if armed {
		t.Error("switch route armed the sink")
	}
	w = httptest.NewRecorder()
	p.serve(w, httptest.NewRequest(http.MethodPost, "/api/probe/switch", nil), "switch")
	if w.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST status = %d, want 405", w.Code)
	}
}

func TestProbeSinkCycleRoute(t *testing.T) {
	p := newProbeSink(t.TempDir(), 0)
	p.closeAt, p.reopenAt = 8, 15
	w := httptest.NewRecorder()
	p.serve(w, httptest.NewRequest(http.MethodGet, "/api/probe/cycle", nil), "cycle")
	var got map[string]int
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &got) != nil ||
		got["closeAfterSec"] != 8 || got["reopenAfterSec"] != 15 {
		t.Fatalf("cycle body %q (status %d)", w.Body.String(), w.Code)
	}
}

// The export probe input: the Go side owns the JSON object, the digits-only
// matchId and the absolute .mp4 dest; everything else is the frontend's.
// probeDestJSON is an absolute destination in dir as a JSON string. "/tmp/x"
// is not absolute on Windows, so the test builds the path the OS would call
// absolute.
func probeDestJSON(t *testing.T, dir, name string) string {
	t.Helper()
	b, err := json.Marshal(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// probeExportJSON is a probe export object with the given matchId JSON
// value and an absolute dest in dir.
func probeExportJSON(t *testing.T, matchID, dir, name string) string {
	t.Helper()
	return `{"matchId":` + matchID + `,"dest":` + probeDestJSON(t, dir, name) + `}`
}

func TestValidateProbeExport(t *testing.T) {
	dir := t.TempDir()
	cases := map[string]struct {
		in  string
		bad bool
	}{
		"valid mp4":     {probeExportJSON(t, `"123"`, dir, "out.mp4"), false},
		"webm refused":  {probeExportJSON(t, `"123"`, dir, "out.webm"), true},
		"numeric id":    {probeExportJSON(t, `123`, dir, "out.MP4"), false},
		"bad JSON":      {`{"matchId":`, true},
		"missing dest":  {`{"matchId":"123"}`, true},
		"relative dest": {`{"matchId":"123","dest":"out.mp4"}`, true},
		"other ext":     {probeExportJSON(t, `"123"`, dir, "out.mkv"), true},
		"no ext":        {probeExportJSON(t, `"123"`, dir, "out"), true},
		"bad match id":  {probeExportJSON(t, `"12a"`, dir, "out.mp4"), true},
		"empty match":   {`{"dest":` + probeDestJSON(t, dir, "out.mp4") + `}`, true},
	}
	for name, c := range cases {
		err := validateProbeExport([]byte(c.in))
		if c.bad && err == nil {
			t.Errorf("%s: accepted, want refused", name)
		}
		if !c.bad && err != nil {
			t.Errorf("%s: refused: %v", name, err)
		}
	}
}

func TestProbeExportFromEnv(t *testing.T) {
	dir := t.TempDir()
	t.Setenv(probeExportEnv, "")
	if got := probeExportFromEnv(); got != nil {
		t.Errorf("unset: got %q, want nil", got)
	}
	t.Setenv(probeExportEnv, probeExportJSON(t, `"7"`, dir, "a.mp4"))
	if got := probeExportFromEnv(); got == nil {
		t.Error("inline JSON refused")
	}
	t.Setenv(probeExportEnv, `{"matchId":"7","dest":"rel.mp4"}`)
	if got := probeExportFromEnv(); got != nil {
		t.Error("relative dest accepted from env")
	}
	file := filepath.Join(t.TempDir(), "probe.json")
	if err := os.WriteFile(file, []byte(probeExportJSON(t, `"7"`, dir, "a.mp4")), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv(probeExportEnv, file)
	if got := probeExportFromEnv(); got == nil {
		t.Error("file path refused")
	}
}

func TestProbeSinkExportRoutes(t *testing.T) {
	p := newProbeSink(t.TempDir(), 0)
	w := httptest.NewRecorder()
	p.serve(w, httptest.NewRequest(http.MethodGet, "/api/probe/export", nil), "export")
	if got := strings.TrimSpace(w.Body.String()); got != "null" {
		t.Errorf("unset GET = %q, want null", got)
	}
	w = httptest.NewRecorder()
	p.serve(w, httptest.NewRequest(http.MethodPost, "/api/probe/export-result", strings.NewReader(`{"state":"done"}`)), "export-result")
	if w.Code != http.StatusConflict {
		t.Errorf("result without a probe = %d, want 409", w.Code)
	}
	p.export = []byte(`{"matchId":"7","dest":"/tmp/a.mp4"}`)
	w = httptest.NewRecorder()
	p.serve(w, httptest.NewRequest(http.MethodGet, "/api/probe/export", nil), "export")
	if w.Body.String() != string(p.export) {
		t.Errorf("GET = %q, want the input", w.Body.String())
	}
	w = httptest.NewRecorder()
	p.serve(w, httptest.NewRequest(http.MethodPost, "/api/probe/export-result", strings.NewReader(`{"state":"done","dest":"/tmp/a.mp4"}`)), "export-result")
	if w.Code != http.StatusNoContent {
		t.Errorf("result = %d, want 204", w.Code)
	}
}
