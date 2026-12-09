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
