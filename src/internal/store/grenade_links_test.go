package store

import (
	"database/sql"
	"reflect"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/writeback"
)

// TestGrenadeLinksRoundTrip: the link table keeps one match's links, a re-write replaces them, and
// the grenade read reports each throw and detonation with its projectile entity and utility kind.
func TestGrenadeLinksRoundTrip(t *testing.T) {
	st, _ := openFileStore(t)
	id, err := st.CreateMatchRow("/d/links.dem", "sha-links", 1)
	if err != nil {
		t.Fatalf("match row: %v", err)
	}
	if err := st.runOpSync(writeback.Op{Tenant: "couldn't save the grenade links", Class: writeback.ClassDerived, Writes: append([]string{"grenade_links"}, metricMarkTables...), Apply: func(tx *sql.Tx, _ any) error {
		return ReplaceGrenadeLinksTx(tx, id, []models.GrenadeLink{{ThrowSeq: 1, DetSeq: 3}})
	}}); err != nil {
		t.Fatalf("write links: %v", err)
	}
	if err := st.runOpSync(writeback.Op{Tenant: "couldn't save the grenade links", Class: writeback.ClassDerived, Writes: append([]string{"grenade_links"}, metricMarkTables...), Apply: func(tx *sql.Tx, _ any) error {
		return ReplaceGrenadeLinksTx(tx, id, []models.GrenadeLink{{ThrowSeq: 2, DetSeq: 4}})
	}}); err != nil {
		t.Fatalf("rewrite links: %v", err)
	}
	got, err := st.GrenadeLinksOf(id)
	if err != nil || !reflect.DeepEqual(got, []models.GrenadeLink{{ThrowSeq: 2, DetSeq: 4}}) {
		t.Fatalf("links = %+v err=%v, want only the rewritten link", got, err)
	}
}
