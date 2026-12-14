package doorrule

import (
	"reflect"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/encounter"
)

// A deletion is a destruction: its span runs to the door's next observed run.
func TestDeriveGoneClosesAtNextRun(t *testing.T) {
	f := Facts{EndTick: 300, Tracks: []Track{{
		Runs:   []encounter.DoorRun{{Start: 100, End: 110}, {Start: 200, End: 210}},
		Events: []Event{{Tick: 120, Kind: Absent}},
	}}}
	got := Derive(f)[0].Gone
	want := []encounter.DoorSpan{{Start: 120, End: 200}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Gone = %v, want %v", got, want)
	}
}

// A model handle away from the creation baseline is damage until it returns.
func TestDeriveDamageReturnsToBaseline(t *testing.T) {
	f := Facts{EndTick: 300, Tracks: []Track{{
		Events: []Event{
			{Tick: 100, Kind: Model, Handle: 7, First: true},
			{Tick: 150, Kind: Model, Handle: 9},
			{Tick: 160, Kind: Model, Handle: 7},
		},
	}}}
	got := Derive(f)[0].Damaged
	want := []encounter.DoorSpan{{Start: 150, End: 160}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Damaged = %v, want %v", got, want)
	}
}

// Two deletions just after a round end are that round's teardown: both are
// churn. A lone deletion there is one door going and stays.
func TestDeriveTeardownNeedsTwoDoors(t *testing.T) {
	pair := Facts{EndTick: 2000, Ends: []int{1000}, Tracks: []Track{
		{Events: []Event{{Tick: 1010, Kind: Absent}}},
		{Events: []Event{{Tick: 1020, Kind: Absent}}},
	}}
	for i, tr := range Derive(pair) {
		if len(tr.Gone) != 0 {
			t.Fatalf("track %d: teardown deletion kept: %v", i, tr.Gone)
		}
	}
	lone := Facts{EndTick: 2000, Ends: []int{1000}, Tracks: []Track{
		{Events: []Event{{Tick: 1010, Kind: Absent}}},
	}}
	got := Derive(lone)[0].Gone
	want := []encounter.DoorSpan{{Start: 1010, End: 2001}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("lone Gone = %v, want %v", got, want)
	}
}
