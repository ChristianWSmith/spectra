package main

import (
	"errors"

	"github.com/ChristianWSmith/spectra/internal/library"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// MatchService is the frontend-facing read surface for one match's
// extracted data: header, scoreboard, rounds, timeline events and chat.
// Methods are thin delegates over internal/store — GetMatch additionally
// stamps the fs-derived demo CopyState (service-owned; the store never
// fills it) — and store.ErrNotFound surfaces as an error (the bindings
// turn it into a JS exception).
type MatchService struct {
	st *store.Store
	// imp resolves CopyState for GetMatch. Wired in main.go; nil only in
	// read tests that don't exercise it — those rows keep "" (unstamped).
	imp *library.Importer
}

// GetMatch returns one match header row with its demo-copy state filled
// in (library.CopyStateCopied / External / Missing).
func (s *MatchService) GetMatch(id int64) (*models.Match, error) {
	m, err := s.st.GetMatch(id)
	if err != nil {
		return nil, err
	}
	if s.imp != nil {
		m.CopyState = s.imp.CopyState(m.SHA256, m.Path)
	}
	return m, nil
}

// GetMatches is the batch twin of GetMatch: one header row per id, in input
// order, each with the same demo-copy state GetMatch fills. An id with no
// match row is skipped (store.ErrNotFound), so the rows returned are the
// matches that exist; any other read failure fails the whole batch. An empty
// input returns an empty slice. One IPC call serves a panel that needs the
// header of every distinct match it lists, instead of one call per match.
func (s *MatchService) GetMatches(ids []int64) ([]*models.Match, error) {
	out := make([]*models.Match, 0, len(ids))
	for _, id := range ids {
		m, err := s.GetMatch(id)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, nil
}

// GetScoreboard returns a match's player aggregates, sorted by a
// whitelisted sortKey.
func (s *MatchService) GetScoreboard(id int64, sortKey string, desc bool) ([]models.PlayerStatsRow, error) {
	return s.st.GetScoreboard(id, sortKey, desc)
}

// GetRounds returns a match's rounds by number ASC.
func (s *MatchService) GetRounds(id int64) ([]models.RoundRow, error) {
	return s.st.GetRounds(id)
}

// GetEvents returns timeline rows for a filter (the round range open on
// both sides = all rounds).
func (s *MatchService) GetEvents(f models.EventFilter) ([]models.EventRow, error) {
	return s.st.GetEvents(f)
}

// GetEventKeys returns every matching event's identity/tick/kind for the
// SAME filter — the replay's scrubber-marker answer (thin delegate over
// store.GetEventKeys, which shares eventWhere with GetEvents: ONE
// matcher for the list and the markers). No paging: the marker set is
// the whole answer, never a page of it (store.GetEventKeys' doc owns the
// semantics).
func (s *MatchService) GetEventKeys(f models.EventFilter) ([]models.EventKey, error) {
	return s.st.GetEventKeys(f)
}

// GetEvent returns one event with its detail/raw JSON payloads.
func (s *MatchService) GetEvent(id int64) (*models.EventDetail, error) {
	return s.st.GetEvent(id)
}

// GetEventDetails returns the events for ids with their JSON payloads in
// INPUT ORDER (unknown ids skipped, empty input → empty result) — the
// bulk twin of GetEvent the replay's grenade-entity hydration reads
// through (one chunked IPC call instead of one round trip per row; a
// thin delegate over store.GetEventDetails, whose doc owns the exact
// semantics).
func (s *MatchService) GetEventDetails(ids []int64) ([]models.EventDetail, error) {
	return s.st.GetEventDetails(ids)
}

// GetSoundEvents returns a match's player sounds (footsteps/lands/jumps/
// fall damage — sound_events) in an INCLUSIVE tick window; either bound
// <= 0 is open, so (0, 0) reads the whole match (thin delegate over
// store.GetSoundEvents — its doc owns the exact semantics).
func (s *MatchService) GetSoundEvents(matchID int64, fromTick, toTick int) ([]models.SoundEvent, error) {
	return s.st.GetSoundEvents(matchID, fromTick, toTick)
}

// GetMatchSummary returns ONE match's library-list row (the ListMatches
// projection for a single id — store.ErrNotFound for an unknown match).
func (s *MatchService) GetMatchSummary(matchID int64) (models.MatchSummary, error) {
	return s.st.GetMatchSummary(matchID)
}

// TeamNames is a match's two score-line team display names. The names
// identify TEAMS, never sides (sides switch at halftime); both are "" when
// the extract recorded none.
type TeamNames struct {
	CT string `json:"ct"`
	T  string `json:"t"`
}

// GetTeamNames returns a match's CT/T display names (thin delegate over
// store.GetTeamNames; store.ErrNotFound surfaces as an error, like every
// sibling method).
// GetPlayerRefs returns one match's participants (identity + final side
// + bot flag) — the roster read model (store.GetPlayerRefs), never the
// 37-column scoreboard. Reports' metrics appendix uses it to label the
// stored metric_values rows of THIS match (the canonical value read
// carries steam ids only — labels stay a roster concern).
func (s *MatchService) GetPlayerRefs(matchID int64) ([]models.PlayerRef, error) {
	return s.st.GetPlayerRefs(matchID)
}

func (s *MatchService) GetTeamNames(matchID int64) (TeamNames, error) {
	ct, t, err := s.st.GetTeamNames(matchID)
	if err != nil {
		return TeamNames{}, err
	}
	return TeamNames{CT: ct, T: t}, nil
}
