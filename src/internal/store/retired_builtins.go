package store

import (
	"database/sql"
	"fmt"
	"regexp"
	"strings"
)

// seededComponentRow matches one builtin component row in schema.sql's components INSERT statements.
// Each is a single line, so the name is the first quoted value after the column list.
var seededComponentRow = regexp.MustCompile(`(?m)^INSERT OR IGNORE INTO components \(name, source, origin, created_at, updated_at\) VALUES \('([^']+)', `)

// seededComponentNames is the set of builtin component names the baseline schema.sql seeds.
var seededComponentNames = componentNamesSeededBy(schemaSQL)

// componentNamesSeededBy reads the builtin component names from a schema text.
func componentNamesSeededBy(text string) map[string]bool {
	names := map[string]bool{}
	for _, m := range seededComponentRow.FindAllStringSubmatch(text, -1) {
		names[m[1]] = true
	}
	return names
}

// seededMetricRow matches the start of one builtin metric row in schema.sql's metrics INSERT blocks.
var seededMetricRow = regexp.MustCompile(`(?m)^\('([a-z0-9_]+)', `)

// seededMetricNames is the set of builtin metric names the baseline schema.sql seeds.
var seededMetricNames = metricNamesSeededBy(schemaSQL)

// metricNamesSeededBy reads the metric names from the INSERT OR IGNORE INTO metrics blocks of a
// schema text. Each block ends at the first ";" that ends a line.
func metricNamesSeededBy(text string) map[string]bool {
	const head = "INSERT OR IGNORE INTO metrics ("
	names := map[string]bool{}
	for i := 0; ; {
		j := strings.Index(text[i:], head)
		if j < 0 {
			return names
		}
		start := i + j
		end := strings.Index(text[start:], ";\n")
		if end < 0 {
			end = len(text) - start
		}
		for _, m := range seededMetricRow.FindAllStringSubmatch(text[start:start+end], -1) {
			names[m[1]] = true
		}
		i = start + end
	}
}

// pruneRetiredBuiltins deletes the builtin metrics that schema.sql no longer seeds, with their
// stored values, runs, edges and edit override. Seeding is INSERT OR IGNORE, so a retired row
// would otherwise stay in an existing database. User and plugin metrics are never touched. A
// metric that names a retired one through metric('name') keeps its edge, so it fails when it runs
// (the missing-upstream path), not at open.
func pruneRetiredBuiltins(tx *sql.Tx) error {
	rows, err := tx.Query(`SELECT id, name FROM metrics WHERE origin = 'builtin'`)
	if err != nil {
		return err
	}
	type retired struct {
		id   int64
		name string
	}
	var gone []retired
	for rows.Next() {
		var r retired
		if err := rows.Scan(&r.id, &r.name); err != nil {
			rows.Close()
			return err
		}
		if !seededMetricNames[r.name] {
			gone = append(gone, r)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, r := range gone {
		for _, stmt := range []string{
			`DELETE FROM metric_values WHERE metric_id = ?`,
			`DELETE FROM metric_runs WHERE metric_id = ?`,
			`DELETE FROM metric_deps WHERE metric_id = ?`,
			`DELETE FROM metrics WHERE id = ?`,
		} {
			if _, err := tx.Exec(stmt, r.id); err != nil {
				return fmt.Errorf("couldn't remove the retired builtin %s: %w", r.name, err)
			}
		}
		if _, err := tx.Exec(`DELETE FROM builtin_overrides WHERE id = ?`, MetricOverridePrefix+r.name); err != nil {
			return fmt.Errorf("couldn't remove the retired builtin %s: %w", r.name, err)
		}
	}
	return nil
}

// pruneRetiredBuiltinComponents deletes the builtin components that schema.sql no longer seeds, with
// the component's own references and its edit override. A placement that names a retired builtin
// is kept: ListPlacements reports it MissingComponent, so its slot renders the error frame and the
// rest of the surface keeps rendering, the same contract a dangling reference gets (a user
// component cannot be deleted while placed, so there is no other fallback to reuse). A user
// component that mounts a retired builtin keeps its component_refs row for the same reason. User
// and plugin components are never touched.
func pruneRetiredBuiltinComponents(tx *sql.Tx) error {
	rows, err := tx.Query(`SELECT name FROM components WHERE origin = 'builtin'`)
	if err != nil {
		return err
	}
	var gone []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			return err
		}
		if !seededComponentNames[name] {
			gone = append(gone, name)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, name := range gone {
		for _, stmt := range []string{
			`DELETE FROM component_refs WHERE referrer = ?`,
			`DELETE FROM builtin_overrides WHERE id = ?`,
			`DELETE FROM components WHERE name = ? AND origin = 'builtin'`,
		} {
			if _, err := tx.Exec(stmt, name); err != nil {
				return fmt.Errorf("couldn't remove the retired builtin component %s: %w", name, err)
			}
		}
	}
	return nil
}
