package main

import (
	"regexp"
	"strings"
	"sync"
	"testing"
)

var uuidV4 = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

// TestAnnotatorUUIDIsCreatedOnceAndStable pins the id: the first call makes a v4 UUID and stores
// it, every later call returns the same one, and a fresh prefs file (a new install) gets its own.
func TestAnnotatorUUIDIsCreatedOnceAndStable(t *testing.T) {
	kvs := testPrefs(t)
	first, err := annotatorUUID(kvs)
	if err != nil {
		t.Fatalf("annotatorUUID: %v", err)
	}
	if !uuidV4.MatchString(first) {
		t.Fatalf("annotator id %q is not a v4 UUID", first)
	}
	for i := 0; i < 3; i++ {
		again, err := annotatorUUID(kvs)
		if err != nil || again != first {
			t.Fatalf("annotatorUUID again = %q, %v; want %q", again, err, first)
		}
	}
	other, err := annotatorUUID(testPrefs(t))
	if err != nil {
		t.Fatalf("annotatorUUID on another install: %v", err)
	}
	if other == first {
		t.Errorf("two installs got the same annotator id %q", first)
	}
}

// TestAnnotatorUUIDRaceSafe runs many first calls at once on one prefs store: every caller must
// read back the same UUID, and only one may have been created.
func TestAnnotatorUUIDRaceSafe(t *testing.T) {
	kvs := testPrefs(t)
	const callers = 16
	ids := make([]string, callers)
	errs := make([]error, callers)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < callers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			ids[i], errs[i] = annotatorUUID(kvs)
		}(i)
	}
	close(start)
	wg.Wait()
	for i := range ids {
		if errs[i] != nil {
			t.Fatalf("caller %d: %v", i, errs[i])
		}
		if ids[i] != ids[0] {
			t.Fatalf("caller %d got %q, caller 0 got %q: the first creation was not atomic", i, ids[i], ids[0])
		}
	}
}

// TestAnnotatorNicknameIsCleaned pins the nickname rules: trimmed, capped in runes, control
// characters refused, and an empty name refused (the stored value stays as it was).
func TestAnnotatorNicknameIsCleaned(t *testing.T) {
	kvs := testPrefs(t)
	if got := annotatorNickname(kvs); got != "" {
		t.Fatalf("nickname before any set = %q, want empty", got)
	}
	got, err := setAnnotatorNickname(kvs, "  Coach Bo  ")
	if err != nil || got != "Coach Bo" || annotatorNickname(kvs) != "Coach Bo" {
		t.Fatalf("set trimmed = %q, %v (stored %q); want Coach Bo", got, err, annotatorNickname(kvs))
	}
	long := strings.Repeat("é", annotatorNicknameMax+8)
	got, err = setAnnotatorNickname(kvs, long)
	if err != nil {
		t.Fatalf("set long: %v", err)
	}
	if n := len([]rune(got)); n != annotatorNicknameMax {
		t.Errorf("capped nickname has %d runes, want %d", n, annotatorNicknameMax)
	}
	for _, bad := range []string{"   ", "", "tab\there", "line\nbreak", "bell\x07"} {
		if _, err := setAnnotatorNickname(kvs, bad); err == nil {
			t.Errorf("nickname %q was accepted, want a refusal", bad)
		}
	}
	if annotatorNickname(kvs) != strings.Repeat("é", annotatorNicknameMax) {
		t.Errorf("a refused nickname changed the stored one to %q", annotatorNickname(kvs))
	}
}

// TestAnnotatorIdentityService pins the two service methods the annotation service builds on:
// the read creates the UUID and returns the nickname, the write returns the stored value.
func TestAnnotatorIdentityService(t *testing.T) {
	svc := &AppService{kvs: testPrefs(t)}
	id, err := svc.GetAnnotatorIdentity()
	if err != nil || !uuidV4.MatchString(id.UUID) || id.Nickname != "" {
		t.Fatalf("GetAnnotatorIdentity = %+v, %v; want a UUID and no nickname", id, err)
	}
	name, err := svc.SetAnnotatorNickname(" Ann ")
	if err != nil || name != "Ann" {
		t.Fatalf("SetAnnotatorNickname = %q, %v; want Ann", name, err)
	}
	after, err := svc.GetAnnotatorIdentity()
	if err != nil || after.UUID != id.UUID || after.Nickname != "Ann" {
		t.Fatalf("GetAnnotatorIdentity after set = %+v, %v; want the same UUID and Ann", after, err)
	}
}

// TestAnnotatorNicknameRefusalsAreNotes pins the player-facing sentences of the nickname refusals:
// the word is notes, and the frontend shows them as the binding passes them through.
func TestAnnotatorNicknameRefusalsAreNotes(t *testing.T) {
	kvs := testPrefs(t)
	if _, err := setAnnotatorNickname(kvs, "   "); err == nil || err.Error() != "Enter a nickname for your notes." {
		t.Errorf("empty nickname error = %v; want the notes sentence", err)
	}
	if _, err := setAnnotatorNickname(kvs, "a\x01b"); err == nil || err.Error() != "A nickname cannot contain control characters." {
		t.Errorf("control nickname error = %v; want the control sentence", err)
	}
}
