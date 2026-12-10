package report

import "testing"

func findField(fs []TemplateField, name string) (TemplateField, bool) {
	for _, f := range fs {
		if f.Name == name {
			return f, true
		}
	}
	return TemplateField{}, false
}

// The match scope's top-level fields are the names templates write (.Scoreboard,
// .CTName, .Metrics), and a slice of rows exposes the row's fields one level down.
func TestTemplateFieldsMatchScope(t *testing.T) {
	fs := TemplateFields("match")
	for _, name := range []string{"Match", "CTName", "Scoreboard", "Rounds", "Metrics", "GeneratedAt"} {
		if _, ok := findField(fs, name); !ok {
			t.Errorf("match scope has no field %s", name)
		}
	}
	sb, _ := findField(fs, "Scoreboard")
	if len(sb.Fields) == 0 {
		t.Fatalf("Scoreboard lists no row fields")
	}
	if _, ok := findField(sb.Fields, "Name"); !ok {
		t.Errorf("Scoreboard rows have no Name field: %v", sb.Fields)
	}
}

// Each scope names its own root, and an unknown scope lists nothing. The
// player and round scopes are retired (owner ruling, 2026-12-03): they list
// nothing, exactly like any unknown scope.
func TestTemplateFieldsScopes(t *testing.T) {
	if _, ok := findField(TemplateFields("profile"), "Name"); !ok {
		t.Errorf("profile scope has no Name field")
	}
	if _, ok := findField(TemplateFields("map"), "MapName"); !ok {
		t.Errorf("map scope has no MapName field")
	}
	for _, retired := range []string{"player", "round"} {
		if got := TemplateFields(retired); got != nil {
			t.Errorf("retired scope %q lists %d fields, want none", retired, len(got))
		}
	}
	if got := TemplateFields("nope"); got != nil {
		t.Errorf("unknown scope lists %d fields, want none", len(got))
	}
}
