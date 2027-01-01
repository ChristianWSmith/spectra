package library

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/extract"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
	"github.com/klauspost/compress/zstd"
)

// prefixParse is a parser that stops early: it reads the first bytes of the stream and returns
// a match with a player and a round, like fakeParse, so the import must drain the rest.
func prefixParse(ctx context.Context, r io.Reader, opts extract.ParseOptions) (*models.ExtractedMatch, error) {
	if _, err := io.ReadFull(r, make([]byte, 64)); err != nil {
		return nil, err
	}
	return &models.ExtractedMatch{
		Match:   models.Match{Map: testMap, TickRate: 64},
		Players: []models.Player{{SteamID: "100", Name: "tester", Side: "ct"}},
		Rounds:  []models.Round{{Number: 1, StartTick: 1, WinTick: 64}},
		Voice:   models.VoiceProvenance{Status: models.VoiceAbsent},
	}, nil
}

// demoPayload is a deterministic stream large enough to span many reads.
func demoPayload() []byte {
	var b bytes.Buffer
	for i := 0; b.Len() < 3<<20; i++ {
		b.WriteString("demo-frame-" + strconv.Itoa(i*7919%100003) + "\n")
	}
	return b.Bytes()
}

// zstdBytes compresses p as a .dem.zst file would hold it.
func zstdBytes(t *testing.T, p []byte) []byte {
	t.Helper()
	var out bytes.Buffer
	enc, err := zstd.NewWriter(&out)
	if err != nil {
		t.Fatalf("zstd writer: %v", err)
	}
	if _, err := enc.Write(p); err != nil {
		t.Fatalf("zstd write: %v", err)
	}
	if err := enc.Close(); err != nil {
		t.Fatalf("zstd close: %v", err)
	}
	return out.Bytes()
}

func sha256Hex(p []byte) string {
	sum := sha256.Sum256(p)
	return hex.EncodeToString(sum[:])
}

// importAndWait runs one import of path and returns its match id; the job must finish done.
func importAndWait(t *testing.T, im *Importer, st *store.Store, path string) int64 {
	t.Helper()
	jobID := im.Enqueue([]string{path})[0]
	waitStatus(t, st, jobID, models.JobDone)
	id := jobByID(t, st, jobID).MatchID
	if id == 0 {
		t.Fatalf("import of %s has no match link", path)
	}
	return id
}

// TestContentHashIsTheDecompressedStream pins the identity: a .dem and its .dem.zst give the same
// content hash and different raw hashes, and a parser that stops early still gets the whole
// stream hashed (the hash stage reads the whole file).
func TestContentHashIsTheDecompressedStream(t *testing.T) {
	payload := demoPayload()
	dir := t.TempDir()
	rawPath := filepath.Join(dir, "same.dem")
	zstPath := filepath.Join(dir, "same.dem.zst")
	if err := os.WriteFile(rawPath, payload, 0o644); err != nil {
		t.Fatalf("write dem: %v", err)
	}
	if err := os.WriteFile(zstPath, zstdBytes(t, payload), 0o644); err != nil {
		t.Fatalf("write zst: %v", err)
	}
	im, st := newTestImporterWith(t, Options{Parse: prefixParse})

	rawID := importAndWait(t, im, st, rawPath)
	want := sha256Hex(payload)
	got, err := st.ContentSHA256(rawID)
	if err != nil {
		t.Fatalf("ContentSHA256(%d): %v", rawID, err)
	}
	if got != want {
		t.Errorf("match %d content hash = %s, want the decompressed stream's %s", rawID, got, want)
	}
	// The .dem.zst is the same demo: its content is already in the library, so it is refused.
	job := waitStatus(t, st, im.Enqueue([]string{zstPath})[0], models.JobFailed)
	if want := "already imported (match " + itoa(rawID) + ")"; job.Error != want {
		t.Errorf("the .dem.zst error = %q, want %q", job.Error, want)
	}
	if fileSHA256(t, rawPath) == fileSHA256(t, zstPath) {
		t.Errorf("raw file hashes are equal; the .dem and .dem.zst should differ")
	}
}

// TestDrainStreamStopsOnErrorAndCancel pins the drain's two exits: a read error is reported (the
// import then fails rather than store a prefix's hash), and a cancelled context stops it first.
func TestDrainStreamStopsOnErrorAndCancel(t *testing.T) {
	boom := errors.New("disk fell over")
	broken := io.MultiReader(bytes.NewReader(make([]byte, 10)), errReader{boom})
	if err := drainStream(context.Background(), broken); !errors.Is(err, boom) {
		t.Errorf("drainStream over a failing reader = %v, want %v", err, boom)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := drainStream(ctx, bytes.NewReader(make([]byte, 10))); !errors.Is(err, context.Canceled) {
		t.Errorf("drainStream with a cancelled context = %v, want context.Canceled", err)
	}
}

type errReader struct{ err error }

func (e errReader) Read([]byte) (int, error) { return 0, e.err }

// TestImportRefusesTruncatedZstBeforeParse pins the import's answer to a damaged tail: the hash
// stage reads the stream to its end before anything else, so a truncated zstd frame fails the
// import with the file named as unreadable to its end, and no match row, copy or parse happens.
// The repaired file at the same path then imports.
func TestImportRefusesTruncatedZstBeforeParse(t *testing.T) {
	zst := zstdBytes(t, demoPayload())
	path := filepath.Join(t.TempDir(), "cut.dem.zst")
	if err := os.WriteFile(path, zst[:len(zst)*3/4], 0o644); err != nil {
		t.Fatalf("write truncated zst: %v", err)
	}
	im, st := newTestImporterWith(t, Options{Parse: prefixParse})
	jobID := im.Enqueue([]string{path})[0]
	job := waitStatus(t, st, jobID, models.JobFailed)
	if !strings.Contains(job.Error, "could not be read to its end") {
		t.Errorf("job error = %q, want the unreadable-to-its-end message", job.Error)
	}
	if job.MatchID != 0 {
		t.Errorf("a truncated demo linked match %d, want no match", job.MatchID)
	}

	if err := os.WriteFile(path, zst, 0o644); err != nil {
		t.Fatalf("write whole zst: %v", err)
	}
	id := importAndWait(t, im, st, path)
	if got, _ := st.ContentSHA256(id); got != sha256Hex(demoPayload()) {
		t.Errorf("identity of the repaired import = %s, want the whole stream's hash", got)
	}
}

// TestReprocessRefusesChangedContent pins the reprocess rule: a file whose content changed is
// refused before anything is touched (the job fails with the refusal, the match goes back to its
// prior state, and its sidecar meta stays as it was), while the same content re-compressed and an
// unchanged file are accepted.
func TestReprocessRefusesChangedContent(t *testing.T) {
	payload := demoPayload()
	path := filepath.Join(t.TempDir(), "change.dem")
	if err := os.WriteFile(path, payload, 0o644); err != nil {
		t.Fatalf("write dem: %v", err)
	}
	im, st := newTestImporterWith(t, Options{Parse: prefixParse})
	id := importAndWait(t, im, st, path)
	hash := sha256Hex(payload)

	// Unchanged bytes: accepted.
	reID, err := im.Reprocess(id)
	if err != nil {
		t.Fatalf("Reprocess unchanged: %v", err)
	}
	waitStatus(t, st, reID, models.JobDone)

	// The same content re-compressed: the raw sha changes, the content does not, so it is accepted.
	if err := os.WriteFile(path, zstdBytes(t, payload), 0o644); err != nil {
		t.Fatalf("rewrite as zst: %v", err)
	}
	reID, err = im.Reprocess(id)
	if err != nil {
		t.Fatalf("Reprocess re-compressed: %v", err)
	}
	waitStatus(t, st, reID, models.JobDone)
	if got, _ := st.ContentSHA256(id); got != hash {
		t.Fatalf("identity after re-compressed reprocess = %s, want %s", got, hash)
	}
	metaPath := filepath.Join(im.sidecarDir, strconv.FormatInt(id, 10), "meta.json")
	metaBefore, err := os.ReadFile(metaPath)
	if err != nil {
		t.Fatalf("read sidecar meta: %v", err)
	}
	before, err := st.GetMatch(id)
	if err != nil {
		t.Fatalf("GetMatch: %v", err)
	}

	// Free the managed copy so the reprocess reads the source file the user
	// changed; the content check must still refuse it.
	if _, err := im.RemoveManagedDemo(hash); err != nil {
		t.Fatalf("RemoveManagedDemo: %v", err)
	}

	// Different content under the same name: refused, and nothing moves.
	changed := append([]byte("changed "), payload...)
	if err := os.WriteFile(path, changed, 0o644); err != nil {
		t.Fatalf("rewrite changed: %v", err)
	}
	reID, err = im.Reprocess(id)
	if err != nil {
		t.Fatalf("Reprocess changed: %v", err)
	}
	job := waitStatus(t, st, reID, models.JobFailed)
	if !strings.Contains(job.Error, "changed since the match was imported") {
		t.Errorf("refusal = %q, want the content-changed message", job.Error)
	}
	after, err := st.GetMatch(id)
	if err != nil {
		t.Fatalf("GetMatch after refusal: %v", err)
	}
	if after.Status != before.Status || after.Error != before.Error {
		t.Errorf("match after refusal = status %q error %q, want %q %q", after.Status, after.Error, before.Status, before.Error)
	}
	if got, _ := st.ContentSHA256(id); got != hash {
		t.Errorf("identity after refusal = %s, want the stored %s", got, hash)
	}
	metaAfter, err := os.ReadFile(metaPath)
	if err != nil {
		t.Fatalf("read sidecar meta after refusal: %v", err)
	}
	if !bytes.Equal(metaBefore, metaAfter) {
		t.Errorf("sidecar meta changed by a refused reprocess")
	}
}

// TestContentHashOfGoldenDemo pins the identity on a real archived demo: the golden .dem.zst and
// its decompressed .dem (written to a temp dir at test time) hash to the same content value and
// to different raw values. Skipped when the golden pool is absent (git lfs pull).
func TestContentHashOfGoldenDemo(t *testing.T) {
	zstPath := filepath.Join("..", "..", "..", "golden", "de_anubis.dem.zst")
	if fi, err := os.Stat(zstPath); err != nil || fi.Size() < 1<<20 {
		t.Skipf("golden demo absent (run git lfs pull): %s", zstPath)
	}
	in, err := os.Open(zstPath)
	if err != nil {
		t.Fatalf("open golden: %v", err)
	}
	defer in.Close()
	dec, err := zstd.NewReader(in)
	if err != nil {
		t.Fatalf("zstd reader: %v", err)
	}
	defer dec.Close()
	demPath := filepath.Join(t.TempDir(), "de_anubis.dem")
	out, err := os.Create(demPath)
	if err != nil {
		t.Fatalf("create dem: %v", err)
	}
	if _, err := io.Copy(out, dec); err != nil {
		t.Fatalf("decompress golden: %v", err)
	}
	if err := out.Close(); err != nil {
		t.Fatalf("close dem: %v", err)
	}

	zstHash := hashDemoPath(t, zstPath).content
	demHash := hashDemoPath(t, demPath).content
	if zstHash != demHash {
		t.Errorf("content hashes differ: .zst %s, .dem %s", zstHash, demHash)
	}
	rawZst := fileSHA256(t, zstPath)
	rawDem := fileSHA256(t, demPath)
	if rawZst == rawDem {
		t.Errorf("raw hashes are equal (%s); they should differ between .dem and .dem.zst", rawZst)
	}
}

// hashDemoPath runs the import's hash stage over the file at path.
func hashDemoPath(t *testing.T, path string) demoHashes {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("open %s: %v", path, err)
	}
	defer f.Close()
	h, err := hashDemoFile(context.Background(), f, nil)
	if err != nil {
		t.Fatalf("hash %s: %v", path, err)
	}
	return h
}

// fileSHA256 is the raw SHA-256 of a file's bytes (the matches.sha256 of an import).
func fileSHA256(t *testing.T, path string) string {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("open %s: %v", path, err)
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		t.Fatalf("hash %s: %v", path, err)
	}
	return hex.EncodeToString(h.Sum(nil))
}
