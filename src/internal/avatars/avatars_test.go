package avatars

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

const (
	idA = "76561198000000001"
	idB = "76561198000000002"
	idC = "76561198000000003"
)

var fixedNow = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

// fakeSteam stands in for steamcommunity.com: /profiles/<id>/ answers the
// profile XML and /img/<id>.jpg the picture. It counts the profile requests
// per id; failing ids answer 500.
type fakeSteam struct {
	mu       sync.Mutex
	hits     map[string]int
	failing  map[string]bool
	noFull   map[string]bool
	srv      *httptest.Server
	picBytes []byte
}

func newFakeSteam(t *testing.T) *fakeSteam {
	t.Helper()
	fs := &fakeSteam{hits: map[string]int{}, failing: map[string]bool{}, noFull: map[string]bool{}, picBytes: []byte("\xff\xd8\xff fake-jpeg")}
	fs.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/profiles/"):
			id := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/profiles/"), "/")
			fs.mu.Lock()
			fs.hits[id]++
			failing, noFull := fs.failing[id], fs.noFull[id]
			fs.mu.Unlock()
			if failing {
				http.Error(w, "boom", http.StatusInternalServerError)
				return
			}
			w.Header().Set("Content-Type", "text/xml")
			full := `<avatarFull><![CDATA[` + fs.srv.URL + `/img/` + id + `.jpg]]></avatarFull>`
			if noFull {
				full = ""
			}
			_, _ = io.WriteString(w, `<?xml version="1.0"?><profile><steamID64>`+id+`</steamID64>`+
				`<avatar><![CDATA[`+fs.srv.URL+`/img/small.jpg]]></avatar>`+
				`<avatarMedium><![CDATA[`+fs.srv.URL+`/img/medium.jpg]]></avatarMedium>`+full+`</profile>`)
		case strings.HasPrefix(r.URL.Path, "/img/"):
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write(fs.picBytes)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(fs.srv.Close)
	return fs
}

func (fs *fakeSteam) count(id string) int {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	return fs.hits[id]
}

// newStore opens a private store and records one imported match with the
// given players (all humans unless bot is set).
func newStore(t *testing.T, ids ...string) (*store.Store, int64) {
	t.Helper()
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	id, err := st.CreateMatchRow("/demos/x.dem", "sha-avatar", 1)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	var players []models.Player
	for _, sid := range ids {
		players = append(players, models.Player{SteamID: sid, Name: "p" + sid, Side: "ct"})
	}
	if err := st.SaveExtracted(id, &models.ExtractedMatch{Match: models.Match{ID: id, Map: "de_test"}, Players: players}); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	return st, id
}

// isAvatarDue reports whether a player's picture is due for a request at the
// cutoff, through the live 24-hour throttle (store.AvatarSteamIDsDue).
func isAvatarDue(t *testing.T, st *store.Store, mid int64, id string, before int64) bool {
	t.Helper()
	due, err := st.AvatarSteamIDsDue(mid, before)
	if err != nil {
		t.Fatalf("AvatarSteamIDsDue: %v", err)
	}
	return slices.Contains(due, id)
}

func fetcherFor(st Store, dir string, base string, now time.Time) *Fetcher {
	return &Fetcher{St: st, Dir: dir, Base: base, Client: &http.Client{Timeout: 5 * time.Second}, Now: func() time.Time { return now }}
}

func TestParseProfileXMLPicksAvatarFull(t *testing.T) {
	xmlDoc := `<?xml version="1.0"?><profile><avatar><![CDATA[https://x/small.jpg]]></avatar>` +
		`<avatarMedium><![CDATA[https://x/medium.jpg]]></avatarMedium>` +
		`<avatarFull><![CDATA[https://x/full.jpg]]></avatarFull></profile>`
	got, err := ParseProfileXML(strings.NewReader(xmlDoc))
	if err != nil || got != "https://x/full.jpg" {
		t.Fatalf("ParseProfileXML = %q, %v; want the avatarFull URL", got, err)
	}
}

func TestParseProfileXMLFallsBackToMedium(t *testing.T) {
	xmlDoc := `<profile><avatarMedium><![CDATA[https://x/medium.jpg]]></avatarMedium></profile>`
	got, err := ParseProfileXML(strings.NewReader(xmlDoc))
	if err != nil || got != "https://x/medium.jpg" {
		t.Fatalf("ParseProfileXML = %q, %v; want the avatarMedium URL", got, err)
	}
	if _, err := ParseProfileXML(strings.NewReader(`<response><error>not found</error></response>`)); err == nil {
		t.Fatal("ParseProfileXML with no picture: want an error")
	}
}

func TestValidSteamIDRejectsBotsAndSmallIDs(t *testing.T) {
	for _, id := range []string{idA, "76561197960265728"} {
		if !ValidSteamID(id) {
			t.Errorf("ValidSteamID(%q) = false, want true", id)
		}
	}
	for _, id := range []string{"1", "2", "abc", "", "-5", "18446744073709551615"} {
		if ValidSteamID(id) {
			t.Errorf("ValidSteamID(%q) = true, want false", id)
		}
	}
}

// TestFetchLandsInAvatarsDirBySteamID: one request fetches the picture of the
// avatarFull URL into <dir>/<steam_id>.jpg, and the request is recorded.
func TestFetchLandsInAvatarsDirBySteamID(t *testing.T) {
	fs := newFakeSteam(t)
	st, mid := newStore(t, idA)
	dir := t.TempDir()
	f := fetcherFor(st, dir, fs.srv.URL, fixedNow)
	if err := f.RequestMatch(context.Background(), mid); err != nil {
		t.Fatalf("RequestMatch: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(dir, idA+".jpg"))
	if err != nil {
		t.Fatalf("picture not written under the steam id: %v", err)
	}
	if string(got) != string(fs.picBytes) {
		t.Fatalf("picture bytes differ from the served picture")
	}
	if _, err := os.Stat(filepath.Join(dir, "medium.jpg")); err == nil {
		t.Fatal("a non-avatarFull picture was stored")
	}
	if isAvatarDue(t, st, mid, idA, fixedNow.Unix()-1) {
		t.Fatal("fetched picture is due again a second before now: the request was not recorded at now")
	}
}

// TestFetchedWithin24HoursIsNotRequestedAgain: a player requested 23 hours
// ago is skipped; Steam is not asked again and no file appears.
func TestFetchedWithin24HoursIsNotRequestedAgain(t *testing.T) {
	fs := newFakeSteam(t)
	st, mid := newStore(t, idA)
	if err := st.RecordAvatarRequest(idA, fixedNow.Add(-23*time.Hour).Unix(), "ok"); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := fetcherFor(st, dir, fs.srv.URL, fixedNow).RequestMatch(context.Background(), mid); err != nil {
		t.Fatalf("RequestMatch: %v", err)
	}
	if n := fs.count(idA); n != 0 {
		t.Fatalf("profile requested %d times within 24 hours, want 0", n)
	}
}

// TestRequestedBefore24HoursIsRequestedAgain: a request 25 hours old is due;
// the picture is fetched and the record moves to now.
func TestRequestedBefore24HoursIsRequestedAgain(t *testing.T) {
	fs := newFakeSteam(t)
	st, mid := newStore(t, idA)
	if err := st.RecordAvatarRequest(idA, fixedNow.Add(-25*time.Hour).Unix(), "ok"); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := fetcherFor(st, dir, fs.srv.URL, fixedNow).RequestMatch(context.Background(), mid); err != nil {
		t.Fatalf("RequestMatch: %v", err)
	}
	if n := fs.count(idA); n != 1 {
		t.Fatalf("profile requested %d times after 25 hours, want 1", n)
	}
	if _, err := os.Stat(filepath.Join(dir, idA+".jpg")); err != nil {
		t.Fatalf("picture not stored on the re-request: %v", err)
	}
	if isAvatarDue(t, st, mid, idA, fixedNow.Unix()-1) {
		t.Fatal("requested_at was not moved to now: the picture is still due a second before now")
	}
}

// TestFailedFetchRecordsAttemptAndDoesNotFailImport: a failing profile (500)
// returns no error from RequestMatch, the other players are still fetched,
// the failed attempt's time is recorded, and it is not retried within 24 hours.
func TestFailedFetchRecordsAttemptAndDoesNotFailImport(t *testing.T) {
	fs := newFakeSteam(t)
	fs.failing[idA] = true
	st, mid := newStore(t, idA, idB)
	dir := t.TempDir()
	f := fetcherFor(st, dir, fs.srv.URL, fixedNow)
	if err := f.RequestMatch(context.Background(), mid); err != nil {
		t.Fatalf("RequestMatch returned %v on a failed fetch, want nil", err)
	}
	if isAvatarDue(t, st, mid, idA, fixedNow.Unix()-1) {
		t.Fatal("failed attempt was not recorded at now: the player is still due a second before now")
	}
	if _, err := os.Stat(filepath.Join(dir, idA+".jpg")); err == nil {
		t.Fatal("a picture was written for a failed fetch")
	}
	if _, err := os.Stat(filepath.Join(dir, idB+".jpg")); err != nil {
		t.Fatalf("the healthy player after the failure was not fetched: %v", err)
	}
	if err := f.RequestMatch(context.Background(), mid); err != nil {
		t.Fatalf("second RequestMatch: %v", err)
	}
	if n := fs.count(idA); n != 1 {
		t.Fatalf("failing profile hit %d times, want 1 (no retry inside 24 hours)", n)
	}
}

// TestBotsAndSmallIDsAreNotFetched: a bot row and a non-64-bit id never reach
// Steam.
func TestBotsAndSmallIDsAreNotFetched(t *testing.T) {
	fs := newFakeSteam(t)
	st, mid := newStore(t, "1", idC)
	dir := t.TempDir()
	if err := fetcherFor(st, dir, fs.srv.URL, fixedNow).RequestMatch(context.Background(), mid); err != nil {
		t.Fatalf("RequestMatch: %v", err)
	}
	if n := fs.count("1"); n != 0 {
		t.Fatalf("non-64-bit id requested %d times, want 0", n)
	}
	if n := fs.count(idC); n != 1 {
		t.Fatalf("human id requested %d times, want 1", n)
	}
}

// TestServiceRunsQueuedMatchInBackground: Enqueue returns at once and the
// worker stores the picture.
func TestServiceRunsQueuedMatchInBackground(t *testing.T) {
	fs := newFakeSteam(t)
	st, mid := newStore(t, idA)
	dir := t.TempDir()
	svc := Start(fetcherFor(st, dir, fs.srv.URL, time.Now()))
	defer svc.Close()
	svc.Enqueue(mid)
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := os.Stat(filepath.Join(dir, idA+".jpg")); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("queued match's picture was not stored within 5s")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if m := Manifest(dir); m[idA] != "/api/avatars/"+idA+".jpg" {
		t.Fatalf("Manifest = %v, want the stored player", m)
	}
}

func TestValidFileNameAndManifest(t *testing.T) {
	for _, ok := range []string{idA + ".jpg", idA + ".png"} {
		if !ValidFileName(ok) {
			t.Errorf("ValidFileName(%q) = false", ok)
		}
	}
	for _, bad := range []string{"../" + idA + ".jpg", idA + ".gif", "abc.jpg", idA + ".jpg.tmp", "x/" + idA + ".jpg"} {
		if ValidFileName(bad) {
			t.Errorf("ValidFileName(%q) = true", bad)
		}
	}
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, idA+".jpg"), []byte("x"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("x"), 0o644)
	m := Manifest(dir)
	if len(m) != 1 || m[idA] != "/api/avatars/"+idA+".jpg" {
		t.Fatalf("Manifest = %v", m)
	}
}
