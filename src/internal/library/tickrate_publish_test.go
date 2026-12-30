package library

import (
	"context"
	"io"
	"sync/atomic"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/analytics"
	"github.com/ChristianWSmith/spectra/internal/extract"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// TestImportPublishesNewTickRate pins the import path's publish: a library
// whose matches are all at the default rate is published (the startup
// publish), then a demo at a NEW tick rate is imported and analysed with no
// restart and no rules save. Its stamps are computed under the 128 rate, and
// without a published 128 row every freshness predicate fails closed — the
// match would read behind forever. The import must publish that rate first.
func TestImportPublishesNewTickRate(t *testing.T) {
	var rate atomic.Int64
	rate.Store(64)
	parse := func(ctx context.Context, r io.Reader, opts extract.ParseOptions) (*models.ExtractedMatch, error) {
		if _, err := io.ReadAll(r); err != nil {
			return nil, err
		}
		return &models.ExtractedMatch{
			Match:   models.Match{Map: testMap, TickRate: float64(rate.Load())},
			Voice:   models.VoiceProvenance{Status: models.VoiceAbsent},
			Players: []models.Player{{SteamID: "1", Name: "one", Side: "ct"}},
			PlayerStats: []models.PlayerStats{
				{SteamID: "1", Name: "one", Side: "ct"},
			},
			Rounds: []models.Round{{Number: 1, Winner: "ct", StartTick: 100, EndTick: 7600}},
		}, nil
	}
	im, st := newTestImporterWith(t, Options{Parse: parse})

	first := im.Enqueue([]string{writeDemo(t, "rate-64.dem", "1")})
	firstJob := waitStatus(t, st, first[0], models.JobDone)

	// The startup publish: the default-rate library is published.
	if err := analytics.PublishLiveFingerprints(st); err != nil {
		t.Fatalf("PublishLiveFingerprints: %v", err)
	}

	rate.Store(128)
	second := im.Enqueue([]string{writeDemo(t, "rate-128.dem", "2")})
	secondJob := waitStatus(t, st, second[0], models.JobDone)

	behind, err := st.ListMatches("", "", false, store.MatchListFilter{Behind: true})
	if err != nil {
		t.Fatalf("ListMatches(behind): %v", err)
	}
	for _, m := range behind {
		if m.ID == secondJob.MatchID {
			t.Fatalf("match %d at tick rate 128 reads behind after import with no restart or rules save", m.ID)
		}
		if m.ID == firstJob.MatchID {
			t.Fatalf("default-rate match %d reads behind after the startup publish", m.ID)
		}
	}
}
