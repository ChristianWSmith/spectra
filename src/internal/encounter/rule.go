package encounter

import (
	"fmt"
	"strings"
)

// Timeline holds the method-independent timeline rules applied to a built
// window set (ApplyTimeline): the minimum visible duration in ticks, the gap
// tolerance in invisible ticks and the maximum distance in world units. Each
// is off at 0; the zero Timeline is the identity (no rules).
type Timeline struct {
	MinTicks    int
	GapTicks    int
	MaxDistance int
}

// Canonical is the fingerprint text of the timeline rules.
func (t Timeline) Canonical() string {
	return fmt.Sprintf("timeline min=%d gap=%d max=%d", t.MinTicks, t.GapTicks, t.MaxDistance)
}

// Check reports an error for a timeline rule outside its domain: every value
// is a count of ticks or units, so none may be negative.
func (t Timeline) Check() error {
	if t.MinTicks < 0 || t.GapTicks < 0 || t.MaxDistance < 0 {
		return fmt.Errorf("encounter: timeline rules %s have a negative value", t.Canonical())
	}
	return nil
}

// RuleCanonical is the encounter build rule's identity text: the sampling
// method and its parameters, then the timeline rules. It is the fingerprint
// text. The default rule is DefaultRuleCanonical.
func RuleCanonical(m Sampler, t Timeline) string {
	if m == nil {
		m = DefaultSampler()
	}
	var b strings.Builder
	fmt.Fprintf(&b, "method=%s;", m.ID())
	if p := m.Params(); p != "" {
		fmt.Fprintf(&b, "params=%s;", p)
	}
	b.WriteString(t.Canonical())
	return b.String()
}

// RuleText is the canonical rule text for the visible-face grid at (n, required)
// with the given timeline rules. It does not validate: a stored rule that is out of
// range fails at the build (ParseRule), never with a silently different fingerprint.
func RuleText(n, required, minTicks, gapTicks, maxDistance int) string {
	return RuleCanonical(VisibleFaceGrid{N: n, Required: required},
		Timeline{MinTicks: minTicks, GapTicks: gapTicks, MaxDistance: maxDistance})
}

// DefaultTimeline is the default timeline rules: a minimum visible duration of 2
// ticks and a gap tolerance of 4 ticks, no distance bound.
func DefaultTimeline() Timeline { return Timeline{MinTicks: 2, GapTicks: 4} }

// DefaultRuleCanonical is the fingerprint text of the default rule.
func DefaultRuleCanonical() string { return RuleCanonical(DefaultSampler(), DefaultTimeline()) }
