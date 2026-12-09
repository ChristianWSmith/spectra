package store

import (
	"database/sql"
	"fmt"
	"regexp"
	"strings"
)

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
