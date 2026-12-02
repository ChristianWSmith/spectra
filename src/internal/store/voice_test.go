package store

import (
	"testing"
	"time"
)

func TestEncryptedMessagesScan(t *testing.T) {
	s := openMem(t)
	id := saveTestMatch(t, s, "/d/a.dem", "sha-enc", time.Now())
	em := testExtracted("sha-enc", time.Now())
	em.Match.EncryptedMessages = 42
	if err := s.SaveExtracted(id, em); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	m, err := s.GetMatch(id)
	if err != nil {
		t.Fatalf("GetMatch: %v", err)
	}
	if m.EncryptedMessages != 42 {
		t.Errorf("enc_messages = %d, want 42", m.EncryptedMessages)
	}
}
