package data

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestGuardDevWriteRefusal(t *testing.T) {
	personal := filepath.Join("/home/u", ".local", "share", appName)
	other := filepath.Join("/work/xdg", appName)

	cases := []struct {
		name        string
		inCheckout  bool
		xdgSet      bool
		resolved    string
		wantRefused bool
	}{
		{"checkout unset refused", true, false, personal, true},
		{"checkout unset with root elsewhere refused", true, false, other, true},
		{"checkout xdg set to non-default allowed", true, true, other, false},
		{"checkout xdg set to personal refused", true, true, personal, true},
		{"non-checkout unset allowed (installed app)", false, false, personal, false},
		{"non-checkout xdg set to personal allowed", false, true, personal, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := devWriteRefusal(tc.inCheckout, tc.xdgSet, tc.resolved, personal)
			if (err != nil) != tc.wantRefused {
				t.Fatalf("refused=%v, want %v (err=%v)", err != nil, tc.wantRefused, err)
			}
		})
	}
}

func TestGuardRefusalNamesPersonalPath(t *testing.T) {
	personal := filepath.Join("/home/u", ".local", "share", appName)
	err := devWriteRefusal(true, false, personal, personal)
	if err == nil {
		t.Fatal("expected refusal")
	}
	if !strings.Contains(err.Error(), personal) {
		t.Fatalf("error %q does not name the personal path %q", err, personal)
	}
}

func TestPersonalRootDataRoot(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", "/tmp/not-personal-xdg")
	// os.UserHomeDir reads HOME on Unix and USERPROFILE on Windows.
	home := filepath.Join(t.TempDir(), "u")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	got, err := PersonalRoot()
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(home, ".local", "share", "spectra")
	if got != want {
		t.Fatalf("PersonalRoot()=%q, want %q", got, want)
	}
}
