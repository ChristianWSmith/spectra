package store

import (
	"testing"
)

// The per-tenant Manual-mode reader tests (write-back plan 6): each
// Derived tenant's write no longer waits for its commit, so each test
// shows that tenant's reader SEEING the write through the read fence —
// in Manual mode nothing applies until a fence drives it, and the
// reader's fence is what drives it here.

// TestRecordAvatarRequestReadsThroughFence: the due-check (the avatar
// fetcher's reader) sees a request stamp that returned before its
// commit. The due-check is asked with a cutoff BEFORE the stamped time:
// it lists the player only while no stamp at or before the cutoff is on
// record, so an empty answer is exactly "the stamp landed".
func TestRecordAvatarRequestReadsThroughFence(t *testing.T) {
	ManualWriteback(t)
	s := mustOpenMemory(t)
	id, err := s.CreateMatchRow("/d/fence-avatar.dem", "sha-fence-avatar", 1)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	// The row's save ends at the acknowledgement; this direct INSERT bypasses the
	// writer's queue, so settle it first (the FK needs the row to exist).
	settlePendingOps(t, s)
	if _, err := s.db.Exec(`INSERT INTO players (match_id, steam_id, name, is_bot) VALUES (?, '76561198000000009', 'f', 0)`, id); err != nil {
		t.Fatalf("players: %v", err)
	}
	const steam = "76561198000000009"
	if err := s.RecordAvatarRequest(steam, 100, "ok"); err != nil {
		t.Fatalf("RecordAvatarRequest: %v", err)
	}
	due, err := s.AvatarSteamIDsDue(id, 50) // fences player_avatars
	if err != nil {
		t.Fatalf("AvatarSteamIDsDue: %v", err)
	}
	if len(due) != 0 {
		t.Fatalf("due players with a stamp after the cutoff = %v, want none (the stamp landed)", due)
	}
	due, err = s.AvatarSteamIDsDue(id, 200)
	if err != nil {
		t.Fatalf("AvatarSteamIDsDue(after): %v", err)
	}
	if len(due) != 1 || due[0] != steam {
		t.Fatalf("due players before the stamp time = %v, want the one player", due)
	}
}
