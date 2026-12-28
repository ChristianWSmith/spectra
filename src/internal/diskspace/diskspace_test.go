package diskspace

import (
	"math"
	"testing"
)

// TestEnoughRefusesMoreThanTheDisk: an absurd need is refused on every platform that reports free space, and
// a zero need is always met.
func TestEnoughRefusesMoreThanTheDisk(t *testing.T) {
	dir := t.TempDir()
	if !Enough(dir, 0) {
		t.Error("a zero need must be met")
	}
	if _, err := Free(dir); err == nil && Enough(dir, math.MaxUint64/2) {
		t.Error("an absurd need must be refused when the free space is known")
	}
}
