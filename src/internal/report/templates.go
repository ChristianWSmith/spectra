package report

import (
	"embed"
	"fmt"
	"sort"
)

//go:embed templates/*
var templatesFS embed.FS

// builtinMeta maps template id → (title, scope) for the embedded
// template files. The body is read once at init (embed is compile-time
// truth — a missing file is a build bug, surfaced as a panic).
var builtinMeta = map[string]struct {
	title, scope string
}{
	"match.md":   {"Match report", "match"},
	"map.md":     {"Map report", "map"},
	"profile.md": {"Career report", "profile"},
}

var builtins []Template

func init() {
	for id, meta := range builtinMeta {
		body, err := templatesFS.ReadFile("templates/" + id)
		if err != nil {
			panic(fmt.Sprintf("embedded report template %s: %v", id, err))
		}
		builtins = append(builtins, Template{
			ID: id, Title: meta.title, Scope: meta.scope,
			Origin: "builtin", Body: string(body),
		})
	}
}

// Builtins returns the embedded builtin templates (stable order by id).
func Builtins() []Template {
	out := make([]Template, len(builtins))
	copy(out, builtins)
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}
