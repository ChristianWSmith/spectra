package store

import (
	"sort"
	"strings"
	"testing"
)

// TestValidatorsVsDerivedWrites pins plan 4.5 item 1's Derived rule: a
// Derived op is never admitted, so nothing stops it from writing a
// table (or a column) a validation reads between that validation's
// check and its enqueue. Each validator below declares the tables its
// admission reads — the *Reads sets admit.go names beside the gate they
// belong to — and each Derived tenant declares the tables its op writes
// (the store's own write-set vars, read from the code). Every overlap
// must carry a written justification in justified below; an overlap
// with none fails the test and names the pair.
//
// Static declarations (step 3.9): this reads the write sets the code
// DECLARES, not what an apply physically writes — the runtime Writes
// audit (step 2.9, built separately) is the dynamic twin of this rule.
func TestValidatorsVsDerivedWrites(t *testing.T) {
	validators := map[string][]string{
		"metric save":           metricSaveReads,
		"metric delete":         metricDeleteReads,
		"metric enable":         metricEnableReads,
		"metric hold":           metricHoldReads,
		"component save":        componentSaveReads,
		"zone set save":         zoneSetSaveReads,
		"zone set select":       zoneSetSelectReads,
		"report template":       reportTemplateReads,
		"saved query":           savedQueryReads,
		"query history":         queryHistoryReads,
		"job exists":            jobExistsReads,
		"match sha free":        matchSHAFreeReads,
		"match exists":          matchExistsReads,
		"plugin row exists":     pluginRowReads,
		"plugin metric names":   pluginMetricCollisionReads,
		"plugin component name": pluginComponentNameReads,
		"plugin component refs": pluginRefsReads,
	}

	// Derived tenants (plan 2.1) with the table set their op declares.
	derived := map[string][]string{
		"metric values":         metricValueOpWrites,
		"metric touched":        {"metrics"},
		"job progress":          jobWrites,
		"avatar request":        {"player_avatars"},
		"floor spots":           {"floor_spots"},
		"floor scan":            {"floor_scans"},
		"floor elevation":       {"floor_elevations"},
		"career rollup":         careerWrites,
		"analysis rules save":   setConfigWrites,
		"fingerprint publish":   fingerprintPublishWrites,
		"map geometry hash":     {"map_geometry_hashes"},
		"extraction":            extractionWrites,
		"schema op":             schemaWrites,
		"derivation TeamSides":  derivationWrites("TeamSides"),
		"derivation KillCredit": derivationWrites("KillCredit"),
		"derivation Classify":   derivationWrites("Classify"),
		"derivation Career":     derivationWrites("CareerRebuild"),
	}

	// The written justifications: "<validator> / <tenant>" → why the
	// overlap cannot change the validator's answer. An overlap missing
	// here fails; deleting an entry that the code still produces is a
	// failure too, so this table has to be kept in step with the gates.
	justified := map[string]string{
		// TeamSides is the one derivation that produces a matches column
		// (matches.winner_team, the side-switch team key); a winner_team
		// write never changes whether a content hash is taken, and
		// matchSHAFree reads matches.sha256 alone — no sha256 writer is a
		// Derived tenant at all (the row insert and every other lifecycle
		// write go through the admission).
		"match sha free / derivation TeamSides": "TeamSides writes matches.winner_team only; matchSHAFree reads matches.sha256, which no derivation writes",
	}

	// A tenant whose writes are only the freshness columns no validator
	// reads applies to every validator, so it is declared once here
	// rather than once per pair.
	justifiedByTenant := map[string]string{
		"metric values":         "writes metrics.touched (the freshness list) beside its rows; no validator reads touched",
		"metric touched":        "writes metrics.touched only; no validator reads touched",
		"analysis rules save":   "writes metrics.version (the rule-input bump) beside its config; no validator reads version",
		"fingerprint publish":   "writes metrics.version (the publish bump) beside the fingerprints; no validator reads version",
		"extraction":            "writes metrics.version (the rule-input bump) beside the facts; no validator reads version",
		"derivation TeamSides":  "the mark writes metrics.version and metrics.touched; no validator reads either column",
		"derivation KillCredit": "the mark writes metrics.version and metrics.touched; no validator reads either column",
		"derivation Classify":   "the mark writes metrics.version and metrics.touched; no validator reads either column",
		"derivation Career":     "the mark writes metrics.version and metrics.touched; no validator reads either column",
		"schema op":             "the schema op is Open's FIRST write and Open waits for it before any admission exists, so it can never interleave with a validation",
		"career rollup":         "writes player_career and the metric-value tables; no validator reads them",
		"job progress":          "writes jobs.stage and jobs.progress under a status guard; the job-exists validation reads only the row's existence (plan 4.5 item 1)",
		"extraction zone sets":  "the extraction names its set after the map (origin 'extracted'); the fence drains every pending extraction before the gate reads, and the apply's UNIQUE refusal is the backstop for the residual window (TestZoneSetNameClashWithExtracted pins the applied case)",
	}

	var failures []string
	var unlocked []string
	for _, vname := range sortedNames(validators) {
		// Every table a validation reads must also be a locked table
		// (validationReadTables): the lock is what keeps a later write
		// to it out between this check and its enqueue, so a read set
		// missing from the list would be a check with no critical
		// section behind it.
		for _, table := range validators[vname] {
			if !isValidationReadTable(table) {
				unlocked = append(unlocked, vname+" reads "+table)
			}
		}
		for _, dname := range sortedNames(derived) {
			overlap := intersect(validators[vname], derived[dname])
			if len(overlap) == 0 {
				continue
			}
			if _, ok := justified[vname+" / "+dname]; ok {
				continue
			}
			if _, ok := justifiedByTenant[dname]; ok {
				continue
			}
			if dname == "extraction" && isZoneTable(overlap) {
				if _, ok := justifiedByTenant["extraction zone sets"]; ok {
					continue
				}
			}
			failures = append(failures, vname+" / "+dname+": "+strings.Join(overlap, ", "))
		}
	}
	if len(unlocked) > 0 {
		t.Fatalf("Validator reads on tables that take no admission lock (validationReadTables):\n\t%s",
			strings.Join(unlocked, "\n\t"))
	}
	if len(failures) > 0 {
		t.Fatalf("Derived writes that overlap a validator's reads with no written justification:\n\t%s",
			strings.Join(failures, "\n\t"))
	}
}

// isZoneTable reports whether every table is one the zone-set
// validations read (the extraction's zone-set half of the overlap).
func isZoneTable(tables []string) bool {
	for _, t := range tables {
		if t != "zone_sets" && t != "map_zone_selection" {
			return false
		}
	}
	return len(tables) > 0
}

func sortedNames(m map[string][]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func intersect(a, b []string) []string {
	set := map[string]bool{}
	for _, x := range a {
		set[x] = true
	}
	var out []string
	for _, x := range b {
		if set[x] {
			out = append(out, x)
		}
	}
	sort.Strings(out)
	return out
}
