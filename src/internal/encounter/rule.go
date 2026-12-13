package encounter

import (
	"fmt"
	"strings"
)

// Timeline holds the method-independent timeline rules applied to a built
// window set: the minimum visible duration before a sighting counts, the gap
// tolerance (invisible ticks allowed before a window ends) and the maximum
// distance. Today's rule is the zero value: no minimum, no gap tolerance, no
// distance bound. The user settings (W4) will set these; until then Check
// refuses anything but the zero value, so a non-default rule can never be
// stored under a fingerprint that does not describe it.
type Timeline struct {
	MinTicks    int
	GapTicks    int
	MaxDistance int
}

// Canonical is the fingerprint text of the timeline rules.
func (t Timeline) Canonical() string {
	return fmt.Sprintf("timeline min=%d gap=%d max=%d", t.MinTicks, t.GapTicks, t.MaxDistance)
}

// Check reports an error for a rule the build does not implement yet.
func (t Timeline) Check() error {
	if t == (Timeline{}) {
		return nil
	}
	return fmt.Errorf("encbuild: timeline rules %s are not implemented (today's rule is the zero value)", t.Canonical())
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

// DefaultRuleCanonical is the fingerprint text of the default rule.
func DefaultRuleCanonical() string { return RuleCanonical(DefaultSampler(), Timeline{}) }
