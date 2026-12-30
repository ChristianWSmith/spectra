package extract

import "testing"

// TestConVarIntReadsOnlyCarriedIntegers: a convar the demo carries reads as its
// integer (a non-default value is honoured); an absent or non-integer convar is
// nil, so the caller stores unknown rather than a default.
func TestConVarIntReadsOnlyCarriedIntegers(t *testing.T) {
	cvars := map[string]string{"mp_maxrounds": " 30 ", "mp_starting_losses": "0", "mp_roundtime": "1.92"}

	if got := convarInt(cvars, "mp_maxrounds"); got == nil || *got != 30 {
		t.Errorf("mp_maxrounds = %v, want 30", got)
	}
	if got := convarInt(cvars, "mp_starting_losses"); got == nil || *got != 0 {
		t.Errorf("mp_starting_losses = %v, want 0", got)
	}
	if got := convarInt(cvars, "mp_roundtime"); got != nil {
		t.Errorf("non-integer convar = %v, want nil", *got)
	}
	if got := convarInt(cvars, "mp_c4timer"); got != nil {
		t.Errorf("absent convar = %v, want nil (no default)", *got)
	}
}
