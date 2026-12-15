package writeback

import (
	"errors"
	"fmt"
	"hash/crc32"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/klauspost/compress/zstd"
)

// SpillThreshold is the payload size above which a record's data leaves
// the journal file: a larger payload is zstd-compressed into
// wbj/<seq>.bin and the record carries only the spill's length and CRC
// (plan 4.5 item 3 — "starting at 256 KiB, which in practice means
// import payloads"). The decision is on the raw payload: compression
// never pulls a payload back under the line.
const SpillThreshold = 256 << 10

// spillInfo is what the record stores about a spill file: the on-disk
// (compressed) length and the crc32c of those exact bytes, so replay can
// detect a missing, short or damaged file before decompressing it.
type spillInfo struct {
	length int64
	crc    uint32
}

// spillStore is the wbj directory: one file per spilled record, named
// for the seq that references it. The codecs are shared by every spill
// and guarded for the short calls only, so a Queue racing a Close never
// touches a closed codec.
type spillStore struct {
	dir string
	enc *zstd.Encoder
	dec *zstd.Decoder
	mu  sync.RWMutex // guards enc/dec against close, nothing else
}

func newSpillStore(dir string) (*spillStore, error) {
	// Created once at open, with its own directory entry made durable
	// here: an acknowledgement never creates a directory — every spill
	// file later lands in a directory that already exists and is
	// durable (plan 4.5 item 3).
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	if err := syncDir(filepath.Dir(dir)); err != nil {
		return nil, fmt.Errorf("sync %s: %w", filepath.Dir(dir), err)
	}
	enc, err := zstd.NewWriter(nil)
	if err != nil {
		return nil, err
	}
	dec, err := zstd.NewReader(nil)
	if err != nil {
		_ = enc.Close()
		return nil, err
	}
	return &spillStore{dir: dir, enc: enc, dec: dec}, nil
}

func spillPath(dir string, seq uint64) string {
	return filepath.Join(dir, strconv.FormatUint(seq, 10)+".bin")
}

// write compresses payload and stores it directly under its final name —
// no tmp+rename. The journal record is the commit point, not the file's
// name, so atomic visibility buys nothing, and a rename is the one
// operation whose directory update is least certain on Windows (plan 4.5
// item 3). The file is fsynced, and its directory entry synced where the
// platform has one (syncDir), BEFORE the caller queues the record that
// references it — that ordering is what makes an interrupted write an
// orphan (deleted at open) rather than a record pointing at nothing.
func (s *spillStore) write(seq uint64, payload []byte) (spillInfo, error) {
	s.mu.RLock()
	comp := s.enc.EncodeAll(payload, nil)
	s.mu.RUnlock()
	path := spillPath(s.dir, seq)
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return spillInfo{}, fmt.Errorf("spill file %s: %w", path, err)
	}
	if _, err := f.Write(comp); err != nil {
		_ = f.Close()
		return spillInfo{}, fmt.Errorf("spill file %s: %w", path, err)
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return spillInfo{}, fmt.Errorf("spill file %s: fsync: %w", path, err)
	}
	if err := f.Close(); err != nil {
		return spillInfo{}, fmt.Errorf("spill file %s: close: %w", path, err)
	}
	if err := syncDir(s.dir); err != nil {
		return spillInfo{}, fmt.Errorf("spill file %s: sync dir: %w", path, err)
	}
	return spillInfo{length: int64(len(comp)), crc: crc32.Checksum(comp, crc32cTable)}, nil
}

// read loads a spill file and checks it against the record's own length
// and CRC before decompressing — the detection plan 4.5 item 3 asks for:
// "replay finds the journal record, checks the spill file's length and
// CRC, and Open refuses with an error naming the record". The caller
// wraps the error with the record's seq and kind.
func (s *spillStore) read(seq uint64, wantLen int64, wantCRC uint32) ([]byte, error) {
	path := spillPath(s.dir, seq)
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("spill file %s is missing: %w", path, err)
		}
		return nil, fmt.Errorf("spill file %s: %w", path, err)
	}
	if int64(len(raw)) != wantLen {
		return nil, fmt.Errorf("spill file %s is %d bytes, its record says %d", path, len(raw), wantLen)
	}
	if got := crc32.Checksum(raw, crc32cTable); got != wantCRC {
		return nil, fmt.Errorf("spill file %s fails its crc32c (got %08x, want %08x)", path, got, wantCRC)
	}
	s.mu.RLock()
	data, derr := s.dec.DecodeAll(raw, nil)
	s.mu.RUnlock()
	if derr != nil {
		return nil, fmt.Errorf("spill file %s: decompress: %w", path, derr)
	}
	return data, nil
}

// clean removes every spill file whose seq is not in keep: a file no
// record references (a crash between the file and the record that
// commits it, or a torn tail's file) and one at or below durable_seq
// (its op is applied; replay never reads it again). Only <seq>.bin names
// are managed — anything else in the directory is left alone.
func (s *spillStore) clean(keep map[uint64]bool) error {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if !strings.HasSuffix(name, ".bin") {
			continue
		}
		seq, err := strconv.ParseUint(strings.TrimSuffix(name, ".bin"), 10, 64)
		if err != nil {
			continue // a name we never write: not ours to delete
		}
		if keep[seq] {
			continue
		}
		if err := os.Remove(filepath.Join(s.dir, name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}

// remove deletes one spill file (a refused queue's own write, or a
// trimmed record's leftover). A file that is already gone is not an
// error: the next open's sweep would delete it anyway.
func (s *spillStore) remove(seq uint64) error {
	if err := os.Remove(spillPath(s.dir, seq)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

func (s *spillStore) close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	encErr := s.enc.Close()
	s.dec.Close()
	return encErr
}
