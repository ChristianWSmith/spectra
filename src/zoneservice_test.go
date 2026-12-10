package main

import (
	"reflect"
	"testing"
)

// TestZoneOriginFilter: "" is every origin, "none" is the empty set, and only canonical subsets
// (in extracted,user,plugin order, no repeats) are accepted.
func TestZoneOriginFilter(t *testing.T) {
	if got, err := zoneOriginFilter(""); err != nil || got != nil {
		t.Fatalf("all: %v, %v", got, err)
	}
	if got, err := zoneOriginFilter("none"); err != nil || got == nil || len(got) != 0 {
		t.Fatalf("none: %v, %v", got, err)
	}
	if got, err := zoneOriginFilter("extracted,plugin"); err != nil || !reflect.DeepEqual(got, []string{"extracted", "plugin"}) {
		t.Fatalf("subset: %v, %v", got, err)
	}
	for _, bad := range []string{"plugin,extracted", "user,user", "builtin", "user,", ",user"} {
		if _, err := zoneOriginFilter(bad); err == nil {
			t.Errorf("%q accepted, want refused", bad)
		}
	}
}
