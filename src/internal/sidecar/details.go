package sidecar

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// details.json is the replay's per-event payload stream: the detail and raw
// JSON the event detail pane shows, keyed by the per-match events.seq (the same
// key as rows.json). It is SPARSE: only events with a non-empty payload appear,
// and an event absent from it has both payloads "" (the import wrote none).
//
//	{"rows": [[seq, detailJson, rawJson], ...]}   in seq order
const DetailsName = "details.json"

// DetailFact is one event's payloads, as the detail pane reads them.
type DetailFact struct {
	Seq        int
	DetailJSON string
	RawJSON    string
}

type detailsDoc struct {
	Rows [][3]any `json:"rows"`
}

// EncodeDetails marshals the payload rows into details.json bytes. Rows with
// both payloads empty are dropped (absence means empty).
func EncodeDetails(facts []DetailFact) ([]byte, error) {
	doc := detailsDoc{Rows: make([][3]any, 0, len(facts))}
	for _, f := range facts {
		if f.DetailJSON == "" && f.RawJSON == "" {
			continue
		}
		doc.Rows = append(doc.Rows, [3]any{f.Seq, f.DetailJSON, f.RawJSON})
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		return nil, fmt.Errorf("couldn't encode the replay details: %w", err)
	}
	return raw, nil
}

// WriteDetails writes details.json into a match's sidecar directory.
func WriteDetails(dir string, facts []DetailFact) error {
	raw, err := EncodeDetails(facts)
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, DetailsName), raw, 0o644); err != nil { //nolint:gosec // per-match sidecar file
		return fmt.Errorf("couldn't write the replay details: %w", err)
	}
	return nil
}

// ReadDetails returns details.json as raw JSON; ErrNoStream when the directory lacks it.
func ReadDetails(dir string) (json.RawMessage, error) { return readDocument(dir, DetailsName) }
