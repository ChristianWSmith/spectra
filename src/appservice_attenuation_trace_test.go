package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAttenuationTraceGate(t *testing.T) {
	t.Setenv(attenuationTraceEnv, "")
	if attenuationTraceOn() {
		t.Fatal("trace on with the env var unset")
	}
	t.Setenv(attenuationTraceEnv, "0")
	if attenuationTraceOn() {
		t.Fatal("trace on with SPECTRA_TRACE_ATTENUATION=0")
	}
	t.Setenv(attenuationTraceEnv, "1")
	if !attenuationTraceOn() {
		t.Fatal("trace off with SPECTRA_TRACE_ATTENUATION=1")
	}
}

func TestAppendAttenuationTrace(t *testing.T) {
	dir := t.TempDir()
	if err := appendAttenuationTrace(dir, "settings.mount mode=off"); err != nil {
		t.Fatal(err)
	}
	if err := appendAttenuationTrace(dir, "settings.click write=attenuated"); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, attenuationTraceFile))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
	if len(lines) != 2 || !strings.HasSuffix(lines[0], " settings.mount mode=off") || !strings.HasSuffix(lines[1], " settings.click write=attenuated") {
		t.Fatalf("unexpected trace content:\n%s", b)
	}
}
