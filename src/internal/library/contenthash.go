package library

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
	"github.com/klauspost/compress/zstd"
)

// reprocessContentChanged is the player-facing refusal of a reprocess whose
// demo file no longer holds the content the match was imported from.
const reprocessContentChanged = "This demo file changed since the match was imported, so the match was left as it was. Put the original file back to reparse it, or import the new file as a new match."

// The content hash is SHA-256 of the DECOMPRESSED demo stream: the bytes the
// parser reads, so a .dem and its .dem.zst give the same value. Every job takes
// it in the hash stage, before the parse, in the same read that hashes the file
// (hashDemoFile): a .dem's content is its own bytes, so it costs nothing extra,
// and a .dem.zst is decoded once more in that read. An import refuses a demo
// whose content is already in the library before it copies or parses anything,
// and a reprocess refuses a file whose content changed.

// contentDrainChunk is the read size of drainStream.
const contentDrainChunk = 1 << 20

// sniffZstd reports whether f starts with the zstd magic and leaves f at offset 0.
func sniffZstd(f *os.File) (bool, error) {
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return false, err
	}
	var magic [4]byte
	n, _ := io.ReadFull(f, magic[:]) // short files just aren't zstd
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return false, err
	}
	return n == len(zstdMagic) && string(magic[:]) == string(zstdMagic), nil
}

// drainStream reads r to its end and discards the bytes. Its job is to feed a
// TeeReader every byte of the stream; it stops at the first read error or when
// ctx is cancelled, and reports which.
func drainStream(ctx context.Context, r io.Reader) error {
	buf := make([]byte, contentDrainChunk)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		_, err := r.Read(buf)
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

// demoHashes is what the hash stage learns from one read of a demo file.
type demoHashes struct {
	raw     string // SHA-256 of the file's bytes (matches.sha256)
	content string // SHA-256 of the decompressed stream (match_content_identity); equal to raw for a .dem
	size    int64  // the file's size in bytes
}

// hashDemoFile reads the file once, from its start: its bytes are hashed as
// they come (raw), and a zstd file is also decoded in that same read so its
// decompressed stream is hashed (content). onRead receives the running count of
// file bytes read. A read error, a damaged zstd stream or a cancelled ctx fails
// the whole hash: a prefix's hash is never used.
func hashDemoFile(ctx context.Context, f *os.File, onRead func(consumed int64)) (demoHashes, error) {
	isZstd, err := sniffZstd(f)
	if err != nil {
		return demoHashes{}, err
	}
	rawHash := sha256.New()
	cr := &countingReader{r: f, onRead: onRead}
	file := io.TeeReader(cr, rawHash)
	if !isZstd {
		if err := drainStream(ctx, file); err != nil {
			return demoHashes{}, err
		}
		sum := hex.EncodeToString(rawHash.Sum(nil))
		return demoHashes{raw: sum, content: sum, size: cr.read}, nil
	}
	dec, err := zstd.NewReader(file)
	if err != nil {
		return demoHashes{}, err
	}
	defer dec.Close()
	contentHash := sha256.New()
	if err := drainStream(ctx, io.TeeReader(dec, contentHash)); err != nil {
		return demoHashes{}, err
	}
	// The decoder reads the file to its end (a zstd file is whole frames), so
	// every byte has passed through the raw hash by now.
	return demoHashes{
		raw:     hex.EncodeToString(rawHash.Sum(nil)),
		content: hex.EncodeToString(contentHash.Sum(nil)),
		size:    cr.read,
	}, nil
}

// reprocessContentRefusal decides whether a reprocess may run on a file whose
// content hash is content: the match's stored identity must equal it. A match
// with no identity (its import never reached the end of the parse) has no data
// to protect, so a repaired or re-downloaded file may be parsed. It returns the
// refusal text ("" when the reprocess may run), or an error when the check
// itself could not be made.
func (im *Importer) reprocessContentRefusal(matchID int64, content string) (string, error) {
	stored, err := im.st.ContentSHA256(matchID)
	if errors.Is(err, store.ErrNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if content != stored {
		return reprocessContentChanged, nil
	}
	return "", nil
}

// refuseReprocess ends a reprocess job without touching its match: the match
// row goes back to the state Reprocess took it from (prior; it was only
// queued), and the job fails with msg. A reprocess that fails this way is not
// an import failure, so the match is not marked failed.
func (im *Importer) refuseReprocess(jobID, matchID int64, prior matchLifecycle, msg string) {
	if err := im.st.SetMatchStatus(matchID, prior.status, prior.errMsg); err != nil {
		terminalWrite("match restore", jobID, matchID, models.StageQueued, err)
	}
	if err := im.st.UpdateJob(jobID, models.JobFailed, models.StageQueued, 0, msg); err != nil {
		terminalWrite("job failed", jobID, matchID, models.StageQueued, err)
	}
	im.emitEvent(EventJobDone, JobDoneEvent{JobID: jobID, MatchID: matchID, Status: models.JobFailed, Error: msg})
	im.emitEvent(EventLibraryChanged, LibraryChangedEvent{})
}

// refuseDuplicate ends an import whose demo is already in the library (or is
// being imported right now): the job fails with the duplicate's match id, and
// no row, copy or sidecar is made.
func (im *Importer) refuseDuplicate(jobID, existing int64) {
	msg := fmt.Sprintf("already imported (match %d)", existing)
	if err := im.st.UpdateJob(jobID, models.JobFailed, models.StageQueued, 0, msg); err != nil {
		terminalWrite("job failed", jobID, existing, models.StageQueued, err)
	}
	im.emitEvent(EventJobDone, JobDoneEvent{JobID: jobID, MatchID: existing, Status: models.JobFailed, Error: msg})
	im.emitEvent(EventLibraryChanged, LibraryChangedEvent{})
}

// releaseClaim drops an import's content claim once the import has ended. It
// takes the content sha's gate, so the claim leaves between two duplicate
// checks, never inside one: a check either sees the identity row the import
// wrote, or the claim it still held.
func (im *Importer) releaseClaim(content string, matchID int64) {
	release := im.sha.lock(content)
	defer release()
	im.mu.Lock()
	defer im.mu.Unlock()
	if im.claims[content] == matchID {
		delete(im.claims, content)
	}
}
