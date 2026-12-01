package store

import (
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// TestAvatarSteamIDsDueFiltersBotsAndRecentRequests: the due list holds the
// match's human players with no request, or a request at or before the cutoff;
// a bot and a recent request are left out.
func TestAvatarSteamIDsDueFiltersBotsAndRecentRequests(t *testing.T) {
	st, err := Open(":memory:")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = st.Close() }()
	id, err := st.CreateMatchRow("/demos/a.dem", "sha-due", 1)
	if err != nil {
		t.Fatal(err)
	}
	players := []models.Player{
		{SteamID: "76561198000000001", Name: "fresh"},
		{SteamID: "76561198000000002", Name: "old"},
		{SteamID: "76561198000000003", Name: "recent"},
		{SteamID: "76561198000000004", Name: "bot", IsBot: true},
	}
	if err := st.SaveExtracted(id, &models.ExtractedMatch{Match: models.Match{ID: id, Map: "de_test"}, Players: players}); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	const cutoff = 1000
	if err := st.RecordAvatarRequest("76561198000000002", cutoff-1, "ok"); err != nil {
		t.Fatal(err)
	}
	if err := st.RecordAvatarRequest("76561198000000003", cutoff+1, "failed"); err != nil {
		t.Fatal(err)
	}
	due, err := st.AvatarSteamIDsDue(id, cutoff)
	if err != nil {
		t.Fatalf("AvatarSteamIDsDue: %v", err)
	}
	want := []string{"76561198000000001", "76561198000000002"}
	if len(due) != len(want) || due[0] != want[0] || due[1] != want[1] {
		t.Fatalf("due = %v, want %v", due, want)
	}
	at, status, ok, err := st.AvatarRequest("76561198000000003")
	if err != nil || !ok || at != cutoff+1 || status != "failed" {
		t.Fatalf("AvatarRequest = %d, %q, %v, %v", at, status, ok, err)
	}
}
