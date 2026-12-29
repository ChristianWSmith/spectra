// Package avatars fetches the profile picture of every human player in an
// imported match from their Steam profile, stores one picture per player in
// the avatars dir (data.AvatarsDir), and records when each player was last
// requested (player_avatars).
//
// The fetch is a background step: the import calls Service.Enqueue after its
// analyze pass, and one worker goroutine works through the queue
// sequentially, so Steam never sees a parallel burst. A player is requested
// at most once per RequestInterval; a failed attempt is recorded too, so a
// failing profile is not hammered. Every failure is logged and ignored: the
// import never waits on, or fails because of, this package.
package avatars

import (
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/ChristianWSmith/spectra/internal/atomicfile"
	"github.com/ChristianWSmith/spectra/internal/models"
)

// RequestInterval is how long a player's picture waits between requests.
const RequestInterval = 24 * time.Hour

// profileBase is the Steam community host. Tests point Fetcher.Base at a fake
// server; the app never talks to anything else.
const profileBase = "https://steamcommunity.com"

// fetchTimeout bounds each HTTP request (the profile XML and the picture).
const fetchTimeout = 8 * time.Second

// maxBodyBytes caps the profile XML and the picture, so a hostile response
// cannot fill the disk or the memory.
const maxBodyBytes = 2 << 20

// userAgent identifies the client to Steam. It names the app and the purpose
// only, and carries no user data.
const userAgent = "Spectra desktop app (player profile picture lookup)"

// steamID64Base is the SteamID64 of universe 1, account 0: every individual
// account's id is at or above it. Smaller ids are not 64-bit Steam ids.
const steamID64Base = 76561197960265728

// Store is the part of the store the fetcher uses.
type Store interface {
	AvatarSteamIDsDue(matchID, before int64) ([]string, error)
	RecordAvatarRequest(steamID string, at int64, status string) error
}

// Fetcher requests pictures and writes them into Dir.
type Fetcher struct {
	St     Store
	Dir    string
	Base   string // scheme and host of the profile site; profileBase when empty
	Client *http.Client
	Now    func() time.Time // nil ⇒ time.Now
}

// NewFetcher returns a fetcher for the real Steam host, writing into dir.
func NewFetcher(st Store, dir string) *Fetcher {
	return &Fetcher{
		St:     st,
		Dir:    dir,
		Base:   profileBase,
		Client: &http.Client{Timeout: fetchTimeout},
	}
}

func (f *Fetcher) now() time.Time {
	if f.Now != nil {
		return f.Now()
	}
	return time.Now()
}

// ValidSteamID reports whether id is a 64-bit Steam id of a human player:
// a decimal uint64 in the individual-account range, not the synthetic bot
// key. Bots and malformed ids are never fetched.
func ValidSteamID(id string) bool {
	v, err := strconv.ParseUint(id, 10, 64)
	if err != nil {
		return false
	}
	return v >= steamID64Base && !models.IsBotKey(v)
}

// ParseProfileXML returns the picture URL of a Steam profile's XML
// (?xml=1): avatarFull, or avatarMedium when avatarFull is absent.
func ParseProfileXML(r io.Reader) (string, error) {
	var p struct {
		AvatarFull   string `xml:"avatarFull"`
		AvatarMedium string `xml:"avatarMedium"`
	}
	if err := xml.NewDecoder(r).Decode(&p); err != nil {
		return "", fmt.Errorf("couldn't read the profile: %w", err)
	}
	if s := strings.TrimSpace(p.AvatarFull); s != "" {
		return s, nil
	}
	if s := strings.TrimSpace(p.AvatarMedium); s != "" {
		return s, nil
	}
	return "", fmt.Errorf("the profile has no picture")
}

// Fetch downloads one player's picture into Dir as <steam_id>.jpg or
// <steam_id>.png, replacing any earlier file for that player. It does not
// touch the database; RequestMatch owns the request record.
func (f *Fetcher) Fetch(ctx context.Context, steamID string) error {
	base := f.Base
	if base == "" {
		base = profileBase
	}
	body, err := f.get(ctx, base+"/profiles/"+steamID+"/?xml=1", maxBodyBytes)
	if err != nil {
		return err
	}
	picURL, err := ParseProfileXML(bytes.NewReader(body))
	if err != nil {
		return err
	}
	if u, perr := url.Parse(picURL); perr != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return fmt.Errorf("the picture address is not a web address")
	}
	img, ctype, err := f.getImage(ctx, picURL)
	if err != nil {
		return err
	}
	ext, ok := extFor(ctype, picURL)
	if !ok {
		return fmt.Errorf("the picture is not a jpeg or png (%q)", ctype)
	}
	return f.write(steamID, ext, img)
}

// get performs a GET and returns the body (at most limit bytes; a longer
// body is an error).
func (f *Fetcher) get(ctx context.Context, target string, limit int64) ([]byte, error) {
	body, _, err := f.do(ctx, target, limit)
	return body, err
}

func (f *Fetcher) getImage(ctx context.Context, target string) ([]byte, string, error) {
	return f.do(ctx, target, maxBodyBytes)
}

func (f *Fetcher) do(ctx context.Context, target string, limit int64) ([]byte, string, error) {
	ctx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, "", fmt.Errorf("couldn't build the request: %w", err)
	}
	req.Header.Set("User-Agent", userAgent)
	client := f.Client
	if client == nil {
		client = &http.Client{Timeout: fetchTimeout}
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, "", fmt.Errorf("couldn't reach the profile site: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("the profile site answered %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, "", fmt.Errorf("couldn't read the response: %w", err)
	}
	if int64(len(body)) > limit {
		return nil, "", fmt.Errorf("the response is larger than %d bytes", limit)
	}
	return body, resp.Header.Get("Content-Type"), nil
}

// extFor maps a picture's content type to its file extension. A missing or
// generic content type falls back to the URL's extension.
func extFor(ctype, picURL string) (string, bool) {
	ct := strings.ToLower(strings.TrimSpace(strings.SplitN(ctype, ";", 2)[0]))
	switch ct {
	case "image/jpeg", "image/jpg":
		return ".jpg", true
	case "image/png":
		return ".png", true
	}
	if ct != "" && ct != "application/octet-stream" {
		return "", false
	}
	switch strings.ToLower(filepath.Ext(stripQuery(picURL))) {
	case ".jpg", ".jpeg":
		return ".jpg", true
	case ".png":
		return ".png", true
	}
	return "", false
}

func stripQuery(u string) string {
	if i := strings.IndexAny(u, "?#"); i >= 0 {
		return u[:i]
	}
	return u
}

// write stores the picture atomically (temp file, then rename) and removes a
// stale file of the other extension, so each player has one picture.
//
// File side-effect audit (write-back plan §4.7): called from Fetch, whose
// caller RequestMatch records the request in the store right afterwards —
// the picture lands FIRST and the store write follows, the import case's
// ordering (§4.7 case 2's shape). No fence: no file action here waits on a
// commit, and losing the record that follows (or landing it late) only
// re-requests the picture after RequestInterval — safe either way.
func (f *Fetcher) write(steamID, ext string, img []byte) error {
	if err := os.MkdirAll(f.Dir, 0o755); err != nil {
		return fmt.Errorf("couldn't create the pictures folder: %w", err)
	}
	final := filepath.Join(f.Dir, steamID+ext)
	tmp := final + ".tmp"
	if err := os.WriteFile(tmp, img, 0o644); err != nil {
		return fmt.Errorf("couldn't write the picture: %w", err)
	}
	if err := atomicfile.Rename(tmp, final); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("couldn't save the picture: %w", err)
	}
	for _, other := range []string{".jpg", ".png"} {
		if other != ext {
			_ = os.Remove(filepath.Join(f.Dir, steamID+other))
		}
	}
	return nil
}

// RequestMatch requests the pictures of a match's players that are due (no
// request within RequestInterval), one at a time. Each attempt is recorded
// with its time, success or failure. It returns early only when ctx ends.
func (f *Fetcher) RequestMatch(ctx context.Context, matchID int64) error {
	now := f.now()
	ids, err := f.St.AvatarSteamIDsDue(matchID, now.Add(-RequestInterval).Unix())
	if err != nil {
		return err
	}
	for _, id := range ids {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if !ValidSteamID(id) {
			continue
		}
		status := "ok"
		if ferr := f.Fetch(ctx, id); ferr != nil {
			if ctx.Err() != nil {
				// Shut down mid-request: no attempt to record.
				return ctx.Err()
			}
			status = "failed"
			log.Printf("avatars: picture for player %s not stored: %v", id, ferr)
		}
		if rerr := f.St.RecordAvatarRequest(id, now.Unix(), status); rerr != nil {
			log.Printf("avatars: couldn't record the request for player %s: %v", id, rerr)
		}
	}
	return nil
}

// Service runs RequestMatch for queued matches on one worker goroutine.
type Service struct {
	f      *Fetcher
	queue  chan int64
	ctx    context.Context
	cancel context.CancelFunc
	done   chan struct{}
}

// Start launches the worker. Close stops it.
func Start(f *Fetcher) *Service {
	ctx, cancel := context.WithCancel(context.Background())
	s := &Service{f: f, queue: make(chan int64, 256), ctx: ctx, cancel: cancel, done: make(chan struct{})}
	go s.run()
	return s
}

// Enqueue asks for the pictures of one match's players. It never blocks: a
// full queue drops the request (logged), and the next import of a player
// asks again.
func (s *Service) Enqueue(matchID int64) {
	select {
	case s.queue <- matchID:
	default:
		log.Printf("avatars: queue full, match %d's pictures skipped", matchID)
	}
}

// Close stops the worker and waits for it to leave the current request.
func (s *Service) Close() {
	s.cancel()
	<-s.done
}

func (s *Service) run() {
	defer close(s.done)
	for {
		select {
		case <-s.ctx.Done():
			return
		case id := <-s.queue:
			if err := s.f.RequestMatch(s.ctx, id); err != nil && s.ctx.Err() == nil {
				log.Printf("avatars: match %d: %v", id, err)
			}
		}
	}
}

// fileName matches one stored picture: <steam_id>.jpg or <steam_id>.png.
var fileName = regexp.MustCompile(`^([0-9]{1,20})\.(jpg|png)$`)

// ValidFileName reports whether name is a stored picture's file name. The
// serving route whitelists with it, so no path segment can pass.
func ValidFileName(name string) bool {
	return fileName.MatchString(name)
}

// ContentType returns the MIME type of a stored picture's file name.
func ContentType(name string) string {
	if strings.HasSuffix(name, ".png") {
		return "image/png"
	}
	return "image/jpeg"
}

// Manifest maps each stored player's steam id to the URL the frontend loads
// the picture from, built from the directory on every call (never stale).
func Manifest(dir string) map[string]string {
	out := map[string]string{}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return out
	}
	for _, e := range entries {
		if e.IsDir() || !ValidFileName(e.Name()) {
			continue
		}
		id := strings.SplitN(e.Name(), ".", 2)[0]
		out[id] = "/api/avatars/" + e.Name()
	}
	return out
}
