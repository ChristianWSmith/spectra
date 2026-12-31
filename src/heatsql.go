package main

import (
	"embed"
	"fmt"
	"io/fs"
	"strings"
)

// heatSQLFS holds the built-in heatmap statements: one file per kind (heatsql/<kind>.sql). The
// frontend's HEAT_BUILTIN_SQL is generated from the same files, so the raster and the event list
// run one text per kind.
//
//go:embed heatsql/*.sql
var heatSQLFS embed.FS

// builtinHeatSQL is the statement of one built-in heatmap kind (kills, deaths, damage or a grenade
// kind). A kind with no statement is an error, never an empty statement.
func builtinHeatSQL(kind string) (string, error) {
	b, err := fs.ReadFile(heatSQLFS, "heatsql/"+kind+".sql")
	if err != nil {
		return "", fmt.Errorf("no built-in statement for heatmap kind %q", kind)
	}
	return strings.TrimSpace(string(b)), nil
}
