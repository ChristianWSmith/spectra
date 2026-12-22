package library

import "testing"

// itemLandCategory carries an item_land row's category (detail_json category)
// into rows.json's weapon column; a missing or malformed payload reads "" so
// the frontend plays nothing for the row rather than a guessed group.
func TestItemLandCategory(t *testing.T) {
	cases := map[string]string{
		`{"entity":12,"soundevent":"weapon.Rifle.Impact","category":"Rifle"}`: "Rifle",
		`{"category":"HEGrenade"}`: "HEGrenade",
		`{"entity":3}`:             "",
		`not json`:                 "",
		``:                         "",
	}
	for detail, want := range cases {
		if got := itemLandCategory(detail); got != want {
			t.Errorf("itemLandCategory(%q) = %q, want %q", detail, got, want)
		}
	}
}
