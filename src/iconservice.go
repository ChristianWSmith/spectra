package main

import (
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/services/kvstore"

	"github.com/ChristianWSmith/spectra/internal/budget"
	"github.com/ChristianWSmith/spectra/internal/data"
	"github.com/ChristianWSmith/spectra/internal/mappack"
)

// IconService is the frontend-facing icon surface: extract the game's
// SVG silhouettes (weapons, utility, armor, bomb) and its death-notice
// glyphs from the user's own CS2 install into the app data dir, and
// report which names have an icon ready. Same
// acquisition posture as the radar map packs — Valve IP never ships;
// extraction runs locally on demand (frontend/public/maps/README.md).
// The per-map square logos are map content: the pack pass extracts them
// per selected map (mappack/maplogo.go), and this service's manifest
// lists them from the pack dir so every reader keeps one lookup.
//
// Icon keys are the canonical demoinfocs equipment names — the exact
// common.EquipmentType.String() strings the replay state stream's
// weapon/inventory fields carry ("AK-47", "Smoke Grenade",
// "Kevlar + Helmet", …) — so a lookup is one exact-match hit against
// whatever the stream already says; the death-notice glyphs key on the
// renderer's glyph names, and the map logos on the MAP name
// ("de_mirage", manifest half `maps`). A name with no icon (no CS2
// installed, file missing after a game update) is simply absent from the
// manifest: the frontend falls back to a text label.
type IconService struct {
	kvs *kvstore.KVStoreService
	// app is the handle the shared spectra:asset-progress emitter rides
	// (assetProgressFor in mappackservice.go) — nil in tests, which
	// simply means no emission.
	app *application.App
	// budget is the machine-wide work-token pool (internal/budget): the
	// icon job takes ONE shared token for its run (mappack.WithBudget).
	// nil (package tests) = unbudgeted no-op.
	budget *budget.Budget
}

// IconManifest is the one icons contract, returned by the service AND
// served at GET /api/icons/manifest.json (built fresh from the icons dir
// and the map-pack dir, never a stale manifest file):
//
//	{"extracted": bool, "count": N,
//	 "icons": {"<canonical name>": "/api/icons/<file>.svg", …},
//	 "maps": {"<map name>": "/api/mappack/<map>/logo.svg", …},
//	 "mapCount": N,
//	 "note": "…"}   // human-readable status, omitted when empty
//
// count and mapCount are SPLIT on purpose: count is the equipment +
// death-notice set (Settings' "Equipment icons" row reads it, and the
// Replay preload walks `icons` — folding the map logos in would drag
// ≈1.75 MB of SVGs into a preload that never draws one). The halves also
// come from different extractions: `icons` from the icons pass (icons/),
// `maps` from the map packs (maps/<map>/logo.svg — the logo is extracted
// WITH the map's radar and background, so only an extracted map carries
// one, and an older pack has none until it is re-read). `extracted` says
// the ICONS pass has run (the icons dir holds anything); map logos never
// turn it on by themselves. maps/mapCount are omitted when empty; `count`
// stays the `icons` size.
type IconManifest struct {
	Extracted bool              `json:"extracted"`
	Count     int               `json:"count"`
	Icons     map[string]string `json:"icons"`
	Maps      map[string]string `json:"maps,omitempty"`
	MapCount  int               `json:"mapCount,omitempty"`
	Note      string            `json:"note,omitempty"`
}

// GetIconManifest returns the current manifest from the extracted-icons
// directory and the map-pack root. extracted=false (with an empty icons
// map) simply means nothing has been extracted yet — not an error; the
// frontend decides whether to offer the one-time extraction prompt.
func (s *IconService) GetIconManifest() IconManifest {
	m := buildIconManifest(data.IconsDir(), data.MapsDir())
	if !m.Extracted {
		m.Note = "icons not extracted yet"
	}
	return m
}

// buildIconManifest turns the icons directory and the map-pack root into
// the served manifest: mappack lists both fresh (no stale manifest file),
// every icon URL points at this process's own /api/icons route and every
// logo URL at the pack route serving that map's own logo.svg
// (/api/mappack/<map>/logo.svg). Only files that are on disk list, so a
// pack an older extractor wrote (no logo yet) simply has no `maps` entry
// and its map shows the bare name.
func buildIconManifest(iconsDir, mapsDir string) IconManifest {
	files := mappack.IconFiles(iconsDir)
	icons := make(map[string]string, len(files))
	for name, file := range files {
		icons[name] = "/api/icons/" + file
	}
	m := IconManifest{
		Extracted: len(icons) > 0,
		Count:     len(icons),
		Icons:     icons,
	}
	if logos := mappack.MapLogos(mapsDir); len(logos) > 0 {
		maps := make(map[string]string, len(logos))
		for name, file := range logos {
			maps[name] = "/api/mappack/" + name + "/" + file
		}
		m.Maps = maps
		m.MapCount = len(maps)
	}
	return m
}
