package library

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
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
// parser reads, so a .dem and its .dem.zst give the same value. It is taken in
// the import's own pass over the stream (the tee after the zstd decoder in
// process), and it covers the whole stream even when the parser stops early:
// drainStream reads the rest once the parse has returned.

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
// TeeReader the bytes the parser did not need; it stops at the first read
// error or when ctx is cancelled, and reports which.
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

// contentSHA256 hashes a demo file's decompressed stream on its own, for the
// reprocess check that must run before the parse touches anything.
func contentSHA256(ctx context.Context, path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	isZstd, err := sniffZstd(f)
	if err != nil {
		return "", err
	}
	var r io.Reader = f
	if isZstd {
		dec, err := zstd.NewReader(f)
		if err != nil {
			return "", err
		}
		defer dec.Close()
		r = dec
	}
	h := sha256.New()
	if err := drainStream(ctx, io.TeeReader(r, h)); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// reprocessContentRefusal decides whether a reprocess may run on the file at
// path, whose raw sha is rawSHA. The match's raw sha equal means the same bytes,
// so the same content: no hash is read. Otherwise the file's content hash must
// equal the match's stored one. It returns the refusal text ("" when the
// reprocess may run), or an error when the check itself could not be made.
func (im *Importer) reprocessContentRefusal(ctx context.Context, matchID int64, path, rawSHA string) (string, error) {
	m, err := im.st.GetMatch(matchID)
	if err != nil {
		return "", err
	}
	if m.SHA256 == rawSHA {
		return "", nil
	}
	stored, err := im.st.ContentSHA256(matchID)
	if errors.Is(err, store.ErrNotFound) {
		// The match was never extracted (its import failed), so there is no data to
		// protect: a repaired or re-downloaded file may be parsed.
		return "", nil
	}
	if err != nil {
		return "", err
	}
	got, err := contentSHA256(ctx, path)
	if err != nil {
		return "", err
	}
	if got != stored {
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
