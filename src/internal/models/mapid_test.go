package models

import "testing"

func TestMapID(t *testing.T) {
	cases := []struct {
		in, want string
	}{
		{"workshop/123456/de_mirage", "de_mirage"},
		{"workshop/1/de_dust2", "de_dust2"},
		{"de_mirage", "de_mirage"},
		{"", ""},
		{"/de_inferno", "de_inferno"},
		{"workshop/", ""},
		{"workshop/123456/", ""},
		{"a/b/de_nuke", "de_nuke"},
		{"DE_Mirage", "DE_Mirage"},
	}
	for _, c := range cases {
		if got := MapID(c.in); got != c.want {
			t.Errorf("MapID(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}
