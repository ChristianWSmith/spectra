package store

import (
	"strings"
	"testing"
)

func TestReadOnlyAddressKeepsTheDriveOutOfTheAuthority(t *testing.T) {
	for path, want := range map[string]string{
		"/home/a b/spectra.db":     "file:///home/a%20b/spectra.db?",
		"C:/Users/a b/spectra.db":  "file:///C:/Users/a%20b/spectra.db?",
		"//server/data/spectra.db": "file:////server/data/spectra.db?",
	} {
		if got := roDSN(path); !strings.HasPrefix(got, want) {
			t.Errorf("roDSN(%q) = %q, want prefix %q", path, got, want)
		}
	}
}
