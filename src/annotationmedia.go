package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"time"

	"github.com/ChristianWSmith/spectra/internal/annotation"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// mediaGrace is how long a picture no note holds is kept: a draft that is about to save keeps the
// picture it added, because adding it again refreshes its age.
const mediaGrace = 24 * time.Hour

// hashPath is the one shape a picture's URL may take: 64 lowercase hex digits.
var hashPath = regexp.MustCompile(`^[0-9a-f]{64}$`)

// AnnotationMediaService owns the annotation pictures' files (data.AnnotationMediaDir) and their
// rows. One mutex serialises ingest and sweep, so a file is never removed between the check that
// it is unused and its row's removal, and an ingest never writes a file the sweep is removing.
type AnnotationMediaService struct {
	st  *store.Store
	dir string
	mu  sync.Mutex
}

// mediaInfo is an ingested picture as the frontend shows it.
type mediaInfo struct {
	SHA256  string  `json:"sha256"`
	Mime    string  `json:"mime"`
	Width   int     `json:"width"`
	Height  int     `json:"height"`
	Seconds float64 `json:"seconds"`
}

// Ingest normalises one picture and stores it. The bytes are checked and re-encoded by
// internal/annotation; an identical picture is the same file.
func (m *AnnotationMediaService) Ingest(data io.Reader) (mediaInfo, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	raw, err := io.ReadAll(io.LimitReader(data, annotation.MaxImageBytes+1))
	if err != nil {
		return mediaInfo{}, fmt.Errorf("couldn't read the picture: %w", err)
	}
	pic, err := annotation.Normalize(raw)
	if err != nil {
		return mediaInfo{}, err
	}
	path := filepath.Join(m.dir, pic.SHA256)
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		if err := writeFileAtomic(m.dir, path, bytes.NewReader(pic.Bytes)); err != nil {
			return mediaInfo{}, err
		}
	}
	if err := m.st.PutAnnotationMedia(store.AnnotationMedia{SHA256: pic.SHA256, Kind: "image", Mime: pic.Mime,
		Size: len(pic.Bytes), Width: pic.Width, Height: pic.Height}, time.Now()); err != nil {
		return mediaInfo{}, err
	}
	return mediaInfo{SHA256: pic.SHA256, Mime: pic.Mime, Width: pic.Width, Height: pic.Height}, nil
}

// IngestAudio stores a voice note read from r. The bytes are copied to a temporary file in the
// media directory (there is no length limit, so nothing is held in memory), hashed as they are
// copied, checked against the WAV layout (internal/annotation, audio.go) and kept under their
// SHA-256. An identical recording is the same file.
func (m *AnnotationMediaService) IngestAudio(r io.Reader) (mediaInfo, error) {
	tmp, err := os.CreateTemp(m.dir, ".tmp-audio-*")
	if err != nil {
		return mediaInfo{}, fmt.Errorf("couldn't save the recording: %w", err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(tmp, h), r)
	if err != nil {
		_ = tmp.Close()
		return mediaInfo{}, fmt.Errorf("couldn't save the recording: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return mediaInfo{}, fmt.Errorf("couldn't save the recording: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return mediaInfo{}, fmt.Errorf("couldn't save the recording: %w", err)
	}
	in, err := os.Open(tmp.Name())
	if err != nil {
		return mediaInfo{}, fmt.Errorf("couldn't save the recording: %w", err)
	}
	defer func() { _ = in.Close() }()
	if _, err := annotation.ReadWAVHead(in, n); err != nil {
		return mediaInfo{}, err
	}
	sha := hex.EncodeToString(h.Sum(nil))
	m.mu.Lock()
	defer m.mu.Unlock()
	path := filepath.Join(m.dir, sha)
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		if err := os.Rename(tmp.Name(), path); err != nil {
			return mediaInfo{}, fmt.Errorf("couldn't save the recording: %w", err)
		}
	}
	if err := m.st.PutAnnotationMedia(store.AnnotationMedia{SHA256: sha, Kind: "audio", Mime: annotation.AudioMime,
		Size: int(n)}, time.Now()); err != nil {
		return mediaInfo{}, err
	}
	return mediaInfo{SHA256: sha, Mime: annotation.AudioMime, Seconds: annotation.AudioSeconds(n)}, nil
}

// writeFileAtomic copies r to a temp file in dir, fsyncs it, renames it to path and fsyncs dir.
func writeFileAtomic(dir, path string, r io.Reader) error {
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return fmt.Errorf("couldn't save the picture: %w", err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := io.Copy(tmp, r); err != nil {
		tmp.Close()
		return fmt.Errorf("couldn't save the picture: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("couldn't save the picture: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("couldn't save the picture: %w", err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("couldn't save the picture: %w", err)
	}
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
	return nil
}

// serveMedia writes one picture by its hash. Only the validated hash names a file.
func (m *AnnotationMediaService) serveMedia(w http.ResponseWriter, r *http.Request, sha string) {
	if !hashPath.MatchString(sha) {
		http.NotFound(w, r)
		return
	}
	row, err := m.st.AnnotationMediaOf(sha)
	if errors.Is(err, store.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	f, err := os.Open(filepath.Join(m.dir, sha))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", row.Mime)
	w.Header().Set("Content-Length", fmt.Sprint(row.Size))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	if r.Method == http.MethodHead {
		return
	}
	_, _ = io.Copy(w, f)
}

// handleAnnotationMedia serves the annotation media routes: POST /api/annotation-media/ ingests
// the request body as a picture, POST /api/annotation-media/audio as a voice note, and GET and HEAD
// /api/annotation-media/<sha256> serves a file.
func handleAnnotationMedia(m *AnnotationMediaService, w http.ResponseWriter, r *http.Request, p string) {
	if p == "audio" {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		info, err := m.IngestAudio(r.Body)
		if err != nil {
			var ref *annotation.Refusal
			if errors.As(err, &ref) {
				http.Error(w, ref.Code, http.StatusUnprocessableEntity)
				return
			}
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(info)
		return
	}
	if p == "" {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		info, err := m.Ingest(r.Body)
		if err != nil {
			var ref *annotation.Refusal
			if errors.As(err, &ref) {
				http.Error(w, ref.Code, http.StatusUnprocessableEntity)
				return
			}
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(info)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	m.serveMedia(w, r, p)
}

// Sweep removes the pictures no note holds whose row is older than the grace period, and any file
// in the directory that has no row and is older than the grace period. The row goes first, in a
// writer op; the file follows only once the row is gone.
func (m *AnnotationMediaService) Sweep(now time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cutoff := now.Add(-mediaGrace)
	cands, err := m.st.UnreferencedMediaBefore(cutoff)
	if err != nil {
		return err
	}
	if err := m.st.DropUnreferencedMedia(cands, cutoff); err != nil {
		return err
	}
	gone, err := m.st.MissingAnnotationMedia(cands)
	if err != nil {
		return err
	}
	for _, h := range gone {
		if err := os.Remove(filepath.Join(m.dir, h)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("couldn't remove a picture: %w", err)
		}
	}
	entries, err := os.ReadDir(m.dir)
	if err != nil {
		return fmt.Errorf("couldn't read the pictures: %w", err)
	}
	for _, e := range entries {
		info, err := e.Info()
		if err != nil || info.ModTime().After(cutoff) {
			continue
		}
		missing, err := m.st.MissingAnnotationMedia([]string{e.Name()})
		if err != nil || len(missing) == 0 {
			continue
		}
		if err := os.Remove(filepath.Join(m.dir, e.Name())); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("couldn't remove a picture: %w", err)
		}
	}
	return nil
}
