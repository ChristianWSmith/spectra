// Command demosearch is a read-only dev tool: it parses one demo (.dem or
// .dem.zst) with the production extractor, in memory, and prints the sound
// events and game events whose name contains a substring and whose tick lies
// in an inclusive range. Nothing is written to the library or to disk.
//
//	demosearch [-name substr] [-from tick] [-to tick] [-kind sounds|events|generic|all] [-json] <demo>
//	make demosearch ARGS='-name bounce -from 1000 -to 9000 golden/de_cache.dem.zst'
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/klauspost/compress/zstd"

	"github.com/ChristianWSmith/spectra/internal/extract"
	"github.com/ChristianWSmith/spectra/internal/models"
)

// zstdMagic is the 4-byte zstd frame magic (RFC 8878), as library.go sniffs it.
var zstdMagic = []byte{0x28, 0xb5, 0x2f, 0xfd}

// filter is the row selector: a case-insensitive name substring ("" matches
// every name) and an inclusive tick range (to < 0 means no upper bound).
type filter struct {
	name     string
	from, to int
}

// match reports whether a row with this name and tick passes the filter.
func (f filter) match(name string, tick int) bool {
	if f.name != "" && !strings.Contains(strings.ToLower(name), strings.ToLower(f.name)) {
		return false
	}
	if tick < f.from {
		return false
	}
	return f.to < 0 || tick <= f.to
}

// soundRow is one player sound (models.SoundEvent) as the tool prints it.
type soundRow struct {
	Tick     int    `json:"tick"`
	Round    int    `json:"round"`
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	Material string `json:"material,omitempty"`
	Team     string `json:"team,omitempty"`
	SteamID  string `json:"steamId"`
}

// eventRow is one typed game event (models.Event).
type eventRow struct {
	Tick     int    `json:"tick"`
	Round    int    `json:"round"`
	Name     string `json:"name"`
	Attacker string `json:"attacker,omitempty"`
	Victim   string `json:"victim,omitempty"`
	Weapon   string `json:"weapon,omitempty"`
}

// genericRow is one raw game event (models.GenericEvent).
type genericRow struct {
	Tick    int    `json:"tick"`
	Round   int    `json:"round"`
	Name    string `json:"name"`
	Who     string `json:"who,omitempty"`
	Payload string `json:"payload,omitempty"`
}

// result is the --json document.
type result struct {
	Sounds  []soundRow   `json:"sounds,omitempty"`
	Events  []eventRow   `json:"events,omitempty"`
	Generic []genericRow `json:"generic,omitempty"`
}

// selectRows applies the filter to every row of the chosen kinds, in the
// extractor's order (events, then sounds, then generic).
func selectRows(em *models.ExtractedMatch, f filter, kind string) result {
	var out result
	if kind == "sounds" || kind == "all" {
		for _, s := range em.SoundEvents {
			if f.match(s.SOSName, s.Tick) {
				out.Sounds = append(out.Sounds, soundRow{
					Tick: s.Tick, Round: s.Round, Name: s.SOSName, Kind: s.Kind,
					Material: s.Material, Team: s.TeamPrefix, SteamID: s.SteamID,
				})
			}
		}
	}
	if kind == "events" || kind == "all" {
		for _, e := range em.Events {
			if f.match(e.Kind, e.Tick) {
				out.Events = append(out.Events, eventRow{
					Tick: e.Tick, Round: e.Round, Name: e.Kind,
					Attacker: e.Attacker, Victim: e.Victim, Weapon: e.Weapon,
				})
			}
		}
	}
	if kind == "generic" || kind == "all" {
		for _, g := range em.GenericEvents {
			if f.match(g.Name, g.Tick) {
				out.Generic = append(out.Generic, genericRow{
					Tick: g.Tick, Round: g.Round, Name: g.Name, Who: g.Who, Payload: g.PayloadJSON,
				})
			}
		}
	}
	return out
}

// writeText prints the selected rows as aligned text, one section per kind.
func writeText(w io.Writer, r result) error {
	if len(r.Sounds) > 0 {
		if _, err := fmt.Fprintf(w, "== sounds (%d) ==\n", len(r.Sounds)); err != nil {
			return err
		}
		for _, s := range r.Sounds {
			if _, err := fmt.Fprintf(w, "tick=%-8d round=%-3d %-40s kind=%s material=%s team=%s steam=%s\n",
				s.Tick, s.Round, s.Name, s.Kind, s.Material, s.Team, s.SteamID); err != nil {
				return err
			}
		}
	}
	if len(r.Events) > 0 {
		if _, err := fmt.Fprintf(w, "== events (%d) ==\n", len(r.Events)); err != nil {
			return err
		}
		for _, e := range r.Events {
			if _, err := fmt.Fprintf(w, "tick=%-8d round=%-3d %-24s attacker=%s victim=%s weapon=%s\n",
				e.Tick, e.Round, e.Name, e.Attacker, e.Victim, e.Weapon); err != nil {
				return err
			}
		}
	}
	if len(r.Generic) > 0 {
		if _, err := fmt.Fprintf(w, "== generic (%d) ==\n", len(r.Generic)); err != nil {
			return err
		}
		for _, g := range r.Generic {
			if _, err := fmt.Fprintf(w, "tick=%-8d round=%-3d %-32s who=%s payload=%s\n",
				g.Tick, g.Round, g.Name, g.Who, g.Payload); err != nil {
				return err
			}
		}
	}
	return nil
}

// openDemo returns a reader over the raw demo bytes, decompressing a zstd
// stream. The returned close func releases the file and the decoder.
func openDemo(path string) (io.Reader, func(), error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	magic := make([]byte, len(zstdMagic))
	n, _ := io.ReadFull(f, magic)
	raw := io.MultiReader(bytes.NewReader(magic[:n]), f)
	if n != len(zstdMagic) || !bytes.Equal(magic, zstdMagic) {
		return raw, func() { _ = f.Close() }, nil
	}
	dec, err := zstd.NewReader(raw)
	if err != nil {
		_ = f.Close()
		return nil, nil, err
	}
	return dec, func() { dec.Close(); _ = f.Close() }, nil
}

func run(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("demosearch", flag.ContinueOnError)
	fs.SetOutput(stderr)
	name := fs.String("name", "", "case-insensitive substring of the sound (SOS) or event name")
	from := fs.Int("from", 0, "first tick (inclusive)")
	to := fs.Int("to", -1, "last tick (inclusive); -1 means no upper bound")
	kind := fs.String("kind", "all", "row kinds to print: sounds|events|generic|all")
	asJSON := fs.Bool("json", false, "print one JSON document instead of text")
	fs.Usage = func() {
		_, _ = fmt.Fprintln(stderr, "usage: demosearch [-name substr] [-from tick] [-to tick] [-kind sounds|events|generic|all] [-json] <demo.dem|demo.dem.zst>")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return err
	}
	switch *kind {
	case "sounds", "events", "generic", "all":
	default:
		return fmt.Errorf("-kind must be sounds, events, generic or all (got %q)", *kind)
	}
	if fs.NArg() != 1 {
		fs.Usage()
		return fmt.Errorf("exactly one demo path is required")
	}
	r, closeFn, err := openDemo(fs.Arg(0))
	if err != nil {
		return err
	}
	defer closeFn()
	em, err := extract.Parse(context.Background(), r, extract.ParseOptions{})
	if err != nil {
		return fmt.Errorf("parse %s: %w", fs.Arg(0), err)
	}
	res := selectRows(em, filter{name: *name, from: *from, to: *to}, *kind)
	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(res)
	}
	return writeText(stdout, res)
}

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		if err == flag.ErrHelp {
			os.Exit(0)
		}
		fmt.Fprintln(os.Stderr, "demosearch:", err)
		os.Exit(1)
	}
}
