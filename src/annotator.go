package main

import (
	"crypto/rand"
	"errors"
	"fmt"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/wailsapp/wails/v3/pkg/services/kvstore"
)

// The annotator identity is this install's: a v4 UUID created on first need and a nickname
// the owner types, both kept in the prefs (prefs.go). The UUID is what annotation documents
// are keyed by, so it must never change once made; the nickname is only a label.

// annotatorNicknameMax caps the nickname in runes after trimming.
const annotatorNicknameMax = 32

// annotatorMu makes the first creation of the UUID atomic within this process: two concurrent
// first calls must read back the same UUID, never two.
var annotatorMu sync.Mutex

// AnnotatorIdentity is the install's annotator identity as the frontend and the annotation
// service read it.
type AnnotatorIdentity struct {
	UUID     string `json:"uuid"`
	Nickname string `json:"nickname"`
}

// annotatorUUID returns the install's annotator UUID, creating and storing it on first need.
func annotatorUUID(kvs *kvstore.KVStoreService) (string, error) {
	annotatorMu.Lock()
	defer annotatorMu.Unlock()
	if id, _ := kvs.Get(prefsAnnotatorUUIDKey).(string); id != "" {
		return id, nil
	}
	id, err := newUUIDv4()
	if err != nil {
		return "", fmt.Errorf("couldn't create the annotator id: %w", err)
	}
	if err := kvs.Set(prefsAnnotatorUUIDKey, id); err != nil {
		return "", fmt.Errorf("couldn't save the annotator id: %w", err)
	}
	return id, nil
}

// annotatorNickname returns the stored nickname ("" when none was set).
func annotatorNickname(kvs *kvstore.KVStoreService) string {
	name, _ := kvs.Get(prefsAnnotatorNicknameKey).(string)
	return name
}

// errNicknameEmpty and errNicknameControl are the player-facing refusals of SetAnnotatorNickname.
//
//nolint:staticcheck // ST1005: the sentences are shown to the user as written
var (
	errNicknameEmpty   = errors.New("Enter a nickname for your annotations.")
	errNicknameControl = errors.New("A nickname cannot contain control characters.")
)

// cleanNickname trims the nickname, refuses control characters and caps the length. A
// nickname that is empty after trimming is refused.
func cleanNickname(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", errNicknameEmpty
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return "", errNicknameControl
		}
	}
	if utf8.RuneCountInString(name) > annotatorNicknameMax {
		name = string([]rune(name)[:annotatorNicknameMax])
	}
	return name, nil
}

// setAnnotatorNickname stores the nickname the annotations are signed with and returns the
// value as stored (trimmed and capped).
func setAnnotatorNickname(kvs *kvstore.KVStoreService, name string) (string, error) {
	clean, err := cleanNickname(name)
	if err != nil {
		return "", err
	}
	if err := kvs.Set(prefsAnnotatorNicknameKey, clean); err != nil {
		return "", fmt.Errorf("couldn't save the nickname: %w", err)
	}
	return clean, nil
}

// newUUIDv4 returns a random RFC 4122 version 4 UUID in its 8-4-4-4-12 text form.
func newUUIDv4() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]), nil
}

// GetAnnotatorIdentity returns this install's annotator UUID and nickname. The UUID is created
// on the first call.
func (s *AppService) GetAnnotatorIdentity() (AnnotatorIdentity, error) {
	id, err := annotatorUUID(s.kvs)
	if err != nil {
		return AnnotatorIdentity{}, err
	}
	return AnnotatorIdentity{UUID: id, Nickname: annotatorNickname(s.kvs)}, nil
}

// SetAnnotatorNickname stores the nickname and returns it as stored.
func (s *AppService) SetAnnotatorNickname(name string) (string, error) {
	return setAnnotatorNickname(s.kvs, name)
}
