package library

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/klauspost/compress/zstd"
	"google.golang.org/protobuf/proto"

	"github.com/ChristianWSmith/spectra/internal/extract"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/msg"
)

// demoWithHeader builds the first bytes of a CS2 demo: the filestamp, the 8
// skipped bytes, then a DEM_FileHeader command (pre-game tick) whose payload
// names mapName. The rest of the demo is omitted: the header read never needs
// it.
func demoWithHeader(t *testing.T, mapName string) []byte {
	t.Helper()
	payload, err := proto.Marshal(&msg.CDemoFileHeader{
		DemoFileStamp: proto.String("PBDEMS2\x00"), // required by the proto2 schema
		MapName:       proto.String(mapName),
	})
	if err != nil {
		t.Fatalf("marshal header: %v", err)
	}
	var b bytes.Buffer
	b.Write([]byte("PBDEMS2\x00"))
	b.Write(make([]byte, 8))
	b.WriteByte(byte(msg.EDemoCommands_DEM_FileHeader))
	b.Write(binary.AppendUvarint(nil, 0xffffffff)) // tick: pre-game
	b.Write(binary.AppendUvarint(nil, uint64(len(payload))))
	b.Write(payload)
	return b.Bytes()
}

func TestReadDemoMapName(t *testing.T) {
	raw := demoWithHeader(t, "de_mirage")

	var zst bytes.Buffer
	enc, err := zstd.NewWriter(&zst)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := enc.Write(raw); err != nil {
		t.Fatal(err)
	}
	if err := enc.Close(); err != nil {
		t.Fatal(err)
	}

	cases := map[string][]byte{
		"mirage.dem":     raw,
		"mirage.dem.zst": zst.Bytes(),
	}
	for name, content := range cases {
		path := writeDemo(t, name, string(content))
		got, err := readDemoMapName(path)
		if err != nil {
			t.Fatalf("%s: read header: %v", name, err)
		}
		if got != "de_mirage" {
			t.Fatalf("%s: map = %q, want de_mirage", name, got)
		}
	}
}

// TestReadDemoMapNameUnreadable: anything that is not a readable first
// command is an error (the caller treats it as an unknown map), never a
// panic and never a guessed name.
func TestReadDemoMapNameUnreadable(t *testing.T) {
	good := demoWithHeader(t, "de_mirage")
	cases := map[string]string{
		"fake bytes":   "not-really-a-demo",
		"empty":        "",
		"short prefix": "PBDEMS2",
		"hl2 demo":     "HL2DEMO\x00" + string(good[8:]),
		"wrong cmd":    string(good[:16]) + "\x02" + string(good[17:]),
		"truncated":    string(good[:len(good)-3]),
	}
	for name, content := range cases {
		path := writeDemo(t, "bad.dem", content)
		if got, err := readDemoMapName(path); err == nil {
			t.Fatalf("%s: map = %q, want an error", name, got)
		}
	}
	if _, err := readDemoMapName(filepath.Join(t.TempDir(), "missing.dem")); err == nil {
		t.Fatal("missing file: want an error")
	}
}

// TestEnqueueEarlyRefusesUnextractedHeaderMap: a demo whose header names a map
// with no extracted data is refused at Enqueue. The job fails with the same
// message the late gate uses, with no match row, no copy, no sidecar and no
// parse.
func TestEnqueueEarlyRefusesUnextractedHeaderMap(t *testing.T) {
	var parses atomic.Int32
	parse := func(ctx context.Context, r io.Reader, opts extract.ParseOptions) (*models.ExtractedMatch, error) {
		parses.Add(1)
		return fakeParse(ctx, r, opts)
	}
	im, st := newTestImporterWith(t, Options{Parse: parse})
	path := writeDemo(t, "mirage.dem", string(demoWithHeader(t, "de_mirage")))

	ids := im.Enqueue([]string{path})
	job := waitStatus(t, st, ids[0], models.JobFailed)
	want := mapNotExtractedMessage("de_mirage")
	if job.Error != want {
		t.Fatalf("job error = %q, want %q", job.Error, want)
	}
	if job.MatchID != 0 {
		t.Fatalf("job match id = %d, want 0 (no match row for an early refusal)", job.MatchID)
	}
	if n, err := st.CountMatches(""); err != nil || n != 0 {
		t.Fatalf("matches = %d (err %v), want 0", n, err)
	}
	if n := parses.Load(); n != 0 {
		t.Fatalf("parse calls = %d, want 0", n)
	}
	for _, dir := range []string{im.copyDir, im.sidecarDir} {
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatalf("read %s: %v", dir, err)
		}
		if len(entries) != 0 {
			t.Fatalf("%s has %d entries, want none", dir, len(entries))
		}
	}
}

// TestEnqueueAdmitsExtractedHeaderMap: a header naming an extracted map is
// admitted and imports as ready, through the normal pipeline.
func TestEnqueueAdmitsExtractedHeaderMap(t *testing.T) {
	im, st := newTestImporterWith(t, Options{Parse: fakeParse})
	path := writeDemo(t, "dust2.dem", string(demoWithHeader(t, testMap)))
	job := waitStatus(t, st, im.Enqueue([]string{path})[0], models.JobDone)
	m, err := st.GetMatch(job.MatchID)
	if err != nil {
		t.Fatalf("get match: %v", err)
	}
	if m.Status != models.StatusReady {
		t.Fatalf("match status = %q, want ready", m.Status)
	}
}
