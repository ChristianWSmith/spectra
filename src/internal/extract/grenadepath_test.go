package extract

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"testing"

	"github.com/klauspost/compress/zstd"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// grenadeRowDigestPin is the SHA-256 of every grenade row (throw, bounce,
// detonation, land) serialized as JSON in stored order. Baseline
// 550fd4d7c023330a47f35bfad6c4666d6a1ec0dd900f858187d4d03fef6124a8
// (2026-12-05, before per-tick trajectory sampling existed) was re-pinned
// once, deliberately: the burn-row weapon correction (handlers.go —
// demoinfocs hardcodes EqIncendiary on inferno_startburn, the fix reads
// the inferno entity's m_nInfernoType; direction verified against the
// thrower's grenade rows by TestGoldenInfernoTypeMatchesThrownWeapon)
// changes the `weapon` field of the molotov-labeled startburn rows and
// nothing else — counts are unchanged and the distribution pin
// TestStartburnRowWeaponDistribution reads the same rows both sides.
// The per-tick track and fire-cell streams are purely additive: any
// OTHER digest change means a handler or the FrameDone wiring disturbed
// an existing row — a bug, never an accepted change
// (characterization-first rule).
const grenadeRowDigestPin = "d9ddccaac84131232b6f7e1e1cb69f0c9ad7cfb178a7c57fc68c5ac9bed98e36"

// grenadeRowDigest hashes the four grenade row kinds and counts them.
// The throw row's INFERRED `form` label (throwform.go — the owner's R4
// ruling) is stripped before hashing: the digest then pins everything
// the rows carried BEFORE the label, so the pre-label baseline pin above
// still proves the label is purely additive (every other field of every
// grenade row is byte-identical to it).
func grenadeRowDigest(m *models.ExtractedMatch) (string, map[string]int) {
	counts := map[string]int{}
	var buf bytes.Buffer
	for _, e := range m.Events {
		switch e.Kind {
		case models.EventGrenadeThrow, models.EventGrenadeBounce,
			models.EventGrenade, models.EventGrenadeLand:
		default:
			continue
		}
		counts[e.Kind]++
		detail := []byte(e.DetailJSON)
		if e.Kind == models.EventGrenadeThrow {
			var probe map[string]any
			if json.Unmarshal(detail, &probe) == nil {
				if _, has := probe["form"]; has {
					delete(probe, "form")
					if b, err := json.Marshal(probe); err == nil {
						detail = b // same sorted-map marshal the row was written with
					}
				}
			}
		}
		// Rebuild the row with (possibly stripped) detail so the hash
		// covers every OTHER field verbatim.
		row := e
		row.DetailJSON = string(detail)
		raw, err := json.Marshal(row)
		if err != nil {
			return "marshal-error", counts
		}
		buf.Write(raw)
		buf.WriteByte('\n')
	}
	sum := sha256.Sum256(buf.Bytes())
	return hex.EncodeToString(sum[:]), counts
}

// throwFormsOf collects the inferred form labels off the throw rows.
func throwFormsOf(m *models.ExtractedMatch) map[string]int {
	out := map[string]int{}
	for _, e := range m.Events {
		if e.Kind != models.EventGrenadeThrow {
			continue
		}
		var d struct {
			Form string `json:"form"`
		}
		if json.Unmarshal([]byte(e.DetailJSON), &d) == nil && d.Form != "" {
			out[d.Form]++
		}
	}
	return out
}

// openGoldenDemo opens the repo-root golden demo, sniffing the zstd frame
// magic and decompressing when present (same rule as the integration
// harness). Skipped when absent or an LFS pointer.
func openGoldenDemo(t *testing.T) io.Reader {
	t.Helper()
	const path = "../../../golden/de_cache.dem.zst"
	f, err := os.Open(path)
	if err != nil {
		t.Skipf("golden demo absent: %v", err)
	}
	t.Cleanup(func() { _ = f.Close() })
	head := make([]byte, 4)
	if _, err := io.ReadFull(f, head); err != nil {
		t.Skipf("golden demo unreadable: %v", err)
	}
	if string(head) == "vers" {
		t.Skip("golden demo is a Git LFS pointer — run git lfs pull")
	}
	reader := io.MultiReader(bytes.NewReader(head), f)
	zr, err := zstd.NewReader(reader)
	if err != nil {
		t.Fatalf("zstd.NewReader: %v", err)
	}
	t.Cleanup(zr.Close)
	return zr
}

// recordingPathSink captures the delivered samples (extract's own test
// seam — sidecar cannot be imported from this package: it imports
// extract).
type recordingPathSink struct {
	samples []GrenadeSample
}

func (s *recordingPathSink) AddGrenades(samples []GrenadeSample) error {
	s.samples = append(s.samples, samples...)
	return nil
}

// grenadeRowEntities collects the projectile entity ids every stored
// grenade row carries in detail_json `entity` (0 = unknown, excluded).
func grenadeRowEntities(m *models.ExtractedMatch) map[int]bool {
	out := map[int]bool{}
	for _, e := range m.Events {
		switch e.Kind {
		case models.EventGrenadeThrow, models.EventGrenadeBounce, models.EventGrenade:
		default:
			continue
		}
		var d struct {
			Entity int `json:"entity"`
		}
		if json.Unmarshal([]byte(e.DetailJSON), &d) == nil && d.Entity > 0 {
			out[d.Entity] = true
		}
	}
	return out
}

// TestGrenadeRowsStableWithTracks parses the golden demo WITH the
// per-tick trajectory sink wired and pins two things: the grenade rows'
// digest is byte-identical to the pre-track baseline (the track stream
// is purely additive — a digest change means the FrameDone wiring
// disturbed an existing row), and the samples themselves are sane:
// present, delivered in per-entity tick order, and joinable to a stored
// grenade row by projectile entity id.
func TestGrenadeRowsStableWithTracks(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping golden-demo parse in -short mode")
	}
	sink := &recordingPathSink{}
	m, err := Parse(context.Background(), openGoldenDemo(t), ParseOptions{GrenadePaths: sink})
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	digest, counts := grenadeRowDigest(m)
	t.Logf("grenade row counts: %v", counts)
	t.Logf("grenade row digest: %s", digest)
	if digest != grenadeRowDigestPin {
		t.Errorf("grenade rows changed:\n got %s\nwant %s", digest, grenadeRowDigestPin)
	}
	// The inferred throw form (throwform.go): stamped, one of the five
	// labels, and only ever on a throw row. The digest above already
	// proves the label is additive (it hashes with `form` stripped).
	forms := throwFormsOf(m)
	t.Logf("inferred throw forms: %v", forms)
	if len(forms) == 0 {
		t.Error("no throw row carries an inferred form — the label never stamped")
	}
	for f := range forms {
		switch f {
		case "jump", "run", "full", "medium", "lob":
		default:
			t.Errorf("unknown throw form label %q", f)
		}
	}
	if counts["grenade_throw"] == 0 || counts["grenade_bounce"] == 0 {
		t.Fatalf("golden demo lost its grenade rows: %v", counts)
	}

	// ---- the track stream itself ----
	if len(sink.samples) == 0 {
		t.Fatal("no grenade trajectory samples were delivered")
	}
	rows := grenadeRowEntities(m)
	perEntity := map[int][]int{}
	unjoined := map[int]bool{}
	for _, s := range sink.samples {
		if s.Entity <= 0 {
			t.Fatalf("sample with no projectile entity id: %+v", s)
		}
		perEntity[s.Entity] = append(perEntity[s.Entity], s.Tick)
		if !rows[s.Entity] {
			unjoined[s.Entity] = true
		}
	}
	for id, ticks := range perEntity {
		for i := 1; i < len(ticks); i++ {
			if ticks[i] <= ticks[i-1] {
				t.Errorf("entity %d: ticks not ascending: %d after %d", id, ticks[i], ticks[i-1])
			}
		}
	}
	// Every sampled projectile must be one the rows know about: the
	// entity id IS the join key, so a sample with no row would be a track
	// nothing can ever draw (and would mean the sampler sees projectiles
	// the throw handler never did).
	if len(unjoined) > 0 {
		t.Errorf("sampled projectile ids with no stored grenade row: %v", unjoined)
	}
	// A multi-sample flight is the whole point (one sample = a chord
	// disguised as a track).
	multi := 0
	for _, ticks := range perEntity {
		if len(ticks) >= 2 {
			multi++
		}
	}
	if multi == 0 {
		t.Error("no projectile was sampled more than once — no true path was captured")
	}
	t.Logf("tracks: %d samples over %d projectiles (%d multi-sample)", len(sink.samples), len(perEntity), multi)
}
