package sidecar

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/klauspost/compress/zstd"
)

// ErrNoSidecar reports that a match directory does not hold a sidecar
// (missing directory or files) — callers treat it as "no replay data",
// not as a failure (HasSidecar=false is not an error).
var ErrNoSidecar = errors.New("this match has no replay data")

// Reader serves meta lookups and decompressed frame ranges from a match's
// sidecar. The frontend never decodes zstd: ranges come back as the raw
// q16 stream (HTTP asset-server route).
type Reader struct {
	dir     string
	meta    Meta
	blocks  []idxEntry
	binSize int64

	// state stream (state.go) — zero/absent = fail soft via ErrNoState.
	stateBlocks []idxEntry
	stateSize   int64
	hasState    bool
}

// ReadMeta reads only meta.json from a match's sidecar directory: the
// sidecar's own existence gate for readers that need the header alone (the
// voice routes and reads). A missing meta.json is ErrNoSidecar; a corrupt
// one is a plain error.
func ReadMeta(dir string) (Meta, error) {
	raw, err := os.ReadFile(filepath.Join(dir, MetaName))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return Meta{}, ErrNoSidecar
		}
		return Meta{}, fmt.Errorf("couldn't read the match metadata: %w", err)
	}
	var meta Meta
	if err := json.Unmarshal(raw, &meta); err != nil {
		return Meta{}, fmt.Errorf("couldn't read the match metadata: %w", err)
	}
	return meta, nil
}

// Open reads meta.json, positions.idx and stats positions.bin. Missing
// files yield ErrNoSidecar; present-but-corrupt files yield other errors.
// The state stream is optional: it is loaded only when its files exist (a
// match without them keeps HasState=false, no error).
func Open(dir string) (*Reader, error) {
	meta, err := ReadMeta(dir)
	if err != nil {
		return nil, err
	}
	idxRaw, err := os.ReadFile(filepath.Join(dir, IdxName))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, ErrNoSidecar
		}
		return nil, fmt.Errorf("couldn't read the positions index: %w", err)
	}
	blocks, err := parseIdxEntries(idxRaw)
	if err != nil {
		return nil, err
	}
	binInfo, err := os.Stat(filepath.Join(dir, BinName))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, ErrNoSidecar
		}
		return nil, fmt.Errorf("couldn't read the positions file: %w", err)
	}
	r := &Reader{dir: dir, meta: meta, blocks: blocks, binSize: binInfo.Size()}
	if err := r.openState(); err != nil {
		return nil, err
	}
	return r, nil
}

// openState loads the optional state stream (see Open). Absence of either
// file (or both) means no stream — fail soft, not corrupt.
func (r *Reader) openState() error {
	stateIdx, err := os.ReadFile(filepath.Join(r.dir, StateIdxName))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil // no stream — absent
		}
		return fmt.Errorf("couldn't read the state index: %w", err)
	}
	stateBlocks, err := parseIdxEntries(stateIdx)
	if err != nil {
		return err
	}
	stateInfo, err := os.Stat(filepath.Join(r.dir, StateBinName))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil // torn pair — absent beats serving half a stream
		}
		return fmt.Errorf("couldn't read the state file: %w", err)
	}
	r.stateBlocks = stateBlocks
	r.stateSize = stateInfo.Size()
	r.hasState = true
	return nil
}

// HasState reports whether the match carries the state stream (a match
// without it returns false; capability for the /state route).
func (r *Reader) HasState() bool { return r.hasState }

// Meta returns the sidecar header read at Open.
func (r *Reader) Meta() Meta { return r.meta }

// frameRange clamps a [fromFrame, toFrame) request against the meta's
// frame count: fromFrame clamps to [0, Frames]; toFrame <= fromFrame or
// toFrame > Frames means Frames (i.e. "through the end"), so (0, 0) is
// the whole match. THE range contract, in one place for ReadRange and
// LoadProgress.
func (r *Reader) frameRange(fromFrame, toFrame int) (int, int) {
	frames := r.meta.Frames
	if fromFrame < 0 {
		fromFrame = 0
	}
	if fromFrame > frames {
		fromFrame = frames
	}
	if toFrame <= fromFrame || toFrame > frames {
		toFrame = frames
	}
	return fromFrame, toFrame
}

// visitRangeStream opens positions.bin and its decompressor exactly once
// and walks every zstd block intersecting the clamped [fromFrame,
// toFrame) range in order, calling visit with each block's IN-RANGE frame
// bytes (whole frames only — a block boundary never splits one) and the
// running count of in-range frames delivered so far. THE shared block
// walk: ReadRange concatenates the visits into the raw q16 stream,
// LoadProgress decodes them per visit (which is what gives an honest
// per-block progress denominator without re-opening anything). The
// corrupt-index checks and the walked-vs-index frame-count integrity
// check live here, once. visit errors propagate unwrapped; read errors
// carry the messages the walk has always produced.
func (r *Reader) visitRangeStream(fromFrame, toFrame int, visit func(delivered int, data []byte) error) error {
	fromFrame, toFrame = r.frameRange(fromFrame, toFrame)
	if fromFrame >= toFrame || len(r.blocks) == 0 {
		return nil
	}

	f, err := os.Open(filepath.Join(r.dir, BinName))
	if err != nil {
		return fmt.Errorf("couldn't open the positions file: %w", err)
	}
	defer func() { _ = f.Close() }()
	dec, err := zstd.NewReader(nil)
	if err != nil {
		return fmt.Errorf("couldn't decompress the positions data: %w", err)
	}
	defer dec.Close()

	delivered := 0
	for i, b := range r.blocks {
		blockStart := int(b.firstFrame)
		blockEnd := blockStart + int(b.frameCount)
		if blockStart >= toFrame || blockEnd <= fromFrame {
			continue
		}
		end := r.binSize
		if i+1 < len(r.blocks) {
			end = int64(r.blocks[i+1].byteOffset)
		}
		size := end - int64(b.byteOffset)
		if size < 0 || int64(b.byteOffset)+size > r.binSize {
			return errCorrupt("index offset outside file")
		}
		if size == 0 {
			continue
		}
		raw := make([]byte, size)
		if _, err := f.ReadAt(raw, int64(b.byteOffset)); err != nil {
			return fmt.Errorf("couldn't read the positions data: %w", err)
		}
		data, err := dec.DecodeAll(raw, nil)
		if err != nil {
			return fmt.Errorf("couldn't decompress the positions data: %w", err)
		}
		var chunk []byte
		off, walked, inRange := 0, 0, 0
		for off < len(data) {
			n, err := frameLen(data, off)
			if err != nil {
				return err
			}
			global := blockStart + walked
			if global >= fromFrame && global < toFrame {
				chunk = append(chunk, data[off:off+n]...)
				inRange++
			}
			off += n
			walked++
		}
		if walked != int(b.frameCount) {
			return fmt.Errorf("the block at frame %d holds %d frames, but the index says %d",
				blockStart, walked, b.frameCount)
		}
		if inRange == 0 {
			continue // the intersection test above makes this unreachable; kept for clarity
		}
		delivered += inRange
		if err := visit(delivered, chunk); err != nil {
			return err
		}
	}
	return nil
}

// ReadRange returns the decompressed raw stream of whole frames
// [fromFrame, toFrame). fromFrame clamps to [0, Frames]; toFrame <=
// fromFrame or toFrame > Frames means Frames (i.e. "through the end"), so
// ReadRange(0, 0) is the whole match. Only the zstd blocks intersecting
// the range are read and decompressed. The result is the q16 stream —
// see the package doc for the frame layout. The walk itself is
// visitRangeStream; this simply concatenates its per-block chunks.
func (r *Reader) ReadRange(fromFrame, toFrame int) ([]byte, error) {
	out := []byte{}
	err := r.visitRangeStream(fromFrame, toFrame, func(_ int, data []byte) error {
		out = append(out, data...)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// ReadStateRange returns the decompressed state records (raw bytes —
// DecodeStateRecords decodes them) whose frame lies in [fromFrame,
// toFrame). Unlike the positions range, `to <= from` (or beyond the
// record maximum) means "through the end" and fromFrame clamps to >= 0;
// whole zstd blocks intersecting the range are returned, records inside
// them are filtered by frame — blocks are independently decodable (every
// record carries its absolute frame), so no baseline from outside the
// range is ever needed. ErrNoState when the match has no state stream.
func (r *Reader) ReadStateRange(fromFrame, toFrame int) ([]byte, error) {
	if !r.hasState {
		return nil, ErrNoState
	}
	if fromFrame < 0 {
		fromFrame = 0
	}
	unbounded := toFrame <= fromFrame // 0,0 (or inverted) = whole stream

	f, err := os.Open(filepath.Join(r.dir, StateBinName))
	if err != nil {
		return nil, fmt.Errorf("couldn't open the state file: %w", err)
	}
	defer func() { _ = f.Close() }()
	dec, err := zstd.NewReader(nil)
	if err != nil {
		return nil, fmt.Errorf("couldn't decompress the state data: %w", err)
	}
	defer dec.Close()

	var out []byte
	for i, b := range r.stateBlocks {
		start := int(b.firstFrame)
		if !unbounded && start >= toFrame {
			break // blocks are ordered by firstFrame
		}
		// Block i covers frames [firstFrame_i, firstFrame_{i+1}); skip
		// blocks entirely below fromFrame.
		next := int(^uint(0) >> 1) // math.MaxInt without the import
		if i+1 < len(r.stateBlocks) {
			next = int(r.stateBlocks[i+1].firstFrame)
		}
		if next <= fromFrame {
			continue
		}
		end := r.stateSize
		if i+1 < len(r.stateBlocks) {
			end = int64(r.stateBlocks[i+1].byteOffset)
		}
		size := end - int64(b.byteOffset)
		if size < 0 || int64(b.byteOffset)+size > r.stateSize {
			return nil, errCorrupt("state index offset outside file")
		}
		if size == 0 {
			continue
		}
		raw := make([]byte, size)
		if _, err := f.ReadAt(raw, int64(b.byteOffset)); err != nil {
			return nil, fmt.Errorf("couldn't read the state data: %w", err)
		}
		data, err := dec.DecodeAll(raw, nil)
		if err != nil {
			return nil, fmt.Errorf("couldn't decompress the state data: %w", err)
		}
		off, walked, prev := 0, 0, -1
		for off < len(data) {
			rec, n, err := decodeStateRecordAt(data, off)
			if err != nil {
				return nil, err
			}
			if rec.Frame < prev {
				return nil, errCorrupt("state frames not monotonic")
			}
			prev = rec.Frame
			if rec.Frame >= fromFrame && (unbounded || rec.Frame < toFrame) {
				out = append(out, data[off:n]...)
			}
			off = n
			walked++
		}
		if walked != int(b.frameCount) {
			return nil, fmt.Errorf("the state block at frame %d holds %d records, but the index says %d",
				start, walked, b.frameCount)
		}
	}
	return out, nil
}

// decodeFrameHeader exposes one frame's tick + mask for tests and callers
// walking a ReadRange result (payload follows the 6-byte header, 8 bytes
// per set bit in ascending slot order).
func decodeFrameHeader(data []byte, off int) (tick int32, mask uint16, err error) {
	if off+6 > len(data) {
		return 0, 0, errCorrupt("truncated frame header")
	}
	tick = int32(binary.LittleEndian.Uint32(data[off : off+4]))
	mask = binary.LittleEndian.Uint16(data[off+4 : off+6])
	return tick, mask, nil
}
