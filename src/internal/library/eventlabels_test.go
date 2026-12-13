package library

import (
	"testing"
)

// TestLabelGenericEventShapes covers the labeler's pure shapes without a
// store: team changes, unknown names (compact fallback), and garbage
// payloads (never an error).
func TestLabelGenericEventShapes(t *testing.T) {
	cases := []struct {
		name    string
		ev      string
		payload string
		wantWho string
		wantLbl string
	}{
		{"player_team full", "player_team", `{"name":"donk","oldteam":"2","team":"3"}`, "donk", "team 2 → 3"},
		{"player_team no old", "player_team", `{"name":"donk","team":"2"}`, "donk", "team → 2"},
		{"player_team no team", "player_team", `{"name":"donk","userid":4}`, "donk", "userid=4"},
		{"unknown name compact", "anything_goes", `{"userid":3,"weapon":"ak47"}`, "", "userid=3 weapon=ak47"},
		{"who keys stripped", "anything_goes", `{"name":"karrigan","userid":3}`, "karrigan", "userid=3"},
		{"garbage payload", "anything_goes", `not-json`, "", ""},
		{"empty payload", "anything_goes", ``, "", ""},
		{"non-object payload", "anything_goes", `[1,2]`, "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			who, lbl := LabelGenericEvent(tc.ev, tc.payload)
			if who != tc.wantWho || lbl != tc.wantLbl {
				t.Errorf("labelGenericEvent = (%q, %q), want (%q, %q)", who, lbl, tc.wantWho, tc.wantLbl)
			}
		})
	}
	// server_cvar never takes a player from the payload — "name" there is
	// the convar name.
	who, lbl := LabelGenericEvent("server_cvar", `{"name":"sv_cheats","value":"0"}`)
	if who != "" || lbl != "sv_cheats = 0" {
		t.Errorf("server_cvar label = (%q, %q), want (\"\", \"sv_cheats = 0\")", who, lbl)
	}
}
