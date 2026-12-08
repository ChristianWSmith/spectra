package main

import "testing"

// TestContentMapSupportCountsPoolAndConsultsInstallLast pins the notice rule:
// built-in or on disk is supported without the install; a pool map is supported
// (and reads as not extracted); anything else is a Spectra update. The pool is
// read at most once per call.
func TestContentMapSupportCountsPoolAndConsultsInstallLast(t *testing.T) {
	builtin := func(n string) bool { return n == "de_dust2" }
	onDisk := func(n string) bool { return n == "de_remembered" }
	reads := 0
	pool := func() []string { reads++; return []string{"de_zeta"} }
	supported := contentMapSupport(builtin, onDisk, pool)

	if !supported("de_dust2") || !supported("de_remembered") {
		t.Fatal("built-in or on-disk map reported unsupported")
	}
	if reads != 0 {
		t.Fatalf("install consulted %d times for built-in and on-disk maps, want 0", reads)
	}
	if !supported("de_zeta") {
		t.Fatal("pool map reported unsupported")
	}
	if supported("de_unknown") {
		t.Fatal("unknown map reported supported")
	}
	if reads != 1 {
		t.Fatalf("pool read %d times, want once", reads)
	}
}
