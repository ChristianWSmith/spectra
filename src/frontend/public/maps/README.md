# Map packs

One directory per map under `frontend/public/maps/<mapName>/`.

**No map art ships with this directory — ever.** Official radar images are
Valve IP and are never bundled in public releases, and the app ships no
schematic stand-ins either. The map picture is the extracted tile pyramid
(`tiles/<section>/`, see below). A read always cuts the game's own radar image,
enlarged, into those tiles. A high-res render (the CS2 data window's *High-res
radars* list) draws the map from the game's 3D data into its own tiles, kept
beside the radar; the *Use high-res radar when available* setting picks which
one the app shows. When a map
has no tiles (not extracted yet, or the extraction of its tiles failed), every view shows a plain background in
the map's frame with the line "No picture for this map.", and the players,
zones and heat are drawn on it as usual. Real pixels come from the in-app
extractor reading the user's own local CS2 install (see *Acquisition posture*
below).

## Contract

```
maps/<mapName>/meta.json          required — numeric metadata only (see schema);
                                  picture-less packs are valid (the six bundled
                                  packs ship no tiles)
maps/<mapName>/tiles/<section>/   optional, never committed here: the map picture
                                  of one layer (section = the layer's id, default
                                  "default"): index.json, then <level>/<x>_<y>.webp.
                                  Extracted packs serve these from the app data dir
                                  instead. No index.json (or a tiles.unavailable
                                  mark) → no picture: the plain background.
```

### meta.json

```json
{
  "radar": { "width": 1024, "height": 1024 },
  "transform": { "pos_x": -2000.0, "pos_y": 3250.0, "scale": 5.5 },
  "layers": [
    {
      "id": "default",
      "name": "Upper",
      "width": 1024,
      "height": 1024,
      "z_min": -495,
      "z_max": 10000
    },
    {
      "id": "lower",
      "name": "Lower",
      "width": 1024,
      "height": 1024,
      "z_min": -10000,
      "z_max": -495
    }
  ],
  "sites": {},
  "spawns": {},
  "source": { "note": "provenance of the numbers above" }
}
```

- `transform` — the 3-parameter Valve overview model. World → radar-image
  pixels (Z-up, inverted Y):

  ```
  px = (wx - pos_x) / scale
  py = (pos_y - wy) / scale
  ```

  `pos_x`/`pos_y` are the world coordinates of the image's top-left corner;
  `scale` is world units per image pixel. Coverage:
  `[pos_x, pos_x + width*scale] × [pos_y - height*scale, pos_y]`.
- `radar.width`/`height` — the LOGICAL size of the map picture: the
  frame the `transform` maps world coordinates into (omitted together
  with `radar` when there is no picture). The tiles are cut from the
  same frame, so the picture's detail never shifts world mapping.
- `layers` — OPTIONAL (absent = the single-layer contract, unchanged from
  before). One entry per radar floor of a multi-floor map, **default
  first** (the extractor's order — the fallback layer for an unknown Z is
  index 0), each drawn as its own side-by-side panel in the replay
  canvas:
  - `id` — the section name (`default`, `lower`), which names the layer's
    tiles folder (`tiles/<id>/`); `name` — the display label drawn over the
    panel (`Upper`/`Lower`).
  - `width`/`height` — that layer's LOGICAL size (the same convention as
    `radar.width`/`height`).
  - `z_min`/`z_max` — the world-Z band the layer claims, from the map's
    own `resource/overviews/<map>.txt` `verticalsections` (real extracted
    values). Convention: **half-open `[z_min, z_max)`** — adjacent bands
    share a boundary value (Nuke: both layers meet at −495) and exactly
    the band whose `z_min` it is claims it. An entity whose Z is unknown
    or outside every band goes to the default layer (index 0).
  - `transform` — OPTIONAL per-layer override of the shared `transform`
    (a complete `{pos_x, pos_y, scale}`; anything partial/malformed
    inherits the shared one). Layers inherit by default — the shared
    transform is verified for Nuke; override only when a map's layer
    genuinely uses different bounds.
- **Elevation marks are not in `meta.json`.** The replay's above/below
  marks (where two floors overlap on one radar picture) come from the
  floors players have stood on in your imported matches. The server
  serves them at `GET /api/elevation/<map>` and the replay reads them on
  every open (`lib/replay/elevation.js`), so more matches on a map can
  only add to them. A stale `elevation_regions` key in an old `meta.json`
  is ignored.
- `sites` / `spawns` — optional fractions or world points (bombsite centers,
  spawn anchors) for future overlays; empty objects today.
- `source` — free-form provenance note (which overview txt / tabulation the
  constants came from).

All new keys are additive: a pack without them is the single-layer
layout and behaves exactly as before.

A **missing** meta.json → the replay view shows a "map not found" note and
falls back to a blank grid derived from sample extents. A meta.json
**without** `radar` (every bundled pack — `de_nuke`, `de_mirage`,
`de_inferno`, `de_dust2`, `de_cache`, `de_anubis` ship transform + bands,
no tiles) → transform applies, the plain background + players render, with
the line "No picture for this map."; the elevation marks come from the learned
floors, not from the pack.

## Acquisition posture

Numeric metadata (transform constants) is our own JSON in-repo — facts, not
artwork. The bundled packs carry the transform constants and, for Nuke, the layer
Z bands. Elevation marks come from the learned floors, so they need no
bundled data. Extraction adds the pixels and keeps its own fresh
metadata for every key.
Radar **pixels** are never
bundled: official radars are Valve IP,
and no placeholder/schematic art ships either. The only path to authentic
map backgrounds is the in-app extractor (Settings → Map packs, or the
first-run prompt): it reads
`panorama/images/overheadmaps/<map>_radar_psd.vtex_c` (plus each
`<map>_<section>_radar_psd.vtex_c` layer) and
`resource/overviews/<map>.txt` from the user's own `pak01_dir.vpk` and
writes packs (meta.json + the tiles of each layer) into the app data dir
(`internal/mappack`), which the frontend serves at `/api/mappack/` and
prefers over these bundled metadata copies. Manual extraction into the same
on-disk layout also works. Nothing is uploaded; extraction runs locally.

**Refreshing an existing installation:** extraction is idempotent —
Settings → "Extract all CS2 assets" rewrites every pack (new tiles,
new `layers` metadata) and the icon set from the current game files.
Packs extracted before the tiles existed have no picture until you
re-extract here. Every extractor-derived key is overwritten with the
current game files. Elevation marks are not stored in the pack, so a refresh has nothing
to keep for them.
Without a re-extract, packs extracted before a feature shipped keep their
old files: optional metadata does not appear on its own.

## Adding a map

1. `mkdir frontend/public/maps/de_yourmap`
2. Write `meta.json` with `pos_x/pos_y/scale` from the map's
   `resource/overviews/de_yourmap.txt` (or a community mirror — verify, don't
   trust a single transcription). No tiles go here — map art is never
   committed.
3. Smoke-test: import a demo on that map → open its replay → players land in
   spawns at freezetime end (plain background until packs are extracted).
