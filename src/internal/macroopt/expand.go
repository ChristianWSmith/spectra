package macroopt

import (
	"fmt"
	"strconv"
	"strings"
)

// The provisional macro invocation syntax follows the existing macro
// system's conventions (spec §2B): `{{name}}` for a literal macro and
// `{{name:arg:arg}}` for a parameterized one, with the definition holding
// `{{1}}`-style parameter placeholders. Arguments are arbitrary SQL text,
// so they are escaped for the invocation form: backslash, colon, and the
// braces themselves (`\:` etc.), and unescaped on substitution. A
// definition may also reference an already-proposed macro by its plain
// `{{opt_NNN}}` form — expansions substitute outermost-first to a fixpoint,
// which is safe because a macro's definition can only reference macros
// proposed before it (never itself, never a cycle).

// escapeArg encodes one argument for the invocation form.
func escapeArg(s string) string {
	if !strings.ContainsAny(s, "\\:{}") {
		return s
	}
	var b strings.Builder
	b.Grow(len(s) + 4)
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\\', ':', '{', '}':
			b.WriteByte('\\')
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// unescapeArg decodes an argument written by escapeArg.
func unescapeArg(s string) string {
	if !strings.Contains(s, "\\") {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			i++
			b.WriteByte(s[i])
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// invocation renders a macro invocation: `{{name}}` or `{{name:a:b}}`.
// The name is the provisional id (opt_001, …); args are already escaped.
func invocation(name string, args []string) string {
	if len(args) == 0 {
		return "{{" + name + "}}"
	}
	return "{{" + name + ":" + strings.Join(args, ":") + "}}"
}

// parseInvocation parses the invocation starting at s[i] == '{'. It returns
// the macro name, the (still escaped) arguments, the offset just past the
// closing `}}`, and ok. Unparseable or unclosed text returns ok=false and
// is left to the production expander to reject.
func parseInvocation(s string, i int) (name string, args []string, end int, ok bool) {
	if i+1 >= len(s) || s[i] != '{' || s[i+1] != '{' {
		return "", nil, 0, false
	}
	j := i + 2
	nameStart := j
	for j < len(s) && s[j] != ':' && s[j] != '}' {
		j++
	}
	name = s[nameStart:j]
	if name == "" {
		return "", nil, 0, false
	}
	if j < len(s) && s[j] == '}' { // `{{name}}`
		if j+1 >= len(s) || s[j+1] != '}' {
			return "", nil, 0, false
		}
		return name, nil, j + 2, true
	}
	// `{{name:arg:…}}` — colon-separated, backslash-escaped.
	j++ // skip ':'
	argStart := j
	for j < len(s) {
		if s[j] == '\\' && j+1 < len(s) {
			j += 2
			continue
		}
		if s[j] == ':' {
			args = append(args, s[argStart:j])
			j++
			argStart = j
			continue
		}
		if s[j] == '}' && j+1 < len(s) && s[j+1] == '}' {
			args = append(args, s[argStart:j])
			return name, args, j + 2, true
		}
		j++
	}
	return "", nil, 0, false
}

// findInvocation returns the offset of the first `{{` in s that parses as
// an invocation, or -1.
func findInvocation(s string) int {
	for i := 0; i+1 < len(s); i++ {
		if s[i] == '{' && s[i+1] == '{' {
			if _, _, _, ok := parseInvocation(s, i); ok {
				return i
			}
			i++ // skip the second brace; let production report the bad text
		}
	}
	return -1
}

// proposedMacro is one provisional macro: its definition (plain SQL with
// `{{k}}` parameter placeholders and possibly nested `{{opt_NNN}}`
// references) and its arity.
type proposedMacro struct {
	ID         string
	Definition string
	Params     int // number of parameter placeholders; 0 for literal macros
}

// expandProposed substitutes every proposed-macro invocation in expr until
// none remain (outermost definitions may reference macros proposed earlier,
// so substitution runs to a fixpoint — see the package doc). Text that is
// not a known proposed macro is left untouched for the production
// expander to judge, exactly as ExpandMetricMacros would.
func expandProposed(expr string, macros map[string]*proposedMacro) (string, error) {
	out := expr
	// Each substitution replaces a macro invocation with definitions that
	// only reference strictly older macros, so the process terminates; the
	// bound is a defensive backstop, never a normal exit.
	bound := 8*len(macros) + 16
	for iter := 0; iter <= bound; iter++ {
		i := findInvocation(out)
		if i < 0 {
			return out, nil
		}
		name, args, end, ok := parseInvocation(out, i)
		if !ok {
			return out, nil
		}
		m, known := macros[name]
		if !known {
			// Not ours: no proposed expression may contain one (its
			// originals are macro-free by construction), so this is a
			// failed reconstruction, reported like production would.
			return "", fmt.Errorf("unknown macro {{%s}} in proposed expression", name)
		}
		rendered, err := renderMacro(m, args)
		if err != nil {
			return "", fmt.Errorf("macro %s: %w", name, err)
		}
		out = out[:i] + rendered + out[end:]
	}
	return "", fmt.Errorf("macro expansion did not converge after %d rounds", bound)
}

// renderMacro substitutes the invocation's arguments into the definition.
// Arguments are unescaped here — the raw SQL text is what production-style
// raw insertion (store's expandMacro) would place.
func renderMacro(m *proposedMacro, args []string) (string, error) {
	if m.Params == 0 {
		if len(args) != 0 {
			return "", fmt.Errorf("takes no parameters, got %d", len(args))
		}
		return m.Definition, nil
	}
	if len(args) != m.Params {
		return "", fmt.Errorf("takes %d parameters, got %d", m.Params, len(args))
	}
	raw := make([]string, len(args))
	for i, a := range args {
		raw[i] = unescapeArg(a)
	}
	var b strings.Builder
	b.Grow(len(m.Definition))
	for i := 0; i < len(m.Definition); {
		if i+1 < len(m.Definition) && m.Definition[i] == '{' && m.Definition[i+1] == '{' {
			j := i + 2
			for j < len(m.Definition) && m.Definition[j] != '}' {
				j++
			}
			if j+1 < len(m.Definition) && m.Definition[j] == '}' && m.Definition[j+1] == '}' {
				digits := m.Definition[i+2 : j]
				if n, err := strconv.Atoi(digits); err == nil && n >= 1 && n <= m.Params {
					b.WriteString(raw[n-1])
					i = j + 2
					continue
				}
			}
		}
		b.WriteByte(m.Definition[i])
		i++
	}
	return b.String(), nil
}
