package encounter

import (
	"fmt"
	"strings"
)

// Timeline holds the method-independent timeline rules applied to a built
// window set (ApplyTimeline): the maximum distance in world units. It is off at
// 0; the zero Timeline is the identity (no rules).
type Timeline struct {
	MaxDistance int
}

// Canonical is the fingerprint text of the timeline rules.
func (t Timeline) Canonical() string {
	return fmt.Sprintf("timeline max=%d", t.MaxDistance)
}

// Check reports an error for a timeline rule outside its domain: the distance is
// a count of units, so it may not be negative.
func (t Timeline) Check() error {
	if t.MaxDistance < 0 {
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
// with the given max distance. It does not validate: a stored rule that is out of
// range fails at the build (ParseRule), never with a silently different fingerprint.
func RuleText(n, required, maxDistance int) string {
	return RuleCanonical(VisibleFaceGrid{N: n, Required: required}, Timeline{MaxDistance: maxDistance})
}

// DefaultRuleCanonical is the fingerprint text of the default rule: the default
// sampler and the zero timeline (no rules).
func DefaultRuleCanonical() string { return RuleCanonical(DefaultSampler(), Timeline{}) }
