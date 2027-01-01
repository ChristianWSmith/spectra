# CS2 knowledge cache

Facts about *Counter-Strike 2* — demo formats, game mechanics, official
rules, console variables, event names, community tools — that agents
discovered by web research. Check this file **before** searching the web;
if the answer is here, use it (and verify it still looks current). If it
isn't here, search the web and **append the finding** below so the next
agent doesn't have to.

This file holds domain knowledge only. Repo-specific facts belong in
`AGENTS.md`.

## Format

Each entry:

- **Question / topic** — what was asked, in a searchable phrase.
- **Answer** — the distilled fact(s), kept short.
- **Source** — URL(s) + approximate retrieval date, so staleness can be
  judged and facts re-verified.

Entries in alphabetical order by topic where practical; otherwise append
at the end of the section.

## Entries

- **Elevation-zone pipeline: RETIRED (2026-12-07).** The zone-box notes below (`elevzone`, `navmesh` zones, `marchzones`, `elevation_regions`) describe a removed pipeline; keep their game facts (step, crouch, jump and walkability numbers), not their method. The method now: a **floor map** (`internal/floors`) — standable heights on the 16-unit lattice (crouch clearance at 54 units over the 18-unit step band), joined into floors by walking (4-neighbour columns, |dz| <= 18, clear midpoint probe), then floors confirmed by where players stood (`internal/floorlearn`) and served as elevation columns.

- **Radar/overview assets in a CS2 install** — where the transform
  constants live for extraction. Spectra reads the game's radar images:
  every map's tiles are the radar textures
  `panorama/images/overheadmaps/<map>_radar_psd.vtex_c` (the default
  section) and `<map>_<section>_radar_psd.vtex_c` (the other floors) from
  `game/csgo/pak01_dir.vpk`, upscaled with Lanczos-3 to the fhd detail.
  A high-res render draws the map from its geometry at sd, hd, fhd, qhd or
  uhd4k (the CS2 data dialog, per map). A size is offered for a map only when
  it is finer than the game's radar image of that map (the radar's own detail
  is about 4 to 7 game units per px, against 3.73 at sd); the app shows a
  render when the setting
  "use high-res radar when available" is on (the default). The overview
  square below is the frame.
  Inside `game/csgo/pak01_dir.vpk`, the overview txt is at
  `resource/overviews/<map>.txt`. Transform constants + spawn/site fractions in
  plain-text `resource/overviews/<map>.txt` (23 entries; keys:
  `pos_x`, `pos_y`, `scale`, `rotate`, `CTSpawn_x/y`, `TSpawn_x/y`,
  `bombA_x/y`, `bombB_x/y`, `inset_*`) — present for all official
  maps, and matches the values already checked into
  `frontend/public/maps/de_mirage/meta.json`.
  **Source** — local probe of pak01_dir.vpk (2026-11-01); CSDM maps
  guide https://cs-demo-manager.com/docs/guides/maps (2026-11-01).

- **Source 2 VPK v2 format (CS2)** — reading `pak01_dir.vpk` in code.
  Header: magic `0x55aa1234` (not Source 1's `VPKC`), version 2,
  treeSize u32, fileData/archiveMD5/otherMD5/sig sizes. Tree = nested
  NUL-terminated strings (ext → path → filename), each entry 18 bytes:
  crc32 u32, preloadBytes u16, archiveIndex u16, offset u32, length u32,
  terminator u16=0xFFFF. **No Source 1 custom-attribute strings** —
  consuming them desyncs the parse. archiveIndex 0x7fff = data embedded
  in dir file; otherwise `pak01_%03d.vpk` at `offset`. A Go tree parser
  handled all 137,844 CS2 entries.
  **Source** — https://developer.valvesoftware.com/wiki/VPK_(file_format)
  + local probe (2026-11-01).

- **Source 2 vtex_c resource → PNG decode** — full pipeline, verified
  end-to-end (de_mirage radar decodes to a correct 1024×1024 PNG in
  pure Go, no C deps). (1) Resource header: FileSize u32 (structured
  size only — streaming pixel data follows it), HeaderVersion u16=12,
  Version u16, BlockOffset u32, BlockCount u32; block index at
  8+BlockOffset, entries of 12 bytes: FourCC, relative offset (from
  position after the FourCC field), size. (2) DATA block texture
  header (VRF Texture.Read): version u16=1, flags u16, reflectivity
  4×f32, width/height/depth u16, format u8, numMips u8, picmip0 u32,
  extraDataOffset u32, extraDataCount u32; entries at
  40+(extraDataOffset-8), each type u32/offset u32/size u32. (3) CS2
  radars: format 28 = BGRA8888 (**not** BC7), 1024×1024, 1 mip, mip
  LZ4-compressed (extra type 4 = COMPRESSED_MIP_SIZE, method 1 = LZ4;
  method 2 = Zstd). LZ4 block decompress of the streaming section →
  BGRA swizzle → image/png.
  **Source** — https://s2v.app/ValveResourceFormat/guides/read-resource.html
  and VRF `Texture.cs` / `VTexFormat.cs` / `VTexExtraData.cs`
  (github.com/ValveResourceFormat/ValveResourceFormat, 2026-11-01).

- **Steam CS2 install detection** — locating the user's CS2 without
  config. `steamapps/appmanifest_730.acf` (appid 730) has
  `installdir "Counter-Strike Global Offensive"` (CS2 keeps the CS:GO
  folder name); `steamapps/libraryfolders.vdf` lists all library roots
  (multi-drive installs) — parse both for `steamapps/common/<installdir>/game/csgo/pak01_dir.vpk`.
  **Source** — local probe of `~/.steam/steam/steamapps/` (2026-11-01).
- **Eye angles (`m_angEyeAngles`)** — `[pitch, yaw, roll]`; demoinfocs v6:
  `Player.ViewDirectionX()` = **yaw**, 0..360 (reads `.Y` of the prop);
  `Player.ViewDirectionY()` = **pitch**, 270..90 where 270 = −90 (reads
  `.X`). Feeding pitch into a yaw field renders facing garbage (spectra
  bug until 2026-11-01). On a standard radar
  (`px=(x−pos_x)/scale`, `py=(pos_y−y)/scale`), a Source yaw θ draws at
  canvas angle `−θ`. **Source** — demoinfocs-golang v6.0.0-rc.1
  `pkg/demoinfocs/common/player.go` doc comments; awpy reads
  `qangle[0]`=pitch, `qangle[1]`=yaw raw (2026-11-01).

- **GamePhase enum** (demoinfocs `common/gamerules.go`, from hl2sdk):
  0 Init, **1 Pregame**, 2 StartGame (first half), 3 TeamSideSwitch
  (second half / OT halves), 4 GameHalfEnded, 5 GameEnded, 6 StaleMate,
  7 GameOver. **Source** — demoinfocs gamerules.go (2026-11-01).

- **Knife (pre-match) rounds are NOT warmup** — MatchZy-style knife
  rounds run with `IsWarmupPeriod()=false`, `IsMatchStarted()=true`,
  `GamePhase()==Pregame(1)`; `TotalRoundsPlayed()` stays 0 through them
  and the scoreboard resets to 0-0 afterwards. `m_iKills/Deaths` exclude
  them; `m_iMVPs` does NOT (includes the knife MVP). Detection:
  non-warmup round with `GamePhase() < StartGame || !IsMatchStarted()`
  → pregame; gate stats on `IsMatchStarted() && !IsWarmupPeriod() &&
  GamePhase() >= StartGame`. spectra still DETECTS them with exactly
  this rule, but since 2026-11-12 uses it to DISCARD them at ingest
  (see "Round numbering"). **Source** — spectra golden demo
  (golden/de_cache.dem.zst round 1: phase=1, score resets 0/1 → 0/0);
  MatchZy lifecycle (github.com/shobhit-pathak/MatchZy Utility.cs);
  roundtable docs/round-eligibility.md (2026-11-01).

- **Post-match kills** — after the final round `IsMatchStarted()` flips
  back to false; demos end with trailing `World` suicides (reconnect
  slots). Scoreboards exclude them — gate stats on `IsMatchStarted()`
  (spectra golden demo: 2 trailing suicides). **Source** — golden-demo
  diag dump (2026-11-01).

- **`GameHalfEnded` fires before the winner's score increment** —
  dispatched from the `m_gamePhase` prop write; the same tick's
  `RoundEnd` handler already sees the settled score (golden demo: 7/4
  vs 8/4). Don't snapshot halftime scores at GameHalfEnded; resolve a
  pending half at the next freeze-end (swap sides back if already
  switched). Valve only fixed the analogous in-game halftime scoreboard
  staleness in the 2026-09-23 patch. **Source** — demoinfocs
  datatables.go dispatch order + golden-demo diag (2026-11-01).

- **Assists convention is split** — Valve's scoreboard `m_iAssists`
  INCLUDES flash assists (`AssistedFlash` on player_death); external
  boards (HLTV/Leetify/scoreboard sites) exclude them and track
  "flashbang assists" separately (HLTV api field `flashAssists`).
  spectra convention: `match_assists` excludes AssistedFlash,
  `match_flash_assists` metric keeps them. **Source** — golden-demo
  scoreboard dump (adamS entity 4 = 3 + 1 flash);
  https://www.hltv.org/news/34796/using-flashbang-statistics-effectively;
  https://leetify.com/blog/leetify-stats-glossary/ (2026-11-01).

- **Enemies flashed** — one credit per ENEMY player blinded by a
  player's flash. The CS2 `player_blind` game event fires per blinded
  player (fields `userid`, `attacker`, `entityid`, `blind_duration`; no
  repeat events for one victim+flash observed — golden demo: 206 events
  = 206 distinct flash-victim runs), so counting the events whose
  attacker is cross-team reproduces the scoreboard stat; team and self
  blinds don't count. Leetify's per-flashbang variant additionally drops
  half-blinds shorter than 1.1 s — spectra counts every enemy blind (no
  heuristic threshold). Distinct from `match_flashed_times` (victim side, any
  blind) and from flashbang detonations. **Source** —
  https://cs2.poggu.me/dumped-data/game-events/ (player_blind fields);
  https://leetify.com/blog/leetify-stats-glossary/ (Enemies Flashed per
  Flashbang); spectra golden-demo diag (2026-11-04).

- **Trade kill = kill the opponent who killed your teammate, within 5 s**
  (HLTV: "an opponent who had killed their teammate within five
  seconds"; KAST "T" = your death answered the same way). Windows in
  the wild: 5 s (HLTV/spectra/cs2d), 5.25 s (awpy). Loose rules ("any
  kill after a teammate death") overcount. **Source** —
  https://www.hltv.org/news/42485/introducing-rating-30,
  https://www.hltv.org/stats/players,
  https://leetify.com/blog/leetify-stats-glossary/ (2026-11-01).

- **Kills column excludes suicides and teamkills** — awpy: "a kill
  counts if it is against an enemy (not a suicide or team kill)"; first
  blood/opening likewise requires a distinct enemy victim. Deaths
  include them. **Source** — awpy stats.rs (2026-11-01).

- **ADR — the divisor is the MATCH's rounds; career ADR is pooled** —
  average damage per round: Σ over ENEMY hits of MIN(hit damage,
  victim's remaining HP before the hit) ÷ **the counted rounds of the
  match** — NOT the rounds the player personally played: a player
  present for one round of a 24-round match who dealt 100 damage has
  ADR = 100/24 ≈ 4.2. awpy states the convention outright: "Every
  player is treated as having played every round, so **KAST / ADR
  denominators are the match's round count** and players who join or
  leave mid-match are approximate" — KAST%'s denominator is the same
  unit. Across matches (career) ADR is a POOLED micro-average —
  Σ(damage over those matches) ÷ Σ(their rounds), i.e. the
  rounds-weighted mean `(ADR₁×rounds₁ + ADR₂×rounds₂ + …) /
  (rounds₁ + rounds₂ + …)` (exactly Leetify's published weighting) —
  never the unweighted mean of per-match ADRs. Overkill is not damage
  dealt — a 115-damage AWP hit on a 10-HP player credits 10; track each
  victim's HP per round starting at 100 and update it from the
  player_hurt `health` field (the victim's HP AFTER the hit —
  authoritative; a pure `before − dmg` simulation drifts on world/team
  damage the extractor does not attribute the same way). demoinfocs'
  `HealthDamageTaken` is the same quantity when the server build emits
  it. The golden demo's external-scoreboard verification (all ten
  players ±0.05, forever2kELO 116.9) confirms the damage BASIS only —
  it cannot distinguish the divisor (every player played every counted
  round there). **Supersedes** the earlier wording "÷ rounds the player
  played" (retracted 2026-11-16; beginner guides that say "÷ rounds
  played" do not address partial participation and read the same in the
  normal case). **Source** — awpy reference docs, "Player stats (stats)"
  ("KAST / ADR denominators are the match's round count",
  https://awpy.readthedocs.io/en/latest/reference.html); Leetify
  Performance Metric Tool Guidelines ("(ADR in Each Game × Num Rounds in
  Each Game) / (Num Rounds Every Game)",
  https://leetify.com/blog/performance-metric-tool-guidelines/);
  demoinfocs v6 `events.PlayerHurt` doc comments;
  https://awpy.readthedocs.io,
  https://prosettings.net/blog/cs2-scoreboard/ (damage basis,
  2026-11-02); owner ruling 2026-11-16, sources retrieved 2026-11-16.

- **Loss bonus** — a per-TEAM loss count: +1 after every loss, −1 after
  every win (min 0, max 4). `mp_consecutive_loss_aversion` defaults to 1:
  a win STEPS THE LADDER DOWN one level, it does not reset it. A lost
  round pays `cash_team_loser_bonus` (1400) +
  `cash_team_loser_bonus_consecutive_rounds` (500) × count, capped at
  3400 → $1400 / $1900 / $2400 / $2900 / $3400. Every half starts BOTH
  teams at count 1 (`mp_starting_losses`), so losing a pistol round pays
  $1900, not $1400. The count follows the TEAM across the halftime side
  switch — reconstructing it per side mixes two teams' streaks.
  **Source** — https://counterstrike.fandom.com/wiki/Money (mirrors Valve's
  2018-10-09 and 2019-03-13 update notes),
  https://developer.valvesoftware.com/wiki/List_of_Counter-Strike_2_console_commands_and_variables
  (convar defaults; readable dump: https://cs2.poggu.me/dumped-data/convar-list)
  (2026-11-02).

- **Multi-kill columns (2K/3K/4K/5K)** — a round counts at EXACTLY one
  tier: a round with 4 kills is one 4K and NOT also a 3K (cumulative
  counting disagrees with external scoreboards); 5+ kills = one 5K; a
  round with exactly 2 kills is one 2K (same exclusivity — a 3-kill round
  is a 3K, not a 2K). Counted per round over stats-eligible enemy kills
  only.
  **Source** — golden demo's external scoreboard screenshot (formerly
  donk.png, removed from the repo 2026-11-07: adamS 1×3K +
  2×4K not 3×3K; FREELOOK 1×4K + 0×3K; 2K column: adamS 2, llorente 3,
  kRaSnaL 3, hades 3, FREELOOK 2, forever2kELO 6, Zuedsta 4, donk666 2,
  Magnojezzz 2, -meg2k 3 — all ten reproduced by the extractor)
  (2026-11-02).

- **MVPs** — `RoundMVPAnnouncement` (round_mvp) is often absent in CS2
  demos; recover per-round MVPs by diffing `Player.MVPs()` (`m_iMVPs`)
  at each RoundEnd. The counter includes knife-round MVPs, but since
  2026-11-12 spectra discards knife rounds at ingest and ABSORBS that
  delta — the knife MVP is never credited (owner-accepted: spectra'
  scoreboard `match_mvps` runs 1 below the game's counter on demos with a
  knife round). **Source** — golden-demo diag;
  roundtable src/replay/README.md (2026-11-01); discard change
  (2026-11-12).

- **Side is a per-round fact, not a player identity** — `m_iTeamNum`
  (2=T, 3=CT) flips at halftime, at the knife→pistol side pick, and
  every OT half; the end-of-demo roster only carries the FINAL side, and
  a `Participants().Playing()` read drops post-match leavers (see
  "End-of-demo roster vs. post-match disconnects"). Sample sides at
  freeze-end each round (and per frame); never source teams solely from
  the final roster. **Source** —
  https://awpy.readthedocs.io/en/stable/reference.html; golden-demo
  diag (2026-11-01); roster claim re-verified 2026-11-04.

- **End-of-demo roster vs. post-match disconnects** — players leave the
  server between match point and the demo's last tick, so an end-of-demo
  roster read through demoinfocs' `Participants().Playing()` (it iterates
  `ByUserID()`, which requires `IsConnected && Entity != nil`) silently
  drops them: golden demo 3/10 — 7 players disconnect at ticks
  136598..136885 while the stream ends at 136896. Their player-controller
  entity, team, score, ping, money and crosshair state are all still
  intact, so the snapshot must read `Participants().All()` filtered to
  CT/T instead (spectra `extract.finalRoster` → 10/10). **Source** —
  demoinfocs v6 game_state.go `ByUserID` connected filter;
  spectra golden-demo diag dump (2026-11-04).

- **When does a CS2 bot appear in a demo, and what is it filling for?** —
  Bots occupy empty server *slots*, not player identities. `bot_quota` +
  `bot_quota_mode fill` make the server "adjust bots to keep N players in
  the game" (official cvar list), so a bot joins as a slot empties and is
  dropped when it refills; community reports confirm substitute bots are
  **kicked when the player reconnects** (matches spectra' nuke-demo
  timeline where the human's reconnect and the bot's disconnect share one
  tick). In **competitive/Wingman there are no substitutes at all** —
  Valve removed them in the 2021-01-08 CS:GO update ("unless the entire
  team leaves the match") — so bots in a demo come from casual/DM/private
  matches. `bot_join_team` (default `any`) picks the team, but the
  official list does **not** say "the leaver's team" — same-side pairing
  is inferred, not sourced. Bots have **no SteamID64**: `player_connect`
  carries `bool bot`, `player_disconnect` has no bot field, and parsers
  synthesize an identity (demoinfocs: a `0xFF…` key derived from the
  entity id — spectra `extract.isBotKey`). **Source** —
  https://developer.valvesoftware.com/wiki/List_of_Counter-Strike_2_console_commands_and_variables
  (`bot_quota`, `bot_quota_mode`, `bot_join_team`);
  https://cs2.poggu.me/dumped-data/game-events/ (`player_connect.bot`);
  https://theloadout.com/csgo/bots-competitive-removed (2021-01-08);
  https://www.reddit.com/r/GlobalOffensive/comments/5c8pdk/ (kick on
  reconnect) and https://www.reddit.com/r/GlobalOffensive/comments/17arh9b/
  (substitutes removed) (all 2026-11-09).

- **Reconnect takeover — one life, two identities in the demo** — when a
  reconnecting player takes over the substitute bot's pawn, BOTH player
  objects stay connected (human controller gets `m_bControllingBot`;
  `m_hOriginalControllerOfCurrentPawn` → the bot's controller; the bot is
  kicked later, sometimes only at the next round boundary — not always
  same-tick as the reconnect). **The `bot_takeover` GAME EVENT does NOT
  fire for this** (ground truth 2026-11-18: a full demoinfocs parse of a
  demo with disconnect → bot cover → reconnect → re-takeover dispatched
  ZERO `events.BotTakenOver` while the controller-props read
  (`IsControllingBot` + connected) flipped exactly at the observed
  position-handoff tick) — control re-assumption must be read from the
  CONTROLLER PROPS per frame (spectra `extract.controlEdges` → the
  `bot_takeover` event row it writes), never waited on from the game
  event. Game events split identity across
  resolution domains: **userid-keyed** events (`player_death`,
  `player_hurt`) name the reconnecting human; **pawn-keyed** events
  (`bomb_pickup` carries only `userid_pawn`) name the BOT; and the human
  controller keeps its own **dead** `m_hPlayerPawn`, so
  health/position/inventory reads through it stay at the pre-disconnect
  corpse while the bot's live pawn is steamId 0. Spectra: identity remap
  on takeover (extract `activeIdentity`/`pairIdentity` — identity of a
  life is the controlling human, pawn reads follow the controlled bot;
  the connected-controller gate keeps a bot that plays on after its
  human's SECOND disconnect its own identity), disconnect-time `World`
  self-kills excluded from stats (event row kept — the feed records what
  happened), no self-kill kill credit (unknown sides included), bots
  carry no per-round stat rows. **Source** — demoinfocs-golang
  v6@v6.0.0-rc.2 `game_events.go` (`botTakeover`, `playerDeath`,
  `bombPickup`), `datatables.go` (`getOrCreatePlayerFromControllerEntity`,
  `applyControllerConnectionState`), `common/player.go`
  (`ControlledBot`, `PlayerPawnEntity`) read 2026-11-17;
  spectra repro-demo full parse — zero BotTakenOver dispatch (2026-11-18);
  https://cs2.poggu.me/dumped-data/game-events/ (`bot_takeover`,
  `bomb_pickup.userid_pawn`; 2026-11-09). *Game-side m_hPlayerPawn
  behavior (the stale-corpse read path) and whose account (human
  controller vs bot controller `m_iAccount`) is authoritative while
  controlling: inferred from observed demo output — needs a dedicated
  source.*

- **Radar transform convention** — `px=(worldX−pos_x)/scale`,
  `py=(pos_y−worldY)/scale` where `pos_x/pos_y` = world coords of the
  radar image's top-left and scale = world units per image pixel
  (official overview.txt format; cross-confirmed by 4 independent
  viewers). Some radars need a `rotate` flag (inferno 270°) that most
  viewers ignore. Facing renders at canvas angle `−yaw`. **Source** —
  https://developer.valvesoftware.com/wiki/Creating_a_working_mini-map_for_CS:GO;
  identical constants in spectra/roundtable/cs2d/boshgg map packs
  (2026-11-01).

- **Round numbering** — the game numbers rounds from the first counted
  (non-warmup, non-knife) round: the first-half pistol is "Round 1";
  warmup and knife rounds are unnumbered. spectra ingest mirrors that:
  **since 2026-11-12 knife/warmup rounds are DISCARDED at ingest** (no
  round row, no events — owner ruling), so every stored round is a
  counted round and numbering is the chrono→dense 1..N shift in
  `internal/extract/build.go` (a discarded round still consumes a chrono
  index for row order + sidecar seed cadence; negatives never exist in
  new data). PRE-DISCARD libraries keep their old negative rows
  (−2 knife, −1 warmup) until reprocess — the frontend's W/K labels
  survive as legacy tolerance. MR12 halves are counted-round indices 0
  and 12. Round-filter sentinels stay "-1 = all" (range-open semantics,
  never a valid round number), so filter dropdowns offer counted rounds
  only.
  **Source** — golden-demo diag; awpy datasets.rs (2026-11-01);
  ingest renumber in `internal/extract/build.go` (2026-11-02); discard
  change verified on golden demo 2026-11-12 (roundsTotal 25 → 23).
  **Also since 2026-11-12 (owner sanitization ruling)** — the sidecar
  TIMELINE (position + state frames) and the VOICE stream start at the
  first counted round's start tick as well: `extract.Parse` gates all
  three sinks on the first counted round existing, so pre-r1 frames and
  voice chunks are NEVER written (the replay scrubber's range is the
  frames that exist — deleting them IS the clamp; a demo with no counted
  round writes an empty stream). Golden demo: 136,948 → 133,599 sidecar
  frames, voice 123,507 → 121,900 chunks. Reprocess applies it to
  existing matches.

- **MR12 regulation + MR3 overtime (round cadence, scoring, side
  switches)** — how a CS2 match is structured past round 12.
  Regulation: 12-round halves, first to 13 round wins, max 24 rounds
  (12 per half). Overtime at 12-12: MR3 — a block of 6 rounds (two
  3-round halves), first team to 4 round wins takes it (**not**
  win-by-2: our own data shows a match continuing at OT 3-1), $10,000
  start money; a tied OT block repeats in tournament configs — CS2
  Premier is the exception: it plays OT ONCE and ends the match at a
  3-3 block tie as a draw (see the match-point entry). Round numbering continues
  monotonically through OT (13, 14, … — no per-half reset; spectra'
  ingest mirrors this, see "Round numbering"). Sides: **no switch at
  OT start** — teams keep their regulation sides for OT rounds 25-27,
  switch after round 27, then every 3 rounds while OTs tie, so the
  real side-switch rounds are 12, 27, 30, 33, …. spectra implements
  that cadence as a function of the switch index k — b(1) = 12,
  b(k) = 27 + 3*(k-2) — in `internal/rules` `FlipIndexes` and its
  frontend twin `frontend/src/lib/sideparity.js` `flipIndexes`, both
  pinned to `internal/rules/testdata/sideparity.json`. spectra' round
  ribbon draws markers after 12, 24, 27, 30, … instead — the marker
  after 24 is a display convention for the regulation/OT boundary and
  deliberately does NOT coincide with a side switch
  (`frontend/src/lib/rounds.js` `separatorAfter`).
  **Source** — HLTV
  https://www.hltv.org/news/36967/the-logic-behind-valves-move-to-mr12
  ("maximum of 24 rounds in regulation time (with a 6-round overtime)");
  CEA rulebook https://cea.gg/cs2-rulebook/ (OT: MR3, first to 4,
  teams remain on their current side for 3 OT rounds, then switch);
  Counter-Strike Wiki https://counterstrike.fandom.com/wiki/Overtime
  (6 rounds, whoever wins 4 first wins); Draculan Series 4 rulebook
  https://github.com/DraculaNCS/DraculaN-Season-4/blob/main/Draculan%20Series%204%20-%20Official%20Tournament%20Rulebook.md
  ("Teams continue on the side they ended regulation. After 3 OT
  rounds, sides are switched") (all 2026-11-08).

- **Money resets (money does NOT carry across a half boundary)** — the
  game SETS every player's cash at these rounds, so no line/graph may
  imply continuity across them: **round 13** (first round of regulation
  half 2 — $800, the second pistol round; the consecutive-loss counter
  resets too) and the first round of **every 3-round OT sub-half** —
  **rounds 25, 28, 31, 34, …** — **$10,000** each
  (`mp_overtime_startmoney`'s "beginning of each overtime half"; an MR3
  block is two such halves). In 0-based COUNTED indexes the series is
  **12, then 24 + 3j** (24, 27, 30, 33, …) — EXACTLY the round-ribbon
  separator cadence (`frontend/src/lib/rounds.js` `separatorAfter`; the
  marker after 24 sits on the regulation/OT money reset), and a strict
  SUPERSET of the side-switch series 12, 27, 30, … (every flip is a
  reset; the reset at 24 — no switch at OT start — is the one boundary
  that is only a money reset). spectra consumes it as
  `frontend/src/lib/rounds.js` `moneyResetIndexes` (delegates to
  `separatorAfter`, pinned in `rounds.test.js`) — EconCurve breaks its
  lines at money-reset boundaries only, and each reset era nesting inside
  one side era is what gives every segment a single side color.
  FE-only today: a future Go consumer moves it to `internal/rules` with
  the cross-language twin discipline (AGENTS.md).
  **Source** — totalcsgo `mp_overtime_startmoney` ("sets the amount of
  cash that players start with at the beginning of each overtime half.
  Default is 10,000", https://totalcsgo.com/commands/mpovertimestartmoney);
  CSDB economy guide ("At halftime everything resets: money back to
  $800 … Round 13 is a genuine second pistol round"; "overtime is played
  in MR3 halves, and players start each overtime half with $10,000 rather
  than $800", https://csdb.gg/guides/economy-guide/, reviewed 2026-07-13);
  CS wiki Premier ("Both teams are given $10,000 at the start of their
  overtime half", https://counterstrike.fandom.com/wiki/Premier);
  Liquipedia Definitions ("maximum of three rounds per overtime half and
  $10,000 starting money",
  https://liquipedia.net/counterstrike/Definitions) (2026-11-11).

- **Match point (the one-win-from-clinching predicate)** — when is a
  round a MATCH-POINT round under CS2's MR12 + MR3 format, judged on
  the scoreline BEFORE it starts? REGULATION: first to 13 round wins,
  capped at 24 rounds (12 per half) — a side at 12 with the opponent
  at ≤11 is one win from 13, so 12-X is a point for either side;
  12-12 is NOT a point (regulation ends there: overtime follows, or
  the match ends tied where a config has no OT — no round ever starts
  at 12-12 needing only a 13th win). OVERTIME: MR3, a 6-round block,
  first team to 4 block wins takes it — inside the current block a
  side at 3 block wins (opponent ≤2) is one win from 4: the first
  block's point scorelines are 15-X (X ≤14, never 15-15 — 15-15 is a
  COMPLETED 3-3), the second block's 18-X after a tied 3-3. A round
  that starts at block 3-3 is never a point under either tie outcome
  (block repeats / Premier OT-once draw). Formats outside MR12 (Wingman
  MR8 first-to-9, legacy MR15 first-to-16) do not follow this predicate
  (Wingman never reaches these scorelines; an MR15 demo could mis-cue
  at 12-11 / 15-X). Consumed by spectra' replay match-point cue
  (`frontend/src/lib/replay/sfx.js` `matchPointBefore`).
  **Source** — CS wiki Competitive
  (https://counterstrike.fandom.com/wiki/Competitive); CS wiki
  Overtime (https://counterstrike.fandom.com/wiki/Overtime); Valve via
  HLTV MR12
  (https://www.hltv.org/news/36967/the-logic-behind-valves-move-to-mr12)
  (all retrieved 2026-11-09).

- **SOS sound events for grenade bounces and player sounds (attribution,
  origin layout, vocabulary)** — how spectra resolves and attributes the
  `CMsgSosStartSoundEvent` stream. BOUNCE: the sound's
  `source_entity_index` is the THROWN PROJECTILE entity — det rows must
  take it from `GrenadeEvent.Projectile.Entity.ID()` (NOT
  `GrenadeEntityID`/payload `entityid`, which miss molotovs: 912/979 vs
  979/979); the world origin is 3×float32 LE inside `packed_params` at
  offset 7 after header `4d ce 7c 5a 0a 0c 00` (validated 1,826/1,826
  golden messages; final bounce == detonation position exactly); 87% of
  bounces fire TWO messages → dedupe by (entity, tick, name), first wins.
  PLAYER SOUNDS: the source is the player pawn, but `m_hController`
  reads `0xFFFFFF` for ~68% of messages (demoinfocs' own handle walk
  fails there) — the reverse link `Player.PlayerPawnEntity().ID()==src`
  resolves 100% (16,252/16,252 golden); `src=-1` never occurs for these.
  Vocabulary: 50 materials × `CT_`/`T_`/`Land_` prefixes (126
  `*.StepLeft` names, incl. lowercase `ct_wade`) + `Gear.JumpLand.*`,
  `Default.WalkJump`, `Player.DamageFall*`, `Land.Thud`, `Default.Land`;
  material lives IN the name (from `scripts/surfaceproperties_footsteps.txt`).
  `grenade_bounce` the legacy game event fires 0× (unusable); the
  `player_footstep` game event is a sparse ~6% echo (SOS is
  authoritative); `player_falldamage` fires 0× in CS2 demos (fall damage
  = same-tick `Player.DamageFall` SOS ↔ `weapon='World'` hurt rows,
  14/15 + 14/14 reverse). Consumed by `internal/extract/sos.go`.
  **Source** — local probes of the golden pool (7 demos) + demoinfocs v6
  module cache + `cs2find` over the local install (2026-11-09).

- **Round-boundary cleanup of leftover projectiles/infernos, and
  smoke/fire lifetimes** — does CS2 clear leftover grenades and fires at
  the round boundary, and how long do smoke/fire last? The game clears
  leftover grenade projectiles and infernos when a round ends; demoinfocs
  mirrors it in `clearGrenadeProjectiles()` — "Sometimes grenades &
  infernos aren't deleted / destroyed via entity-updates at the end of
  the round, so we need to do it here for those that weren't" — invoked
  from `roundStart` and `roundOfficiallyEnded`, and from the rules-entity
  `dispatchRoundStart`; its tests pin leftover projectiles destroyed and
  infernos expired at the clear (`TestRoundEndDestroyOrder_Deterministic`
  notes a demo with "leftover projectiles and infernos at several round
  ends"). Smoke lasts ≈18 s by community claims (the demo measures
  EXACTLY 1412 det→expired ticks = 22.06 s — see the "Smoke ⇄ fire
  interactions" entry); Molotov fire ≈7.03 s (`inferno_startburn` →
  `inferno_expire`; Incendiary ≈5.5 s). Expiry game events exist in
  demoinfocs (`smokegrenade_expired` → `SmokeGrenadeExpired`,
  `inferno_expire` → `InfernoExpired`); they stay UNEXTRACTED as typed
  rows but are stored as raw `generic_events`, and since the owner's
  2026-11-12 "fix the lifetimes" ruling the renderer consumes them from
  there (`frontend/src/lib/replay/world.js` `loadAreaEnds` pairs each end
  to its start by entityid + round and stamps `areaEndTick` on the typed
  row; `roundcut.js` `entityEndTick` MINs it with the round cut) — the
  render-side natural-lifetime fallback now only covers an UNPAIRED row.
  **Source** — demoinfocs-golang v6.0.0-rc.1 module cache:
  `pkg/demoinfocs/game_events.go` (`clearGrenadeProjectiles` def +
  `roundStart`/`roundOfficiallyEnded` calls + the expiry handler table),
  `pkg/demoinfocs/datatables.go` (`dispatchRoundStart`), the package's
  `game_events_test.go` / `demoinfocs_test.go`
  (`TestRoundEndDestroyOrder_Deterministic`);
  https://swap.gg/blog/how-long-does-smoke-last-in-cs2 (18 s smoke, 7 s
  molly); https://counterstrike.fandom.com/wiki/Molotov (7 s fire);
  https://docs.pureskill.gg/datascience/adx/cs2/csds/enums/ (Molotov
  7.03 s, Incendiary 5.5 s) (all retrieved 2026-11-09).

- **Round boundary: when does a round end?** — Scoring a point is NOT the
  round's end. A round ends at the beginning of the next round, or at the end
  of the match. Everything between the winning event and that boundary
  (kills, deaths, clutches, drops, detonations) belongs to the round.
  `round_end` / `rounds.win_tick` is the tick the point was scored, not a
  boundary to filter or attribute events by. The round's real last tick is
  the stored `rounds.round_end_tick` (next round's `start_tick` - 1; the match's
  final tick for the last round), stamped at import and read by every consumer
  that needs where a round stops (durations, play range, clutch stop tick).
  **Source** — owner's ruling (2026-12-31); see also *Post-round event
  stamps*.

- **Post-round event stamps** — `round_end` can PRECEDE the blast it
  decided: kills/drops/detonations land AFTER their round's `round_end`
  (golden demo round 2: `bomb_explode` == `round_end` at 14930, the C4
  kill + deagle drop at 14963, next `round_start` 15378; dev pool of 7
  demos: 28 kills, 29 match_weapon_drops, 19 grenade dets, 2 match_bomb_plants, 2
  bomb_explodes post-`win_tick`), so round-scoped consumers MUST fall
  back to the next `round_start` or the row outlives the round forever
  (the render-side rule: `frontend/src/lib/replay/roundcut.js`
  `roundCutTick`).
  **Source** — local read-only library query + golden tick dump
  (2026-11-12); demoinfocs `clearGrenadeProjectiles` entry (above).

- **Weapon/inventory icons in a CS2 install** — where the gun icons live
  for extraction. In `pak01_dir.vpk`: (1) killfeed/HUD-style SVG
  silhouettes at `panorama/images/icons/equipment/<weapon>.vsvg_c`
  (101 files: ak47…xm1014, all knives, grenades, armor, c4, defuser…),
  referenced by the game's own layouts as `.vsvg` (e.g.
  `huddeathnotice.vxml_c`, `loadout_grid.vts_c` →
  `file://{images}/icons/equipment/<name>.svg`). The vsvg resource's
  DATA block = 6-byte prefix (u32 CRC32 of the rest + u16 0) + raw SVG
  text starting at `<?xml` or `<svg` through `</svg>\n` — no external
  refs, so extraction is slice-and-write (verified: CRC matches
  `crc32(body[6:])` on all 101; the same layout holds for all 894
  `.vsvg_c` under `panorama/images/{icons,hud,econ}`). (2) inventory
  render images at
  `panorama/images/econ/weapons/base_weapons/weapon_<name>_png.vtex_c`
  (68 files, 512×384 BGRA8888) — these decode with spectra's existing
  `decodeVTex` unchanged (verified: 68/68 → 512×384 PNG), but there is
  NO armor/helmet PNG, so spectra extracts the SVG set only (it covers
  armor, defuser and the bomb too). spectra's extractor is
  `internal/mappack/icons.go` (shared block-table parser with
  `decodeVTex`); manifest keys are demoinfocs'
  `EquipmentType.String()` names — note the exact armor strings are
  **"Kevlar Vest"** (`kevlar.vsvg_c`) and **"Kevlar + Helmet"**
  (`armor_helmet.vsvg_c`), and VPK basename `sg556` = display name
  "SG 553". Per-skin variants live in
  `panorama/images/econ/default_generated/`
  (6,804 files, 1.2 GB — opt-in only).
  **Source** — local probe of pak01_dir.vpk + decode of all entries
  (2026-11-03); full-pipeline re-verify + all 46 mapped CRC checks
  (2026-11-05).

- **Sound assets (`.vsnd_c`) in a CS2 install** — where gun/footstep/
  grenade audio lives and how to turn it into playable files. In
  `pak01_dir.vpk` under `sounds/`: 20,471 `.vsnd_c` files / 4.66 GB
  (`weapons/` 1,237 files/107 MB incl. `<gun>_01.vsnd_c` fire sounds and
  `hegrenade_detonate_02`, `flashbang_explode1`; `player/footsteps/`
  409 files/25 MB surface variants; `vo/`+`music/` are the other 3.4 GB).
  Two resource versions, both with the audio payload starting at the
  resource header's `FileSize` offset (structured size only — same
  convention as vtex): **v4** (17,978 files) stores a fixed header in
  the DATA block — u16 rate, u8 format (0=PCM16, 1=PCM8, 2=MP3,
  3=ADPCM), u8 channels, i32 loopStart, u32 sampleCount, f32 duration,
  …, u32 streamingSize — while **v5** (2,493) leaves DATA empty and puts
  the same fields in a CTRL block (binary KV3: `_class
  CVoiceContainerDefault`, `m_vSound.{m_nFormat,m_nRate,m_nChannels,
  m_nSampleCount,m_nStreamingSize,…}`). Decoding: PCM16/PCM8 → prepend
  the standard 44-byte RIFF/WAV header (Valve strips it; VRF does the
  same in `Sound.GetSound()`); MP3 → payload is already a raw MP3 stream,
  write as `.mp3`. Formats in this build: v4 header census PCM16 16,721
  / MP3 1,239 / PCM8 18, rates 44,100 (17,888), 22,050 (78), 11,025 (12),
  mono 16,346 / stereo 1,632; v5 CTRL strings MP3 2,030 / PCM16 422.
  Verified end-to-end: `bass_01` footstep → WAV →
  ffprobe `pcm_s16le 44100 mono 0.066s`; `flamenco` → `.mp3` →
  ffprobe `mp3 11025 mono`; ak47 fire (v5) → WAV → `44100 stereo 2.45s`.
  **Source** — local probe of pak01_dir.vpk + ffprobe (2026-11-03);
  VRF `Sound.cs` (github.com/ValveResourceFormat/ValveResourceFormat,
  2026-11-03).

- **Announcer round/bomb voice lines (`ctwin`, `terwin`, `bombpl`,
  `bombdef`, `rounddraw`)** — **owner-provided (2026-11-09, unverified
  against primary sources)**. Assets: `sounds/vo/announcer/cs2_classic/
  {ctwin,terwin,bombpl,bombdef,rounddraw}.vsnd_c` (path existence checked
  against the local `pak01_dir.vpk`, 2026-11-09). Mapping used by
  spectra' replay: counted round end winner `ct` → `ctwin`
  (reason-independent); winner `t` → `terwin`; **defuse round → `bombdef`
  FIRST, then `ctwin`** (owner-observed ordering — spectra makes it
  deterministic with an explicit 0.5 s delay when both land in one
  playback window); counted round end that is a DRAW (winner `''`, reason
  `Draw`, `winTick > 0`) → `rounddraw`; bomb planted → `bombpl`, the
  ANNOUNCER line distinct from the C4 device cues and the boom
  (`c4_explode1`). Knife/warmup stay silent. **Source** — owner-provided
  spec 2026-11-09 (unverified); asset-path existence check against the
  local `pak01_dir.vpk`, 2026-11-09.

- **Sound-event names ↔ demo `soundevent_hash`** — resolving which event
  a demo's `CMsgSosStartSoundEvent` refers to. The demo carries only a
  `fixed32 soundevent_hash`; the names live in `soundevents/*.vsndevts_c`
  (183 files in `pak01_dir.vpk`, binary KV3 v5 with LZ4-compressed
  buffers — VRF `BinaryKV3.cs` is the reference parser; a minimal
  header+LZ4 reader recovers the string table: ~41,552 dotted names
  across all files, e.g. `Weapon_AK47.Single`, `Default.WalkJump`,
  `SmokeGrenade.Bounce`, plus the `.vsnd` paths they play). The hash is
  **MurmurHash2-32 over the LOWERCASED event name with seed
  0x53524332** — verified against the golden demo: 126/127 distinct
  hashes (25,265/25,266 messages) resolve to vsndevts names; CRC32
  (which some proto docs claim) matches 0. The one unmatched hash fired
  once and appears in no shipped file (likely a runtime-generated name).
  `packed_params` parameter names use the same MurmurHash2 with seed
  0x31415926 (verified: `murmur2("public.volume")` → `BD6054E9`, the
  byte-reverse of the published `E9 54 60 BD` sample). This is the
  lookup the sound-event layer needs to turn the golden demo's 25,266
  SOS messages into named events.
  **Pairing names → files is NOT string-table adjacency** (measured
  2026-11-09 by `cs2find events`): an event name is also written as a
  VALUE of the `soundevent_01` child list (an array of refs), so the
  next dotted string after a name is often a reference rather than a
  path, and an event's region runs from its name to the next name in
  the KV3 pair stream. Pure adjacency yields only 16,425 pairs and
  misses canonical events (`BaseGrenade.Explode`, `Flashbang.Explode`,
  `Molotov.Start`, `IncGrenade.Start`, `BaseSmokeEffect.Sound`,
  `Default.WalkJump`, `SmokeGrenade.Bounce`). The pair-stream walker in
  `internal/mappack/devtool.go` (def marking by the `soundevent_01`
  ref-run; every `.vsnd` path in the region) parses all 183 files with
  0 errors → 34,326 definitions, 21,220 distinct names (20,580 with ≥1
  file — the "~41,552 dotted names" above counts occurrences, not
  distinct names), and attributes 20,002/20,002 distinct `.vsnd` paths.
  One shipped file, `soundevents/soundevents_from_tools.vsndevts_c`,
  stores its KV3 buffers RAW (compression=0, no `0xFFEEDD00` trailer) —
  a reader must accept both LZ4 and raw. Residual risk: the walker
  assumes `soundevent_01` is the only name-valued property; a game
  update adding another would split regions (the install-gated test
  pins the documented events + hash roundtrip, so gross regressions
  fail loudly).
  **Source** — golden-demo parse + vsndevts probe (2026-11-03);
  `cs2find events`/`hash --resolve` over the local install (2026-11-09);
  hash seed from csgocn.net RE post (2025-06-08);
  https://cs2opendev.github.io/CS2OpenDev-Docs/protobufs/gameevents/
  (2026-11-03, its "CRC32" claim disproved above).

- **Cumulative cash-spent counter (`m_iTotalCashSpent`)** — is a player's
  total spend readable mid-demo? Yes: the CS2 player property
  `m_pInGameMoneyServices.m_iTotalCashSpent` (field of the player
  controller's economy component; demoinfocs v6
  `Player.MoneySpentTotal()`, sibling `MoneySpentThisRound()`) is a LIVE,
  monotonic cumulative spend counter for the whole match — it advances as
  the demo plays, so sampling it at each freeze-time-end and differencing
  consecutive samples yields per-round spend whose sum reproduces the
  end-of-demo total (verified on the golden demo; `round_economy.spent`
  is built exactly that way).
  **Source** — demoinfocs `Player.MoneySpentTotal()`
  (https://pkg.go.dev/github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/common#Player.MoneySpentTotal
  and the source it reads,
  https://github.com/markus-wa/demoinfocs-golang/blob/master/pkg/demoinfocs/common/player.go);
  CS2OpenDev schema page
  `CCSPlayerController_InGameMoneyServices.m_iTotalCashSpent` ("Cumulative
  money the player has spent across the whole match")
  (https://cs2opendev.github.io/CS2OpenDev-Docs/schemas/server/CCSPlayerController_InGameMoneyServices/)
  (2026-11-04).

- **Freeze-time-end equipment value (`m_unFreezetimeEndEquipmentValue`)** —
  is a side's "equipment value" the gear it holds or the money it spent?
  The game records a PER-PLAYER pawn property
  `m_unFreezetimeEndEquipmentValue` — demoinfocs v6
  `Player.EquipmentValueFreezeTimeEnd()` = "the value of equipment in the
  player's inventory at the end of the freeze time";
  `TeamState.FreezeTimeEndEquipmentValue()` sums it over the team. It is
  INVENTORY value: every weapon in the player's inventory — including
  weapons picked up and carried over from earlier rounds — plus armor,
  grenades and the defuse kit; it is neither this round's spend nor
  unspent money (a stolen AK survives on the carrying player's next
  freeze-end sample). Siblings: `m_unRoundStartEquipmentValue` (before the
  freeze-time buys) and `m_unCurrentEquipmentValue` (live). Verified on
  the golden demo: round 3's CT side spent $4200 yet holds $8350 of gear,
  its T opponent spent $5000 for $23800 (pinned by
  `extract.TestParseGolden`; spectra stores the value as
  `rounds.equip_ct/equip_t` + `round_economy.equip_value`, with the spend
  kept separately in `round_economy.spent`).
  **Source** — demoinfocs v6 `Player.EquipmentValueFreezeTimeEnd` doc
  comment + source
  (https://pkg.go.dev/github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/common#Player.EquipmentValueFreezeTimeEnd,
  https://github.com/markus-wa/demoinfocs-golang/blob/master/pkg/demoinfocs/common/player.go);
  golden-demo round-economy dump (2026-11-04).

- **CS2 demo download folder (in-client)** — where demos the CS2 client
  downloads itself land (Watch / recent-games menu "download", incl.
  Premier): **`<CS2 install>/game/csgo/replays`**. CS2 keeps the CS:GO
  install folder name (`Counter-Strike Global Offensive`, already pinned
  by "Steam CS2 install detection"), so the per-OS difference is only the
  Steam library location — `mappack.FindCS2` resolves that, and
  `library.DefaultDemoDirs` derives the folder as
  `filepath.Join(mappack.FindCS2(""), "replays")`. POV `record` output
  lands in the same folder. Separate path: demos fetched from Steam's web
  "Download GOTV replay" button arrive in the **browser's Downloads
  folder** as a `.bz2`/zip archive that must be extracted into
  `game/csgo` (spectra's default list therefore watches Downloads + this
  folder; it never walks `game/csgo` itself).
  **Source** — scope.gg CS2 demo guide
  (https://scope.gg/guides/cs2-demo-guide-en), Steam thread "Where do i
  find my Demo files?" (https://steamcommunity.com/app/730/discussions/0/4517759395050894377),
  cs2pulse (https://cs2pulse.com/where-to-find-cs2-replay-file-location),
  tradeit.gg CS2 replay controls (https://tradeit.gg/blog/cs2-replay-controls),
  immortalboost "How to Watch CS2 Demos" (2026-11-04).

- **Encrypted chat (`svc_EncryptedData`) in Valve matchmaking demos** —
  chat in CS2 Valve-MM demos is carried in `svc_EncryptedData`
  net-messages (encrypted since the Sept 2026 CS2 update; CS:GO MM demos
  were already like this). The decryption key is the public
  `cl_decryptdata_key_pub` inside the GC's `CDataGCCStrike15_v2_MatchInfo`
  protobuf, shipped as the companion `match730_*.dem.info`
  (`demoinfocs.MatchInfoDecryptionKey()` /
  `demofile.extractPublicEncryptionKey()`). It decrypts PUBLIC chat; team
  chat uses a private key not available outside Valve (single hedged
  source), so encrypted team chat is NOT assumed recoverable. Non-Valve-MM
  demos (FACEIT, HLTV) carry plaintext chat — no `svc_EncryptedData`.
  **Source** — https://github.com/saul/demofile/issues/322,
  https://github.com/markus-wa/demoinfocs-golang/releases/tag/v6.0.0-alpha.1,
  https://demofile.dev/classes/DemoFile.html (2026-11-09).

- **Chat channel lives on `SayText2.MsgName`** — `CUserMessageSayText2.messagename`
  is the only channel signal in a demo. demoinfocs dispatches
  `events.SayText2{EntIdx, IsChat, MsgName, Params}` unconditionally
  *before* its MsgName switch: `Cstrike_Chat_All` / `_AllSpec` / `_AllDead`
  → all chat; `Cstrike_Chat_T_Loc` / `_CT_Loc` / `_T_Dead` / `_CT_Dead` →
  team chat (demoinfocs **drops** these — no `ChatMessage` event fires);
  coach/name-change names → not chat. `events.ChatMessage.IsChatAll` is
  hardcoded `false` (useless) and `ChatMessage` is synthesized only for the
  all-chat names — so a parser must read `SayText2` itself to see a channel.
  `Params = [sender name, text, "", ""]` with **no `*DEAD*`/`*SPEC*`
  decoration** in the wire text (that decoration is client-side
  localization). All seven golden demos carry ONLY All (165) + AllDead
  (117) = 282 rows and **zero team-chat messages** — team-channel rendering
  is code-complete but unexercised by pool data. spectra reads SayText2 as
  THE chat-row source (extract `chatChannel`). **Source** —
  demoinfocs-golang v6.0.0-rc.1 `pkg/demoinfocs/net_messages.go:71-109`;
  spectra golden-pool MsgName census (2026-11-09).

- **Encrypted MM chat still yields `SayText2` with its channel** —
  `svc_EncryptedData` is decrypted in-parser (key from the `.dem.info`
  `MatchInfoDecryptionKey`) and the inner message is re-dispatched through
  the normal `msgDispatcher`, so it reaches `handleMessageSayText2` and
  produces `SayText2` with MsgName intact — channel decoding works for
  Valve-MM chat too. Source-reading only: the pool has `enc_messages = 0`,
  no end-to-end MM demo. **Source** — demoinfocs-golang v6.0.0-rc.1
  `net_messages.go:212-249` (2026-11-09).

- **Voice (`svc_VoiceData`) availability in demos** — CS2 voice packets
  carry Opus audio. Presence is server-config-dependent, not a format
  guarantee: SourceTV records player voice only when the server's voice
  flags allow (e.g. `sv_alltalk 1`; `tv_relayvoice` default 1). FACEIT
  SourceTV demos demonstrably contain it (38,620 `svc_VoiceData` messages
  in one 228 MB FACEIT demo). Presence in Valve MM demos is NOT
  established; demofile's `setEncryptionKey` doc notes the `.dem.info`
  key also decrypts "caster voice data" from public matchmaking, so some
  voice there may exist encrypted.
  **Source** — https://github.com/MohammadAM02/cs2-clipper/pull/14,
  https://github.com/b0ink/CS2-FixDemoVoiceChat,
  https://demofile.dev/classes/DemoFile.html,
  https://developer.valvesoftware.com/wiki/List_of_Counter-Strike_2_console_commands_and_variables
  (2026-11-09).

- **`match730_*.dem.info` companion file (GC metadata is not in the
  `.dem`)** — the GC ships `CDataGCCStrike15_v2_MatchInfo` (match
  metadata AND the chat-decryption key) as a separate `.dem.info`
  downloaded alongside the replay (Valve log: "MatchInfo Download
  prepared `replays/match730_*.dem.info`"). In-game downloads come as a
  `.dem` + `.dem.info` PAIR; Steam "personal game data" downloads give
  only the `.dem`. Parse it as `CDataGCCStrike15_v2_MatchInfo`;
  `demoinfocs.MatchInfoDecryptionKey()` reads the key from it.
  **Source** —
  https://pkg.go.dev/github.com/markus-wa/demoinfocs-golang/v2/pkg/demoinfocs,
  https://github.com/ValveSoftware/csgo-osx-linux/issues/986,
  https://github.com/CSGO-Analysis/CSGO-Analyzer (2026-11-09).

- **World units ↔ meters, and player movement speeds** — coordinate and
  distance units for any proximity math. One world unit is one inch
  (2.54 cm), so 1 m ≈ 39.37 units and a player model is 72 units tall;
  the game's own `distance` field (what demoinfocs surfaces as
  `events.Kill.Distance`) is in METERS — verified on the golden demo by
  dividing attacker↔victim world-position deltas by it (mean ratio
  39.45). Max run speed is 250 u/s with knife/C4, ~215 u/s with a
  rifle, ~240 u/s pistol, 245 u/s grenades — a player covers roughly
  1075–1250 units inside the 5-second trade window at those speeds.
  **Source** — cs.money movement guide ("one unit is equal to one inch
  or 2.54 centimeters", "250 units per second — maximum running speed",
  https://cs.money/blog/esports/based-movement-in-csgo/, 2026-11-04);
  Counter-Strike Wiki "Movement" (250 u/s knife),
  https://counterstrike.fandom.com/wiki/Movement (2026-11-04);
  cs2-nav `RUNNING_SPEED = 250.0`,
  https://docs.rs/cs2-nav/latest/src/cs2_nav/constants.rs.html
  (2026-11-04); meters observation from this repo's golden-demo events
  (2026-11-04).

- **Player movement speed for accuracy (horizontal vs 3-D)** — which
  speed does the game's movement-inaccuracy rule read? The HORIZONTAL
  (x/y) speed: `weapon_csbase.cpp` computes
  `RemapValClamped(pPlayer->GetAbsVelocity().Length2D(), fMaxSpeed *
  CS_PLAYER_SPEED_DUCK_MODIFIER, fMaxSpeed * 0.95f, 0.0f, 1.0f)` — the
  movement penalty ramps from the ducking speed up to 95% of the weapon's
  run speed; vertical motion gets a SEPARATE jump term
  (`fSqrtVerticalSpeed`). Units are world units per second. This is the
  CS:GO (cstrike15) source; CS2 guides describe the same horizontal
  `cl_showpos` vel readout but quote inconsistent stop thresholds
  (~73–88 u/s for rifles) — do not hard-code a threshold from them.
  Spectra's encounter-window speed (`encounter_window_samples`) is this horizontal quantity, derived from
  consecutive frame positions (a frame-difference, not the engine's
  velocity prop).
  **Source** — demoinfocs issue #318 quoting cstrike15_src
  `game/shared/cstrike15/weapon_csbase.cpp#L1208`,
  https://github.com/markus-wa/demoinfocs-golang/issues/318 (2026-11-20);
  csdb.gg movement guide (u/s speeds, no 2D/3D statement),
  https://csdb.gg/guides/movement-guide/ (2026-11-20).

- **Starting money (`mp_startmoney`) on pistol rounds** — how much cash does
  each side start a half with? Competitive/Premier/Wingman start every
  player at **$800** (`mp_startmoney` default 800; Casual starts at $1000),
  so a team's pistol-round money is **5 × $800 = $4000** — and halftime
  resets everyone back to $800 for the second pistol round. Verified on the
  golden demo: on rounds 1 and 13 each side's freeze-end
  `money_sampled_sum + spent` equals exactly 4000 (CT 600+3400 / T 1400+2600
  in round 1; 600+3400 on both sides in round 13), i.e. all starting cash is
  accounted for by unspent money + buys.
  **Source** — csdb.gg mp-startmoney ("Default Value 800"),
  https://csdb.gg/command/mp-startmoney/; totalcsgo mpstartmoney
  ("Default is 800 … each half"), https://totalcsgo.com/commands/mpstartmoney;
  Counter-Strike Wiki "Money" (Premier/Competitive/Wingman $800, Casual
  $1000), https://counterstrike.fandom.com/wiki/Money (2026-11-05);
  golden-demo round-economy dump (2026-11-05).

- **Free spawn-issued default pistol inside equipment value (net worth
  caveat)** — is every dollar of freeze-end equipment value money the side
  paid? No: each player is **issued their default sidearm free** (USP-S or
  P2000 for CT, Glock-18 for T — buy price $200), and
  `m_unFreezetimeEndEquipmentValue` counts it at **$200** although nobody
  spent anything on it (verified on the golden demo: a player with only a
  default pistol reads `equipFTEnd = 200`; USP-S + kevlar reads 850). The
  moment a player upgrades their sidearm (P250, dualies, …) the free pistol
  drops out of inventory — and therefore out of equipment value — so two
  sides that both hold exactly $4000 of money show different
  `equipment + cash` totals on a pistol round. Golden demo: round 1 CT holds
  3 free USP-S ($600) vs T 5 free Glocks ($1000) → raw equip+cash 4600 vs
  5000; round 13 CT 5 USP-S ($1000) vs T 4 Glocks ($800) → 5000 vs 4800.
  Two readings follow and spectra uses the first: net worth = equipment +
  cash counts the granted pistols (a genuine asset gap — a side that
  dropped or upgraded its free sidearms really holds less), while net
  worth = equipment + cash − free default pistols makes both pistol-round
  sides read exactly $4000 (= 5 × $800) but can fall BELOW equipment
  value whenever a side holds less cash than the granted pistols it still
  has (golden demo round 13 CT: $600 of cash against $1000 of USP-S →
  4000 < 4400), which the Economy chart forbids — so the chart plots
  equipment + cash and `round_free_pistols.value` (analytics.FreePistols)
  records the granted-pistol value per side for reference. **Original
  owner decides it.** The demo records each held weapon's original owner
  (the weapon entity's `m_OriginalOwnerXuidLow/High`, stored per freeze-end
  gear row as `round_player_freeze_gear.original_owner`). A default sidearm
  counts at $200 when its original owner is unrecorded, is the holder
  (self-owned), or played on the holder's side that round (a teammate's
  pistol, e.g. dropped during freeze time, is still that team's free gear).
  It is worth $0 when its original owner was on the other side that round
  (an enemy's pistol, picked up from a kill) or is absent from the round's
  roster. Caveat: a rebought default ($200 buy-back) carries the buyer's own
  SteamID and so still counts as free — the demo has no purchase signal that
  separates it, and pickup timing is not used. On the golden demo (de_cache)
  both held pistols whose owner differs from the holder were teammates, so
  the pistol-round nets stay at the verified $4000 (round 1 CT: a USP-S
  owned by a CT teammate; round 13 T: a Glock owned by a T teammate).
  **Source** — spectra golden-demo freeze-end
  inventory dump (2026-11-05); Counter-Strike Wiki USP-S ("free spawn
  pistol", repurchase for $200),
  https://counterstrike.fandom.com/wiki/USP-S; csbepro Glock-18 guide
  ("$200 buy-back"), https://csbepro.com/cs2-weapon/glock-18-guide-for-counter-strike-2/
  (2026-11-05).

- **A flashbang detonation fires TWICE in demoinfocs-golang v6** — why one
  flashbang yields two `FlashExplode` dispatches (flash detonation counts
  read ~2× at the parser level). `events.FlashExplode` is dispatched from
  BOTH the `flashbang_detonate` game event (`game_events.go`
  `flashBangDetonate`) and the flash projectile's entity on-destroy
  handler (`datatables.go` `stOnDestroy`), each gated on
  `!disableMimicSource1GameEvents` (zero value → both run);
  HE/smoke/fire/decoy detonations dispatch once. Golden demo: 91 flashbang
  throws → 182 dispatches at 91 distinct ticks (the pair's positions
  differ by ~0.01u — entity position vs game-event position). Spectra's
  extractor DEDUPEs: `agg.grenadeBlast` keeps the FIRST dispatch keyed
  (tick, thrower, weapon) — one stored `grenade` row per detonation,
  uniform over all kinds (golden-fixture-pinned: `grenade` 387 on
  de_cache). **Source** —
  demoinfocs-golang v6.0.0-rc.1 `pkg/demoinfocs/game_events.go` +
  `pkg/demoinfocs/datatables.go`
  (github.com/markus-wa/demoinfocs-golang); golden-demo/dev-DB event
  counts (2026-11-05; dedupe verified 2026-11-16).
- **Trade kill opportunity (per player) — what a trade rate's
  denominator is** — Leetify's glossary splits trading into "Trade Kill
  Opportunities: how many times did you have the chance to trade a
  teammate", "Trade Kill Attempts" (you actually tried when given that
  chance) and "Trade Kill Successes" (you got the kill and traded them),
  so a per-player trade rate is successes ÷ opportunities — NOT trades ÷
  the player's own deaths (a different, also-used ratio). The
  opportunity belongs to the PLAYER whose teammate died while he was alive
  and in position; the mirror concept "Traded Deaths" measures the
  reverse direction (your own death answered by a teammate). spectra:
  "in position" is the extract-time proximity measure on the kill event
  (`detail_json.nearDist`, the nearest living teammate of the victim to
  the killer, −1 = nobody measurable) gated by the configured
  trade-opportunity distance — see `analytics.tradeOppCounts` (the
  stored-count predicate; its counts are stored in the `trade_opps` definition's `lua_trade_opps_counts` output
  and read as the `match_trade_rate` metric row; the former `missed_trades` row was removed).
  **Source** — https://leetify.com/blog/leetify-stats-glossary (2026-11-05).
- **`weapon_fire` game-event payload (CS2)** — what each shot event
  carries (acceptance cross-check for sampled attack-button state):
  `userid` (player_controller — who fired), `weapon` (string, weapon name
  used), `silenced` (bool), `userid_pawn` (strict ehandle). Fires on every
  client weapon fire (knife attacks included). The event has NO position
  and no ammo fields — ammo/trigger state must come from entity/usercmd
  sampling, not from this event. **Source** — SteamDatabase
  GameTracking-CS2 `resource/mod.gameevents`,
  https://github.com/SteamDatabase/GameTracking-CS2/blob/master/game/csgo/pak01_dir/resource/mod.gameevents;
  cs2.poggu.me dumped game events,
  https://cs2.poggu.me/dumped-data/game-events (2026-11-05).

- **Reserve ammo unit changed to reserve MAGAZINES (March 2026 patch)** —
  what does `AmmoReserve()` / `m_pReserveAmmo` mean on a given demo? The
  "Guns, Guides, and Games" update (2026-03-18) replaced leftover-round
  reserves with a magazine count: reloading dumps the used magazine and
  takes a full one from a finite reserve (post-patch: AK-47 = 3 reserve
  magazines, MP9 = 2; pre-patch demos still report rounds). The stored
  VALUE is correct in both eras — only its interpretation differs — so any
  future ammo UI must label the unit by demo era (demoinfocs documents
  exactly this on `Equipment.AmmoReserve`). **Source** — Valve
  announcement "Counter-Strike 2 :: Guns, Guides, and Games",
  https://steamcommunity.com/games/CSGO/announcements/detail/532126482488623354
  (2026-03-18); HLTV "Valve overhaul reloading mechanics in CS2 update",
  https://www.hltv.org/news/44128/valve-overhaul-reloading-mechanics-in-cs2-update
  (2026-03-19); demoinfocs-golang v6 `Equipment.AmmoReserve` doc comment
  (retrieved 2026-11-05).
- **Competitive round clock (freeze time, round time, C4 timer)** — what
  a round-clock readout counts. The round splits into FREEZE TIME (buy
  phase, `mp_freezetime`: 15 s on casual/many servers, 20 s on Valve
  competitive/Premier) then the ROUND TIME (`mp_roundtime_defuse`
  default **1.92 min = 1:55 = 115 s**; when it expires with no plant CTs
  win). A planted C4 counts **40 s** (`mp_c4timer`, already recorded
  under the bomb entry). spectra stores each round's ACTUAL
  `startTick`/`freezeEndTick` and `winTick` (the tick the round was WON, not
  its end: the round runs to `roundEndTick`, the tick before the next round's
  start), so a clock reads the freeze
  countdown from `freezeEndTick` (never an assumed duration), then 115 s
  minus the time since freeze end, and a planted C4 as the time to
  `bombEndTick` (`lib/replay/bomb.js` — canonical terminator rule, 40 s
  hard fallback). **Source** — https://totalcsgo.com/commands/mproundtime
  (default 1.92, "1.92 = 1m55s"); https://csdb.gg/command/mp-roundtime
  (default 1.92); https://cybrancee.com/learn/knowledge-base/how-to-configure-your-cs-2-server
  (`mp_roundtime_defuse` 1.92 = 1:55, `mp_freezetime` 15,
  `mp_c4timer` 40); https://wiki.csgoluck.com/cs2-freeze-time/
  (20 s competitive freeze default) (2026-11-06).

- **Bomb `bomb_dropped` / `bomb_pickup` semantics (death drops, release
  vs landing)** — how trustworthy is carrier-position evidence on a
  drop? `BombDropped` fires when the C4 **loses its owner**
  (`m_hOwnerEntity` → invalid handle), i.e. at **RELEASE**, for ANY
  reason that clears the owner: manual drop AND death drop (demoinfocs
  dispatches it from the entity property update, not the game event;
  `BombPickup` fires when the owner changes to a new carrier — and also
  on the round-start bomb hand-out to the first holder,
  on the round's start tick but BEFORE its `RoundStart` event, in every
  round of the nuke and cache golden demos). Empirically on
  the golden demo (`extract.TestDiagBombEvidence`, 42 drops / 10
  carriers): 16 drops land within ±3 ticks of the carrier's death (7
  with the carrier already dead at the event) — **death drops DO fire
  it**; the carrier's position equals the bomb entity's position at the
  event in 42/42 (within 64u, x/y identical in samples), but the bomb
  entity then keeps moving until it settles (rest observed ≤ 80 ticks,
  mean 46 ≈ 0.7 s — the event is release, NOT landing, so the stored
  drop position can be a slide short of the final resting spot).
  `bomb_pickup` (57 drops… pickups): bomb entity position present
  56/57 but often STALE (one snapshot behind — round-start hand-outs
  report the previous ground spot), player position present 57/57 and
  current — so spectra stores bomb-entity-first with player fallback
  and flags the source in DetailJSON (ground pickups: both within
  ~60u). Related: `mp_death_drop_c4` (C4 droppable on death, default
  true) and `mp_c4timer` default 40 in CS2 Competitive/Premier (45
  Casual) — the renderer's no-terminator bomb fallback.
  **Source** — demoinfocs v6 `datatables.go` `m_hOwnerEntity` binding
  + `events.BombDropped`/`BombPickup` docs
  (https://pkg.go.dev/github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/events,
  2026-11-05); CS2 game-event dump `bomb_dropped`/`bomb_pickup`/
  `player_given_c4` fields (https://cs2.poggu.me/dumped-data/game-events/,
  2026-11-05); golden-demo diag `TestDiagBombEvidence` (2026-11-05);
  mp_c4timer/mp_death_drop_c4 defaults
  (https://developer.valvesoftware.com/wiki/List_of_Counter-Strike_2_console_commands_and_variables,
  https://slashplay.gg/commands/cs2/mp_c4timer, 2026-11-05).

- **Player scoreboard/radar colors from a demo** — read
  `CCSPlayerController.m_iCompTeammateColor` (int32, per controller
  entity — NOT on CCSPlayerResource in CS2; −1 = none/GOTV). Mapping:
  0=blue, 1=green, 2=yellow, 3=orange, 4=purple — verified 10/10 vs
  in-game ground truth on `golden/de_cache.dem.zst` (the ten assignments are pinned
  by `extract.TestParseGolden`), identical to LaihoE demoparser's
  `PLAYER_COLOR`. demoinfocs v6 `Player.ColorOrErr()` returns the right
  raw value but its `Color` enum *names* mislabel CS2 colors (it says
  0=Yellow — that is the CS:GO ordering), so use the raw int only.
  **Source** — github.com/SteamTracking/GameTracking-CS2 DumpSource2
  schemas (`CCSPlayerController.h`);
  github.com/LaihoE/demoparser `src/parser/src/maps.rs`;
  github.com/markus-wa/demoinfocs-golang v6 `common/player.go` +
  `common/common.go` (Color enum); local probe of golden/de_cache.dem.zst
  (2026-11-06).

- **Which `.vsnd_c` files are the weapon-fire / detonation sounds** —
  picking the right assets for replay SFX. Name patterns are WRONG:
  resolve through `soundevents/*.vsndevts_c` DATA blocks (root keys ARE
  the event names — `Weapon_AK47.Single`, `BaseGrenade.Explode`,
  `Flashbang.Explode`, `Molotov.Start`, `IncGrenade.Start`,
  `BaseSmokeEffect.Sound`, `c4.explode` — each value carries
  `vsnd_files_track_01[]` `.vsnd` paths; 183 files → 21,035 events →
  19,986 distinct files) or pin a static table. Pitfalls: orphans exist
  (`ak47_03`, `ak47-1`, `glock_01`, `m4a1_us_01..04` are referenced by
  no event), `*_distant*` files are a separate far layer, and basenames
  repeat across grenade dirs. Conventions: near fire = `<gun>_01.._04`
  or legacy `<gun>-1`; detonations = `<x>_detonate_NN` / `<x>_explodeN`.
  The near layer is PCM16 44,100 stereo everywhere (v4 resource except
  ak47 fire = v5). Utility map: HE `hegrenade_detonate_02/03`, flash
  `flashbang_explode1/2`, smoke = `smoke_emit` (the 14 s bloom — there
  is NO `smoke_explode*` file), molotov `molotov_detonate_1`,
  incendiary `inc_grenade_detonate_1..3`, C4 `c4_explode1`;
  **decoy has NO decoy-specific sound**: the explosion plays the HE boom
  (`BaseGrenade.Explode` → the HE files above) and its noise mimics
  guns — only draw/throw/pinpull files exist under `decoy/` (see the
  decoy lifecycle entry).
  No fire file is shared between weapons, but one dir can hold two
  weapons: `m4a1/` = M4A4 `m4a1_01..04` + M4A1-S `m4a1_silencer_01`,
  `usp/` = USP-S `usp_01..03` (suppressed = default) + unsilenced
  `usp_unsilenced_01..03`. spectra extracts a pinned static table
  (`internal/mappack/sounds.go` `soundTable`, keys = `iconTable`'s
  canonical names).
  **Source** — local probe of pak01_dir.vpk + vsndevts parse (2026-11-07);
  VRF `Sound.cs` (2026-11-03, "Sound assets" entry above).

- **`.vsnd_c` v5 CTRL block decode (binary KV3, LZ4)** — v5 resources
  keep their header in a `CTRL` block instead of DATA. Layout (validated
  against ALL 2,224 KV3-v5 files in the install, 0 errors): 120-byte
  header starting `KV3\x05` + 16-byte GUID + `u32 compression=1` (LZ4),
  LZ4 sizes at offsets 72/76/80/84; buffer1 = the NUL string table
  (`_class | CVoiceContainerDefault | m_vSound | m_nRate | m_nFormat |
  PCM16 | m_nChannels | m_nStreamingSize | …`), buffer2 = `[2×u32
  header][key/value pairs][f64 lane][type bytes][00 dd ee ff trailer]`;
  a key whose next u32 is the next property name has no stored value
  (absent properties + inline objects). `m_nFormat` is a STRING
  (`PCM16`/`MP3`), not an int; `m_nChannels` may be absent (recover as
  `payload/(sampleCount×bps)`, integral-or-error, never guessed);
  `m_nStreamingSize` must equal the payload length. Audio payload starts
  at the resource header's `FileSize` offset either way. A magic-`0x04`
  KV3 variant exists only under `sounds/ambient/train` (no table entry)
  and is rejected with a named error. spectra's decoder:
  `internal/mappack/sounds.go` `decodeVSnd`.
  **Source** — local from-scratch reader validated against the whole
  install (2026-11-07); VRF `BinaryKV3.cs` / `Sound.cs`.

- **Kill-feed indicator glyphs in a CS2 install** — the game's own
  death-notice markers live at `panorama/images/hud/deathnotice/`, and
  `huddeathnotice.vxml_c` binds them to conditions verbatim:
  HeadShot→`icon_headshot`, Penetrate→`penetrate`, NoScope→`noscope`,
  ThroughSmoke→`smoke_kill`, AttackerBlind→`blind_kill`,
  InAir→`inairkill`, Suicide→`icon_suicide` (plus `revenge`,
  `domination` — not used by spectra). They are `.vsvg_c` resources that
  decode with spectra's existing `decodeVSVG` (6-byte CRC32 prefix + raw
  SVG), same as the equipment set — they ride the icon extractor as
  manifest keys `headshot`, `blind_kill`, `noscope`, `wallbang`,
  `throughsmoke`, `airborne`, `suicide`. There is NO explosion glyph in
  the deathnotice dir (the layout shows bomb deaths as Suicide + the
  weapon slot) — spectra uses `panorama/images/hud/kill_pip_blast.vsvg_c`
  as key `explosion` (the hud kill-context "blast" pip; swap point
  documented in `internal/mappack/icons.go`). Existing installs
  re-extract to gain the keys; the feed skips any that are missing.
  **Source** — local probe + decode of pak01_dir.vpk + layout strings
  from `huddeathnotice.vxml_c` (2026-11-07).

- **What CS2's kill feed shows for a bomb (C4) death** — the row has NO
  killer name (attacker is absent: `attacker:65535`, see the
  `player_death` flags entry) and shows the **weapon slot with the C4
  icon** beside the victim; `huddeathnotice.vxml_c` binds bomb deaths to
  the Suicide condition **plus the weapon slot**, and the deathnotice dir
  has no dedicated explosion glyph (that's why the C4 row's only
  context icon is the hud "blast" pip). A death with no attacker AND no
  weapon (fall/world) instead shows the skull/suicide glyph + victim.
  **Source** — CS2.md "Kill-feed indicator glyphs" (local decode of
  `huddeathnotice.vxml_c`, 2026-11-07); CSGODOT PR #138 recreating
  CS2's death notices ("The bomb's kill shows the C4 and the victim",
  https://github.com/sidcarrollworks/CSGODOT/pull/138, 2026-11-12).

- **The disconnect symbol in a CS2 install (kill-feed line)** — the game
  ships THREE `disconnect` assets in `pak01_dir.vpk`:
  `panorama/images/icons/equipment/disconnect.vsvg_c` (the dir the
  kill-feed weapon glyphs live in — spectra extracts THIS one, as
  manifest key `disconnect`), `panorama/images/icons/ui/disconnect.vsvg_c`
  and the top-level `panorama/images/icons/disconnect.vsvg_c` (likely
  settings/UI glyphs — deliberately not extracted; one glyph, one key).
  `panorama/images/hud/deathnotice/` has NO disconnect glyph (12 files,
  local probe). **Unverified:** whether the in-game death notice renders a
  disconnect line at all, and which of the three assets it binds — public
  sources (the killfeed-icons README's equipment name list,
  `huddeathnotice.vxml_c` condition listings) do not settle it, so
  spectra's canvas line (disconnect glyph + the leaver's name, outline in
  the leaver's side) is a design choice, NOT documented game behavior.
  The glyph reaches an existing install only through icon re-extraction;
  until then the line draws the name alone (no gap).
  **Source** — local probe of pak01_dir.vpk (2026-11-14);
  https://github.com/exkludera/cs2-killfeed-icons (equipment-dir icon
  name list incl. `disconnect`, 2026-11-14).

- **`player_death` kill flags (what the death notice can show)** —
  every indicator the feed needs is game-computed on the event:
  `noscope` ("kill happened without a scope, used for death notice
  icon"), `thrusmoke`, `attackerblind`, `assistedflash`, `penetrated`
  (short — "number of objects shot penetrated before killing target";
  **`penetrated > 0` IS the game's wallbang notion**, = demoinfocs
  `Kill.IsWallBang()` — no level geometry involved), and
  **`attackerinair`** (bool, "attacker was in midair" — the exact field
  name; there is NO `midair` field). Non-normal deaths: a C4-explosion
  death reports `weapon:"planted_c4"` with `attacker:65535` (ABSENT —
  never the planter; attribution only via `bomb_planted`); world/self
  deaths report `attacker == userid` with `weapon:"world"`; fall deaths
  map through demoinfocs' `attackerWeaponType` to `EqWorld` ("World")
  when a same-frame `player_falldamage` fired. demoinfocs' `events.Kill`
  exposes every flag EXCEPT `attackerinair`, and the typed handler
  dispatches BEFORE `GenericGameEvent` (`game_events.go` dispatches the
  typed event, then the generic) — so the raw payload must be paired
  onto the row at flush time (spectra derives `attackerInAir` in
  `agg.pairRaw` from the same string stored as `raw_json`; all 170
  golden kills carry every key).
  **Source** — SteamDatabase GameTracking-CS2 `resource/mod.gameevents`
  + https://cs2.poggu.me/dumped-data/game-events/ (field comments,
  2026-11-07); demoinfocs v6 `events/events.go` Kill + `game_events.go`;
  dev-DB raw-payload census (2026-11-07).

- **Decoy grenade lifecycle (replay simulation facts)** — thrown →
  comes to rest → makes noise → explodes. `decoy_started` fires ≈2 s
  after the throw = ACTIVATION at the rest position; `decoy_detonate`
  fires ≈15 s later and its payload CARRIES x/y/z (verified at tick
  7536 of the pool's de_dust2 demo — equal to the activation position,
  so the decoy never moves after rest). The explosion plays
  `BaseGrenade.Explode` → the HE files (5/5 detonations across the pool
  demos; no decoy-specific boom). While resting it fires fake gunshots
  mimicking the thrower's MAIN weapon (primary → secondary → side
  starter pistol: Glock-18 for T, USP-S for CT), **1–3 shots every 3–5
  s for 15–18 s, SSG 08/AWP mains exactly 1 per interval** — and
  `decoy_firing` fires in NONE of the7 pool demos, so the noise is
  CLIENT-SIMULATED (nothing in the demo carries it; the networked
  `Weapon_*` mimic soundevents come from the decoy entity but are not
  player-attributable). spectra: activation = the `grenade_land` event
  kind, explosion = the normal `grenade` kind; the shot schedule is
  seeded by the land tick so seeks replay the same pattern.
  **Source** — product spec (user, 2026-11-07: cadence, durations,
  mimic rule) + local parse of `golden/*.dem.zst` + demoinfocs
  `DecoyStart`/`DecoyExpired` (2026-11-07).

- **Grenade THROW sounds (which files, and why name patterns fail)** —
  resolved through the soundevents map: `HEGrenade.Throw` →
  `sounds/items/weapon_hegrenade_throw.vsnd_c` (note: NOT under
  `sounds/weapons/`), `Flashbang.Throw` → `flashbang_throw_03`,
  `SmokeGrenade.Throw` → `smoke_grenade_throw_04`, `Molotov.Throw` →
  `molotov_throw_01..06` (6 variants), `IncGrenade.Throw` →
  `inc_grenade_throw_fire_01..03` (3), `Decoy.Throw` → `decoy_throw_06`
  — DISTINCT per grenade (all v5 MP3 44,100 mono). The six per-dir
  `sounds/weapons/<nade>/grenade_throw.vsnd_c` copies are byte-identical
  (RED2 metadata aside) ORPHANS referenced by NO event — never extract
  them. All `.Throw` events are thrower-LOCAL foley: 0 networked SOS
  across the7 pool demos (only `Molotov/IncGrenade Throw.Loop` are
  networked, at throw tick) — so the replay cues them from extracted
  files, keyed `"<name> throw"`. The shipped game event is
  `grenade_thrown` (not `grenade_throw`) and fires 0 times in every
  demo; spectra's throw rows come from the projectile-throw entity
  event.
  **Source** — soundevents map parse (21,542 rows, hash-validated
  against 126/127 golden SOS messages) + per-file CRC/byte diff +
  7-demo SOS scan (2026-11-07).

- **Radar elevation indicators (T / ⊥ symbols)** — how CS2/CS:GO mark a
  radar entity as above/below the reference level. Game assets (current
  CS2 build): `panorama/images/hud/radar/icon-radar-bomb-above_png.vtex_c`
  = **⊥** (horizontal bar at the bottom, stem rising from it),
  `..._below_png.vtex_c` = **T** (bar at top, stem descending);
  vector twins `panorama/images/icons/ui/map_bomb_above.vsvg_c` /
  `map_bomb_below.vsvg_c`. Layout
  (`panorama/layout/hud/hudradar.xml`): `AbovePlayer`/`BombAbove` use
  class `.PI_Above`, `BelowPlayer`/`BombBelow` use `.PI_Below`;
  CSS (`hudradar.css`): `.PI_Above { y: 8px }` places it 8px **below**
  the marker, `.PI_Below { y: -8px }` 8px **above** (both ~13×7px,
  wash `#CCC`, opacity 0.65). **Settled semantics** (final decision
  2026-11-08): entity **above** the level → **⊥ below the marker**;
  entity **below** → **T above the marker**; the flat bar is the
  "level" line relative to the entity (stem connects marker toward
  the level). Thresholds in Source-era `hud_radar.cpp` were ±128 world
  units vs. the local player; no equivalent constant found in CS2's
  panorama code, so treat thresholds as configurable. Note: the CS2
  limited test replaced *player* elevation indicators with look
  direction arrows (patch note 2023-11-16 "Added direction indicators
  to players in the square radar"), but the Above/Below markup, CSS,
  and both texture sets still ship in the current build.
  **spectra rendering** (decision 2026-11-08): the glyph is DRAWN, not
  shipped — `renderer.js` `drawElevationIndicator` strokes two canvas
  paths (a stem from the entity's centre, terminated by the flat bar)
  with a dark halo under a tinted body. The extracted `map_bomb_*.vsvg_c`
  rendered poorly and are NOT extracted anymore (`TestNoElevIconTable`
  pins their absence); ⊥/T text glyphs are not used either
  (font-dependent).
  **Source** — decoded locally from pak01_dir.vpk (2026-11-08);
  GameTracking-CS2 `hudradar.xml`/`hudradar.css`
  (github.com/SteamDatabase/GameTracking-CS2, 2026-11-08);
  Source `game/client/cstrike/hud_radar.cpp`
  (git.h3cjp.net/H3cJP/source-engine mirror).

- **`verticalsections` in `resource/overviews/<map>.txt`** — the
  game's own per-floor radar selection config. Each section names a
  radar image (`default` → `<map>_radar`, `<section>` →
  `<map>_<section>_radar`) and bounds it with `AltitudeMax` /
  `AltitudeMin` world-Z; the game shows the section whose range
  contains the local player's Z. Sections must not overlap on the
  same bound value (equal pairs crash the game). Values in the
  2026-06 build: **de_nuke** `default` [-495, 10000] (upper),
  `lower` [-10000, -495]; **de_train** `default` [-50, 20000],
  `lower` [-5000, -50]; **de_vertigo** `default` [11700, 20000],
  `lower` [-10000, 11700]; **ar_baggage** `default` [-5, 10000],
  `lower` [-10000, -5]. Maps without the block are single-level.
  This is the authoritative source for layer-assignment Z thresholds
  (community tools hardcode e.g. -480/-575 for nuke and got corrected
  to -495 from this file). Paired radar textures live at
  `panorama/images/overheadmaps/<map>_lower_radar_psd.vtex_c`.
  **Source** — local probe of pak01_dir.vpk `resource/overviews/*.txt`
  (2026-11-08); MurkyYT/cs2-map-icons `data/available.csv` parse of the
  same files (2026-11-08);
  https://github.com/zenojunior/cs2d/discussions/57 (2026-11-08);
  https://www.reddit.com/r/csmapmakers/comments/46dpws/ (2016-02-18).

- **Plant / defuse durations (CS2)** — how long arming the C4 and
  defusing take. Community consensus: plant ≈ 3.2 s, defuse 10 s / 5 s
  with a kit (outlier plant claims exist: 3 s, 3.5 s). spectra measures
  the ticks in demos instead (all 64-tick): `bomb_beginplant` →
  `bomb_planted` is EXACTLY **200 ticks = 3.125 s** (min = mean = max,
  n = 79 completions over all seven golden-pool demos + n = 27
  raw-event pairs in the dev matches), `bomb_begindefuse` →
  `bomb_defused` EXACTLY **640 ticks = 10.0 s** without a kit and
  **320 ticks = 5.0 s** with one (n = 4). So the defuse matches the
  cited 10/5 to the tick, while the plant measures 0.075 s under the
  cited 3.2 s — either the game's constant really is 3.125 s or one of
  the two plant events is offset ~5 ticks; NOT resolved
  (needs-authoritative-source). spectra's replay ATTEMPT rings measure
  progress against the game duration the demo carries for each attempt —
  **the defuse length `defuseS` (m_flDefuseLength; 10 s, or 5 s with a
  kit, in the golden demos; unknown = no ring) and the fixed 3.125 s
  plant — clamped to one full turn**; the ring's VISIBILITY is
  still bounded by the observed begin → completion/abort/round-end
  interval (never an invented one), so a fake/tapped attempt (3–152
  ticks) shows only a brief sliver instead of racing to full. Sound
  cues keep their measured-event rule — they fire ON the observed
  begin/complete rows, never on a duration constant (unchanged).
  **Source** — local measurement, `golden/*.dem.zst` +
  dev-DB `generic_events` (2026-11-08);
  https://www.strafe.com/news/read/counter-strike-c4-guide-placement-defusal-and-tactics/
  "3.2 seconds" (2025-04-22); https://gameriv.com/how-long-does-it-take-to-plant-and-defuse-c4-in-counter-strike-2/
  (2023-10-23); https://gamertagmythras.com/blog/counter-strike-2/cs2-bomb-timer-defuse-blast-guide
  (2026-09-12); https://csdb.gg/guides/how-to-defuse-cs2/ 10 s / 5 s
  (2026-07-13); r1gg.com "about 3 seconds" and cs.money "about 3.5
  seconds" (the outliers) — all retrieved 2026-11-08.

- **What cancels a plant / defuse (needs-authoritative-source)** —
  community sources DISAGREE, and demos only prove what happened, not
  the rule. Measured on the golden pool
  (`internal/extract/plantdefuse_diag_test.go`, `SPECTRA_DIAG=1`): 92
  plant attempts = 79 completed / 12 aborted, 32 defuse attempts = 17
  completed / 15 aborted; most aborts are voluntary (spans 3–152 ticks
  ≈ a tap/fake), only 2/12 plant aborts and 1/15 defuse aborts coincide
  with damage/flash on the actor (the defuse one 1 tick after its 4th
  damage hit). Counter-evidence to "damage cancels": **6 of 79
  completed plants took damage mid-plant and finished anyway**
  (de_inferno sh1pz09: 5 hits between +125 and +199 of a 200-tick
  plant), and 0/17 completed defuses took damage at all — so a
  shot defuser releasing is indistinguishable from a rule-driven
  cancel. The demo therefore cannot settle the interrupt list:
  counterstrikewiki.com/Defusing says damage, flash, weapon switch,
  reload and grenade use interrupt (and leaving the small defuse zone
  resets progress); other sources say only releasing USE or turning
  your view far off the bomb cancels, and csbepro claims you CAN throw
  a grenade mid-defuse (directly contradicting the wiki); a Steam
  thread denies flash cancels (anecdote). Record: leave-generate,
  view-angle, movement and damage all cancel with NO partial progress —
  which exact inputs do so needs an authoritative source before it is
  asserted anywhere in spectra.
  **Source** — local measurement, golden pool (2026-11-08);
  https://counterstrikewiki.com/Defusing; https://gamertagmythras.com/blog/counter-strike-2/cs2-bomb-timer-defuse-blast-guide
  (2026-09-12); https://csbepro.com/cs2-article/cs2-myths-and-mechanics-guide-whats-true-and-false-2026/
  (2026-01-22); steamcommunity.com/app/730/discussions/0/3338785229808608596/
  (2019-11-18) — all retrieved 2026-11-08.

- **demoinfocs v6 plant/defuse ATTEMPT events (entity-derived)** — how
  spectra detects cancelled plants/defuses without guessing. With
  `DisableMimicSource1Events` unset (spectra's parser options),
  `pkg/demoinfocs/datatables.go` dispatches `BombPlantBegin`
  (`CC4.m_bStartedArming → true`, site from the planter pawn's
  `m_nWhichBombZone`), `BombPlantAborted` (`m_bStartedArming → false`
  while `currentPlanter` is set, or the CC4 entity destroyed),
  `BombDefuseStart` (`m_hBombDefuser` set) and `BombDefuseAborted`
  (`m_hBombDefuser` cleared while `m_bBombDefused` is still false —
  completion-guarded). `BombPlanted` / `BombDefused` fire as before.
  **Reliability, verified empirically** on all seven `golden/*.dem.zst`
  (2026-11-08): every attempt sequences Begin → (Aborted | Planted),
  with **0 attempts seeing both an abort and a completion, 0 orphan
  aborts, 0 completions without a begin**, and raw
  `bomb_beginplant`/`bomb_begindefuse` counts equal to the attempt
  counts (no double dispatch). The plant's completion-safety comes from
  `CPlantedC4` creation clearing `gameState.currentPlanter` BEFORE the
  `m_bStartedArming → false` abort branch runs (datatables.go), which is
  why a finished plant never emits a spurious `BombPlantAborted`. There
  is **no raw `bomb_abortplant`/`bomb_abortdefuse` game event** (the
  dev DB's `generic_events` holds only begin/planted/defused), so these
  typed rows are the ONLY cancel signal in the data. One plant attempt
  (de_ancient 80055) emitted neither abort nor completion before the
  next plant — the frontend interval rule closes such an open attempt at
  its round end (lib/replay/bomb.js `actionIntervals`).
  **Source** — local probe of
  demoinfocs-golang v6.0.0-rc.1 `datatables.go`/`game_events.go` +
  `internal/extract/plantdefuse_diag_test.go` over the golden pool
  (2026-11-08).

- **C4 plant/defuse sound events ↔ files (CS2)** — which extracted file
  cues which lifecycle moment. Read from
  `soundevents/game_sounds_weapons.vsndevts_c` (its DATA block is the
  same 120-byte binary-KV3 + 2×LZ4 layout as a v5 `.vsnd` CTRL; the
  name→path pairing follows the pair-stream rule in the
  `soundevent_hash` entry — these four C4 pairs were originally pinned
  by string-table adjacency, which is insufficient in general, and
  remain correct as re-verified by `cs2find events`):
  `c4.initiate` → `sounds/weapons/c4/c4_initiate.vsnd` (1.913 s stereo),
  `c4.plant` → `c4_plant.vsnd` (0.545 s MONO), `c4.disarmstart` →
  `c4_disarmstart.vsnd` (1.250 s), `c4.disarmfinish` →
  `c4_disarmfinish.vsnd` (1.500 s). Those four are spectra's lifecycle
  cue groups (`internal/mappack/sounds.go`: "C4 plant start" →
  c4_initiate, "C4 plant complete" → c4_plant, "C4 defuse start" →
  c4_disarmstart, "C4 defuse complete" → c4_disarmfinish), one FILE per
  cue because each is a distinct moment, not a variant. Same-cluster
  neighbours NOT extracted: `c4.keypressquiet` → key_press1..7 (7
  variants of an event whose place in the lifecycle is unknown),
  `c4.plantquiet` → c4_plant_quiet.vsnd (a second plant event we cannot
  place), and **c4_click.vsnd_c, which no soundevent in any
  `.vsndevts_c` of the install references at all** (an orphan under the
  ak47_03/glock_01 rule). The event→file mapping is verified from the
  game files; WHEN each event fires is read off its name (initiate =
  arming starts, plant = plant finished, disarmstart/finish = defuse
  begin/complete) and is NOT independently code-verified.
  **Source** — local probe of pak01_dir.vpk (vsndevts pairing per the
  `soundevent_hash` pair-stream rule + decoded file durations; C4 pairs
  re-verified by `cs2find events` 2026-11-09) (2026-11-08).

- **Death drops (`mp_death_drop_gun` / `mp_death_drop_grenade`) — what
  CS2 actually drops, and where spectra's rule differs** — the game's
  own defaults (from `gamemode_competitive.cfg` comments):
  `mp_death_drop_gun 1 // 0=none, 1=best, 2=current or best` (CS2
  Competitive/Premier default **1 = most valuable gun**), and
  `mp_death_drop_grenade 2 // 0=none, 1=best, 2=current or best` (CS2
  default **2 = the grenade in hand, else the most valuable**) — the
  CounterStrike Wiki puts the same grenade rule in words: "the player's
  most recently selected grenade will be dropped when they are killed;
  if they have never selected one, then the most expensive grenade".
  ONE gun and ONE grenade drop (never more), never a knife, never the
  C4/kit. spectra implements the USER's stated rule instead of the
  cvars' exact semantics — first primary → first secondary → no gun
  (≈ the game's "best": any primary outsells every sidearm, and the
  first-primary-in-inventory order matches how CS2 hands out the
  spawn loadout), and util = last-held-this-round → most expensive,
  which matches the game rule 1:1. Incendiary price is CS2's $500
  (cut from CS:GO's $600 in the 2024-05-23 update; a few sites still
  list $600) — models.UtilityPrice is the pinned table; the choice
  never flips a tiebreak (a player carries only their side's
  fire-grenade). Related: `mp_death_drop_taser`/`_defuser`/
  `_c4` (all default 1 = droppable).
  **Source** —
  https://github.com/GhaithA-M/CS2_CFG (gamemode_competitive.cfg
  cvar comments), https://totalcsgo.com/commands/mpdeathdropgun +
  /mpdeathdropgrenade,
  https://counterstrike.fandom.com/wiki/Grenades,
  https://cs2wiki.jp/weapons/throwables + https://oggo.gg/cs/guides/cs2-grenades-basics-sub-tick +
  https://gamertagmythras.com/blog/counter-strike-2/cs2-utility-guide
  (prices, incendiary $600→$500) (2026-11-08).

- **`item_pickup` game event / `events.ItemPickup` (spectra's
  weapon_pickup source)** — does it mean "picked off the ground"? It
  fires for EVERY acquisition of an item — ground pickups, BUY menu
  purchases, and round-start spawn restocks (demoinfocs' own doc says
  "bought or picked up"; the separate `item_purchase` game event does
  NOT fire in the golden pool — 0 rows — so buys cannot be filtered
  there). Fields: `userid, item (classname/def string), silent,
  defindex` (CS2 game-events dump); demoinfocs resolves `ItemPickup{
  Player, Weapon}` and dispatches it DELAYED (`delay()` in
  game_events.go — queued to the end of the tick, because
  Equipment.UniqueID() is not yet stable in the raw handler). Measured
  on all seven golden demos (extract.TestDiagDropInventoryAtKill):
  1473 pickups on de_cache of which only 94 pair with a death drop of
  the same weapon that round — spectra stores gun/util/KIT rows
  (dropCat: knife/C4/armour filtered, 409/1473 on golden; kit rows
  landed with the defuse-kit feature) and the frontend's evidence rule
  consumes only same-round AFTER-drop matches (lib/replay/drops.js),
  so buy/restock rows are stored but never terminate a drop they cannot
  match. Companion seam, same diag: `events.Kill` dispatches with the
  victim's inventory INTACT — 1174/1174 kills across the pool
  non-empty, identical to the last frame sample, victim still alive at
  dispatch — so the kill-time `e.Victim.Weapons()` read is authoritative
  for death drops.

  **Defuse kits are NOT inventory** — possession lives in the pawn's
  `m_pItemServices.m_bHasDefuser` (demoinfocs `Player.HasDefuseKit`),
  never in `Weapons()`, and no drop/pickup game event for kits fires at
  all (the `defuser_dropped`/`defuser_pickedup` zero below), so a kit
  owner's DEATH is the only source of a dropped-kit row and the
  `item_pickup` row is all that separates a buy from a ground pickup.
  Repo-local measurement on de_cache, same diag run
  (`SPECTRA_DIAG=1`, extract.TestDiagDropInventoryAtKill, 2026-11-10):
  22/170 kills dispatch with `HasDefuseKit()==true` and the last
  alive-frame sample agrees on every one of them (0 disagreements —
  the dispatch-time read needs no fallback); 22 inferred kit death
  drops, all 22 carrying the victim's position; 25 `item_pickup`
  "Defuse Kit" rows pass the gate (21 at/before their round's
  `buytime_ended` = buys, 4 after = ground candidates), and
  `buytime_ended` generic rows exist for 24/25 rounds (0 duplicates) —
  that per-round boundary is the frontend's buy-vs-ground rule
  (lib/replay/kits.js; a round with no row reads as "no buy evidence").
  **Source** —
  https://cs2opendev.github.io/CS2OpenDev-Docs/generated/gameevents.html +
  https://github.com/SteamDatabase/GameTracking-CS2 (mod.gameevents
  `item_pickup` fields),
  https://wiki.alliedmods.net/Counter-Strike:_Global_Offensive_Events,
  demoinfocs v6 `game_events.go` (delay comment) + `events.ItemPickup`
  docs + `common/player.go` `HasDefuseKit`; golden-demo diag
  `TestDiagDropInventoryAtKill` (2026-11-08; kit seam 2026-11-10).

- **Which optional CS2 demo events actually fire / input recording
  limits** — event availability is build- and recorder-dependent:
  `bullet_impact` fired 0 times across 6,765 rounds of a 388-demo CS2
  corpus ("zero fires in that many rounds is evidence the event is gone
  from CS2"), and the same audit found `halftime`, `game_restart`,
  `bomb_abortdefuse`/`bomb_abortplant`, `defuser_dropped`/
  `defuser_pickedup`, `inferno_extinguish`, `item_drop`,
  `player_avenged_teammate` at 0. Older CS2 recordings "without full user
  commands" yield no user-command rows. POV-only input is NOT a CS2
  format limitation: demoinfocs decodes full user commands (buttons, view
  angles, subtick, input history) from public HLTV/GOTV demos —
  2.24M/1.72M `UserCmd` events on two public HLTV demos, view angles
  matching pawn eye angles 92–98% within 5°.
  **Source** — https://github.com/CS2OpenDev/CS2DemoKit/pull/80,
  https://docs.pureskill.gg/datascience/adx/cs2/csds/changelog,
  https://github.com/markus-wa/demoinfocs-golang/issues/751 (2026-11-09).

- **Smoke ⇄ fire interactions: signals, cues, and lifetimes** — does a demo
  carry anything for "smoke puts out fire" / "fire lands in smoke", and what
  sound plays? There is NO game event: `inferno_extinguish` fires 0× (see
  the optional-events entry above) and our own 7-demo library has 0 rows
  for it. The signals that DO exist: (1) `inferno_expire` arrives EARLY
  when a fire is put out — natural lifetimes are exactly 352 ticks (5.500 s,
  Incendiary) and 449/450 ticks (7.02–7.03 s, Molotov) (re-verified 2026-11-12:
  the modal values of every pool demo's startburn→expire histogram —
  137×352, 119×449, 12×450); 63/626 fires in the dev library ended short
  (8…379 ticks), 58 of them with a `smokegrenade_detonate` within 300 u
  during the burn (56 within 144 u); paired start/expire carry identical
  positions (626/626), so the pair is per-fire by `entityid`+round.
  NOTE: the burn ROW cannot tell the two nades apart — demoinfocs
  hardcodes `common.EqIncendiary` in `infernoStartBurn`/`infernoExpire`
  (`game_events.go`), so every stored fire detonation reads
  `weapon='Incendiary Grenade'` (dev library 111/111 burns for 59
  Molotov + 54 Incendiary throws); the real type lives on the THROW row
  (`grenade_throw` weapon). (2) A
  fire grenade suppressed by smoke produces NO `inferno_startburn` at
  all → no detonation row, no fire to draw: 25 of 1065
  Molotov/Incendiary bounces in the dev library never get a startburn
  within 400 u for the rest of the round.

  SOUND: the demo's SOS stream carries
  **`Molotov.Extinguish` → `sounds/weapons/molotov/molotov_extinguish.vsnd_c`**
  (the only extinguish soundevent in the install — no Incendiary variant;
  the same cue plays for both nades' fires, the owner's hunch confirmed)
  — **66 messages across the 7 golden-pool demos** (13/11/4/3/6/5/24 per
  demo; corrected from an earlier 68 — two independent SOS censuses agree
  on 66, no (tick,source) pair dedupes), in BOTH scenarios the owner
  specified: smoke lands on a burning fire — 58×, the fire's own
  startburn within 150 u of the cue (the smoke kills it, its expire comes
  early) — and a firebomb lands in an active smoke with no fire ever
  starting — 8×, no `inferno_startburn` within ±1000 ticks at all (the
  named cases: de_cache@115441, de_cache@122910, de_anubis@44055,
  de_anubis@65655, de_mirage@81834, plus de_ancient@31236,
  de_dust2@90654, de_nuke@180704). The extinguish cue co-fires at +0
  from the SAME source entity with **`Inferno.FadeOut` →
  `fire_loop_fadeout_01.vsnd_c`** (the fire fading out) in 59/66
  extinguish messages; FadeOut also plays whenever a fire dies (636× in
  the pool), so it is captured unconditionally — the replay plays it
  wherever the demo recorded it (the probe's carve-out: the inventory
  DOES show it at suppressed landings).

  **`Molotov.StartFailed` / `IncGrenade.StartFailed` →
  `…_detonate_air_01.vsnd_c`** (9× observed: 5 mol / 4 inc) is its OWN
  air-burst sound (owner ruling, 2026-11-12): a fire grenade that blooms
  in the air fails to emit fire and plays it — NOT a smoke-extinguish
  variant. Corroborated by the asset names
  (`molotov_detonate_air_01.vsnd_c` / `inc_grenade_detonate_air_01.vsnd_c`),
  the Sept 29 2023 patch's separate in-air vs on-ground bloom sounds, and
  the Jan 27 2026 one-time fuse extension added precisely to stop
  molotovs/incendiaries AIR-BURSTING off player bounces. The empirical
  observation stays: of the 9, ~half had an active smoke within ~250-513u
  plus a bounce of the same nade 12-45 ticks earlier, half had no smoke at
  all — so smoke proximity sometimes co-occurs, but per the ruling the
  sound means AIR-BURST, not "extinguished by smoke." Both names are
  captured and played as recorded.

  **`Molotov.Smash` (4 variants) → `molotov_smash_01..04.vsnd_c` and its
  incendiary twin `IncGrenade.Pop` → `inc_grenade_pop_03.vsnd_c`** are
  DROPPED from the capture (owner ruling, 2026-11-12, after by-ear
  verification). They were meant to be the firebomb DETONATING — lands
  and breaks — but the DETONATE sounds already have the character baked
  in: the Molotov detonation sound carries the smash, the incendiary
  detonation sound carries the characteristic pop, and the owner had
  never heard either cue in game. **Both names are effectively unused:**
  **0× across all 7 pool demos** (two independent SOS censuses) and
  never observed in game — so the capture was removed end-to-end
  (extract `fireCueDefs`, `models.EventSmash`, the soundTable groups,
  the frontend cue registry), leaving the OTHER FOUR cue soundevents
  (extinguish / air-burst failure / fade-out) captured and played. There
  is NO `IncGrenade.Smash` anywhere in the install (grep over all 21,220
  soundevent names: Molotov.Smash is the only "smash"; IncGrenade.Pop
  was the family's only container-break sound — its twin by elimination).

  **Landing vs bouncing (owner, 2026-11-12):** firebombs are coded to
  DETONATE when landing on any sufficiently FLAT surface; a surface that
  is NOT flat (e.g. a wall) makes them BOUNCE instead — the
  bounce-vs-detonate split ("makes sense to suppress 'landing'" — the
  owner's remark).

  `Molotov.Start`/`IncGrenade.Start` fire 1:1 with `inferno_startburn`
  (42+46=88=88 on de_cache — re-verified; `Inferno.Loop` likewise equals
  startburn in every pool demo), so a suppressed fire plays no Start
  sound. Smoke lifetime measured from the demo:
  `smokegrenade_detonate` → `smokegrenade_expired` is EXACTLY 1412 ticks
  = 22.06 s @64 tick (the modal value of all 7 pool demos' det→expired
  histograms; 707 round-scoped pairs) — longer than the 18 s Spectra's
  renderer draws and than the community's 18–20 s claims. Partial
  extinguish is real game behaviour ("one third of the flames must be
  covered"), but the demo's GAME EVENTS record only ONE `inferno_expire`
  per inferno — partial cell-by-cell extinguishing is not observable via
  events. It IS observable via the entity stream (the `CInferno` per-cell
  state — see the inferno cell-structure entry below). Since 2026-07-20
  the C4 explosion also extinguishes fire and disperses smoke (a second
  extinguish trigger). Spectra captures all four cue soundevents in the
  third SOS wave (`internal/extract/sos.go` `fireCueDefs`) and plays them
  as audio-only cues on the utility bus (`frontend/src/lib/replay/sfx.js`
  `fireCues`) — no feed category claims the three cue kinds (owner: no
  feed visibility) and nothing new is drawn (the owner's indicator ruling:
  scenario (ii) needs no indicator — no startburn, no fire row).
  **Source** — local probe: `cs2find events/find/hash` over
  pak01_dir.vpk (21,220 soundevent names — the Smash/Pop grep and the
  literal hash pins), two scratch demoinfocs SOS parses of
  `golden/*.dem.zst` (cue census, ±32-tick moment inventories around
  every cue and control landing, startburn→expire and det→expired
  lifetime histograms; hash resolution via mappack.SoundEventHash) and
  read-only queries of the dev library (2026-11-12) and the
  demoinfocs-golang v6.0.0-rc.1 module cache (`game_events.go`
  `infernoStartBurn`/`infernoExpire` hardcoding `common.EqIncendiary`);
  https://counterstrike.fandom.com/wiki/Molotov and /wiki/Smoke_Grenade
  (one-third rule, "flames will not deploy inside smoke");
  https://gamertagmythras.com/blog/counter-strike-2/cs2-utility-guide and
  https://metabot.gg/en/cs2/guides/cs2-smokes-utility-fundamentals (both-way
  interaction);
  https://esports.gg/news/counter-strike-2/cs2-update-september-29-molotov-sound-bug
  (in-air vs on-ground bloom sounds, 2023-09-30);
  https://csgo.com/news/138825-cs2-patch-improves-molotovincendiary-grenades
  (air-burst fuse extension, 2026-01-27);
  https://escorenews.com/en/csgo/news/79667-… (C4 extinguishes fire, 2026-07-22)
  (all 2026-11-12).

- **C4 beep sounds — assets, events, cadence, and the final-10-second
  samples (spectra's replay beeps)** — where the beeps live and how the
  game paces them. Under `sounds/weapons/c4/` in pak01_dir.vpk:
  `c4_beep2.vsnd_c` (0.151 s) = site A tone, `c4_beep3.vsnd_c`
  (0.179 s) = site B's distinct lower/distorted tone, plus
  `c4_beep2_10sec`/`c4_beep3_10sec` (0.056/0.076 s) for the final 10
  seconds — all v4 PCM16 44100 mono. Soundevent mapping (read from
  `soundevents/game_sounds_weapons.vsndevts_c`): `C4.PlantSound` →
  c4_beep2, `C4.PlantSoundB` → c4_beep3, `C4.PlantSound_10sec` /
  `C4.PlantSoundB_10sec` → the `_10sec` twins (site B tone since the
  2024-02-06 update; distinct final-10 s samples added 2023-10-17).
  Cadence: beeps/second over fraction p of the fuse
  `g(p) = 1.04865·e^(0.24402·p + 1.76380·p²)` — ≈1.05/s right after the
  plant → ≈7.8/s (~128 ms apart) where the ending sounds start (2.0 s
  before the blast; the beeps stop there), ~125 ms per beep; fitted
  to CS:GO's 45 s fuse, NOT CS2-verified (spectra evaluates it against
  the observed plant→explode interval). Demos carry NO per-beep event
  (demoinfocs exposes no BombBeep; the `bomb_beep` game event has a nil
  handler) — replay must synthesize the cadence from plant/detonate
  ticks. **spectra deliberately does NOT extract or play the `_10sec`
  samples**: they pair with a different final-10 s cadence the app does
  not replicate, making them dead assets — one tone per site plays for
  the whole fuse (user decision, 2026-11-09). Extraction technique: a
  `.vsndevts_c` DATA block is the same 120-byte binary-KV3 + 2×LZ4
  layout as a v5 `.vsnd` CTRL block; name→path pairing follows the
  pair-stream rule (see the `soundevent_hash` entry — string-table
  adjacency alone is insufficient).
  **Source** — local probe of pak01_dir.vpk +
  `soundevents/game_sounds_weapons.vsndevts_c` (2026-11-08);
  https://gritter.nl/posts/csgo-bomb-beep-pattern (2020-07-21, cadence
  fit); https://counterstrike.fandom.com/wiki/C4_Explosive + CS2
  2023-10-17 / 2024-02-06 patch notes via
  https://counterstrike.fandom.com/wiki/Counter-Strike_2/Updates
  (site tone + final-10 s samples), all fetched 2026-11-08.

- **Headshot impact sounds — helmet "dink" vs bare head** — CS2 plays a
  distinct impact sound for a headshot depending on what the victim's
  head was wearing: the metallic "dink" into a Kevlar helmet, a
  different (no-armor) sample into a bare head. Assets under
  `sounds/player/` in `pak01_dir.vpk`, event→file mapping probed
  read-only with `cs2find events`/`sound` (2026-11-11):
  - dink = `headshot_armor_e1.vsnd_c` (single file, PCM16 44100 stereo),
    referenced by `Player.DeathHeadShot.Dink`,
    `Player.DeathHeadShot.Victim.Dink`,
    `Player.DeathHeadShot.AttackerFeedback.Dink` and
    `Player.DamageHeadShotArmor.{AttackerFeedback,Onlooker,Spectator,Victim}`;
  - bare = `headshot_noarmor_01..05.vsnd_c` (5-variant set), referenced
    by `Player.DeathHeadShot.{AttackerFeedback,Onlooker,Spectator,Victim}`
    and `Player.DamageHeadShot.{AttackerFeedback,Onlooker,Victim}`;
  - `Player.DeathHeadShot{,.Victim,.AttackerFeedback}.Flesh` →
    `headshot_armor_flesh.vsnd_c` (a third, flesh-in-helmet sample).
  UNRESOLVED sibling family (non-blocking for the dink/bare pair — it
  plays no role in the helmet decision): `Player.DeathHeadShotArmor.AttackerFeedback`
  → `headshot_armor_01.vsnd_c` and `Player.DeathHeadShotArmor.{Onlooker,Spectator,Victim}`
  → `player_damagebody_05..07.vsnd_c`; which family a client plays per
  listener role is not established, and the `Flesh` variants' exact
  trigger is not either.
  **Source** —
  https://esports.gg/news/counter-strike-2/cs2-update-sub-tick-feedback-and-matchmaking/ (dink vs no-dink distinct sounds);
  https://counterstrike.fandom.com/wiki/Kevlar_%2B_Helmet (helmet absorbs
  the headshot); local probe of pak01_dir.vpk via `cs2find` (2026-11-11).

- **`player_death` / `player_hurt` carry NO helmet state** — a demo's
  game events cannot answer "did the victim wear a helmet":
  `player_death` has `headshot` (bool) but no helmet field, and
  `player_hurt` has `health` / `armor` / `hitgroup` but no helmet flag
  (armor > 0 does not imply a helmet). Helmet possession is only
  exposed through the pawn's `m_bHasHelmet` prop, i.e. demoinfocs'
  `common.Player.HasHelmet()` — state at parse time, never an event
  payload. That is why a replay that must distinguish dink from bare
  reads helmet state (state stream / `HasHelmet()` at the kill), not any
  event row.
  **Source** —
  https://github.com/SteamDatabase/GameTracking-CS2/blob/master/game/csgo/pak01_dir/resource/mod.gameevents
  (player_death / player_hurt field lists);
  https://pkg.go.dev/github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/events
  (+ `common.Player.HasHelmet()`), both retrieved 2026-11-11.

- **Headshot soundevents are networked in demos (partial coverage)** —
  the `Player.DeathHeadShot*` / `Player.DamageHeadShot*` soundevents do
  reach clients through the demo's SOS sound-event messages, so a
  replay can observe them — but only partially: on the golden demo
  (de_cache) `Player.DeathHeadShotArmor.Onlooker` fires ×57 against 85
  headshot kills. Listener-role/onlooker conditions and per-client
  routing mean these messages are NOT a complete headshot record — a
  replay derives headshot facts from `player_death.headshot` and helmet
  from state, never from counting soundevents.
  **Source** — golden-demo soundevent-hash analysis (local probe,
  2026-11-11).

- **Does a CS2 demo record the wall-clock time it was played? (played-at
  date)** — **No: the `.dem` file itself contains NO real-world date
  anywhere.** The Source 2 file header is `PBDEMS2` + 8 skipped bytes
  (protocol ints); the `CDemoFileHeader` net-message carries only
  `demo_file_stamp, patch_version, server_name, client_name, map_name,
  game_directory, fullpackets_version, allow_clientside_*,
  addons, demo_version_name, demo_version_guid, build_num, game,
  server_start_tick` — no timestamp (demoinfocs v6 drops `Parser.Header()`;
  spectra reads this message in `internal/extract/handlers.go`). The
  end-of-demo `CDemoFileInfo` is playback-only (`playback_time/ticks/frames`
  + CS `round_start_ticks`); the one `end_time` in demo.proto is the DOTA
  branch. No demo-carried net-message holds a wall clock — the only `time`
  fields in the wire protos are relative durations. The demoinfocs
  maintainer states it outright (issue #127: "that info doesn't seem to be
  anywhere"), and CS Demo Manager's docs say the same operationally: its
  demo date is "the creation date of the demo file". **The one real
  played-at source is OUTSIDE the `.dem`: the companion
  `match730_*.dem.info` (a serialized `CDataGCCStrike15_v2_MatchInfo`)
  carries `matchtime` (field 2, unix seconds) — verified on two real CS2
  `.dem.info` files (2026-11-11): 1789305587 → 2026-09-13T13:19:47Z and
  1791245536 → 2026-10-06T00:12:16Z, both preceding their `.dem`'s write
  time.** Caveats: it is the GC's match record (start-vs-end semantics not
  established), and it exists ONLY for in-client Valve matchmaking GOTV
  downloads (`.dem` + `.dem.info` pair); Steam-web bz2 downloads, POV
  `record` output, FACEIT and HLTV demos ship no companion, so no played
  date is recoverable from them. Indirect/secondary signals only:
  source-file mtime (≈ download time for GOTV, ≈ recording end for POV,
  arbitrary for copied files), managed-copy mtime (always import time),
  and third-party platform APIs keyed by match id/share code.
  **Source** — demoinfocs-golang v6.0.0-rc.1 module cache
  (`pkg/demoinfocs/parser.go:27-36`, `parsing.go:69-100`,
  `msg/proto/v6/demo.proto:28-42,83-88`,
  `msg/proto/v6/cstrike15_gcmessages.proto:1001-1006`);
  https://github.com/markus-wa/demoinfocs-golang/issues/127 (2019-07-05);
  https://cs-demo-manager.com/docs/guides/demos-analysis#demos-date-are-wrong
  and https://cs-demo-manager.com/changelog (v3.14.0, v3.18.3);
  local decode of two CS2 `match730_*.dem.info` files in
  `~/…/Counter-Strike Global Offensive/game/csgo/replays/` (2026-11-11).

- **Dating a match by patch number (demo header `patch_version`)** — can a
  demo be placed in a CS2 patch window when it carries no played-at date
  (see the played-at entry)? **Yes — the demo header IS the patch number,
  and spectra already stores it.** `CDemoFileHeader.patch_version`
  (`optional int32`, demo.proto field 2; read via
  `RegisterNetMessageHandler(func(*msg.CDemoFileHeader))` — v6 has no
  `Parser.Header()`) holds the in-game `PatchVersion` (`x.y.z.w` from
  `steam.inf`) with dots removed: **1.40.8.9 → 14089, 1.41.1.3 → 14113,
  1.41.9.6 → 14196**. Anchors (2026-11-12): demoinfocs pins protocol 14089
  to the AnimGraph 2 update of 2025-07-28 while the r/cs2 update-bot titles
  that day "Counter-Strike 2 update for 7/28/25 (1.40.8.9)"; 14113 is
  demoinfocs' event-list threshold at the 2025-10-13/15 updates titled
  "(1.41.1.3-rc1)"/"(1.41.1.4)"; the local `steam.inf` reads
  `PatchVersion=1.41.9.6` (VersionDate Nov 04 2026) and spectra' library
  carries 14171…14195 (1.41.7.1…1.41.9.5, 7/7 demos non-zero). The value
  is integer and increases on nearly every client build (≈2–4/month,
  incl. untitled hotfixes) — but **Valve publishes NO numbered patch
  sequence**: an official patch is a date + free-text title, so the
  patch→date window must come from community sources (r/cs2/r/GlobalOffensive
  update-bot titles with `(x.y.z.w)`, cs2news.gg's per-update steam.inf
  snapshots, SteamDB patchnotes date+BuildID, Valve's dated announcements).
  Caveats: `patch_version` is `optional` (0 = unknown, never "patch 0");
  compare decomposed `(x,y,z,w)` tuples, not raw ints, across `y` boundaries
  (`w`/`z` roll 9→0); `matches.patch_version` + text twin `net_proto` exist
  (`schema.sql:16,24`; UI `Match.svelte` "patch {fmtPatch(match.patchVersion)}"), while
  `matchSummaryCols` omits it; within one patch, order by `extracted_at`
  (= extraction completion, `extract.go:409` — import time, not play time).
  The header's `build_num` (field 13) is read by nothing and its semantics
  are unverified; a second copy of the protocol rides
  `CSVCMsg_ServerInfo.protocol`.
  **Source** — demoinfocs-golang v6.0.0-rc.1 module cache
  (`msg/proto/v6/demo.proto:28-44`, `s2_commands.go:724-734` and
  `:501-521`, `constants/constants.go:13-17`, `parser.go:598`);
  https://www.reddit.com/r/cs2/comments/1mbstaq/ (7/28/25 → 1.40.8.9),
  https://www.reddit.com/r/cs2/comments/1o5zu7s/ (10/13/25 → 1.41.1.3-rc1),
  r/cs2 front page "update for 11/11/26 (1.41.9.7)";
  https://cs2news.gg/cs2-update/ (steam.inf PatchVersion/ClientVersion per
  update); https://steamdb.info/app/730/patchnotes/ (date + BuildID);
  https://www.counter-strike.net/news/updates (dated, unnumbered);
  https://github.com/advancedfx/advancedfx/issues/1172 (build 23296257 /
  PatchVersion 1.41.6.2 / ClientVersion 2000827); local probes: install
  `steam.inf` + read-only query of spectra' library (2026-11-12).

- **Map icon logos in a CS2 install** — where the per-map square logos
  live for extraction (the Library's Map column icon). In `pak01_dir.vpk`
  under `panorama/images/map_icons/`: `map_icon_<map>.vsvg_c` — 26
  compiled SVGs, one per map (`de_mirage`, `de_dust2`, `de_nuke`,
  `de_cache`, … plus `lobby_mapveto`, `rush_001`),
  `<svg width="32" height="32" viewBox="0 0 32 32">` (two night variants
  32×33, `cs_italy` 31×31) — **square**, colored vector paths, no
  gradients/`<image>`/`<text>`, 4.5–344 KB. Same `.vsvg_c` container as
  the weapon silhouettes (6-byte CRC32 prefix + raw SVG) → decodes with
  the existing `decodeVSVG`, no new decoder; the map name is the key, and
  Spectra writes it as the map pack's `logo.svg`
  (`internal/mappack/maplogo.go` — extracted per selected map with the
  pack, so icon-only entries like `lobby_mapveto`/`rush_001` are never
  written). Coverage: every
  `resource/overviews/` map has one except alternate-overview variants of
  the same base map; 8 icon-only maps lack an overview. The same dir also
  carries `mapgroup_icon_rush.vsvg_c` (no `map_icon_` stem — not a map
  logo). Rejected alternatives: `map_icons/screenshots/{360p,720p,1080p}/<map>_png.vtex_c` are WIDE (640×360 / 1280×720 / 1920×1080,
  format 18 = PNG_DXT5, unsupported by `decodeVTex`);
  `map_icon_none_png.vtex_c` is an 80×80 placeholder; the VPK holds **no
  loose png/jpg/tga** (137,845 entries).
  **Source** — local probe of pak01_dir.vpk (2026-11-16); corroborated:
  Source 2 wiki loading-screen guide (a custom map icon is
  `content/panorama/images/map_icons/map_icon_<map>.svg` compiled to
  `.vsvg_c` in `game/…`, shown as the map logo,
  https://www.source2.wiki/CommunityGuides/s2ze/PortingGuide/ExploitingS2/loading)
  and MurkyYT/cs2-map-icons (map icons scraped straight from the game
  depot, `vsvg-converter.js` included,
  https://github.com/MurkyYT/cs2-map-icons) (both retrieved 2026-11-16).

- **Per-round money props (`m_iStartAccount` / `m_unRoundStartEquipmentValue`
  / `m_iCashSpentThisRound`)** — where per-player per-round money comes
  from without a price table: all three values are the GAME's own
  networked props, so no buy-event reconstruction or item-price lookup is
  needed. (1) **money_start** = controller prop
  `m_pInGameMoneyServices.m_iStartAccount` ("Money the player held at the
  start of the current round") — a snapshot taken at round start BEFORE
  any buys, and it absorbs the game's own money resets (golden: $800 on
  counted rounds 1 and 13, the second pistol). At freeze time end the
  identity `startAccount − m_iCashSpentThisRound == m_iAccount` holds
  exactly (no income can land during freeze), and the value is stable
  freeze end → round end (zero drift over all 230 golden player-rounds).
  demoinfocs v6 exposes NO accessor for it — read the raw property
  (`Entity.PropertyValue("m_pInGameMoneyServices.m_iStartAccount")`,
  spectra `extract.roundStartMoney`). (2) **equip** = pawn prop
  `m_unRoundStartEquipmentValue` (demoinfocs
  `Player.EquipmentValueRoundStart()` — "before the player has bought any
  new items in the freeze time"): the inventory value carried INTO the
  round, free spawn pistol included ($200 on a bare pistol round —
  golden rounds 1 and 13 read 200 for every player), updated every round
  (carried rifles show as thousands) and stable within the round.
  (3) **spent** = controller prop `m_pInGameMoneyServices.m_iCashSpentThisRound`
  (demoinfocs `Player.MoneySpentThisRound()` — "Money spent so far in the
  current round"): the game's own per-round buy counter, zeroed at
  RoundStart. **Sample point = RoundEnd**: buys continue after freezetime
  while `mp_buytime` is open (CS2OpenDev convars: default 90 s from round
  start; golden measured 15 player-rounds whose counter grew between
  freeze end and round end — a freeze-end sample would undercount them),
  while no spend lands between RoundEnd and the next RoundStart (golden
  gap-buy check on the cumulative `m_iTotalCashSpent` = 0), so the
  RoundEnd read is the round's final, complete spend. All three props
  survive to RoundEnd for dead players (pawns are not destroyed until the
  next round start; golden: 0 of 230 pawns gone). A player not connected
  at RoundEnd has no sample — consumers keep an absence-as-zero default.
  Characterized end-to-end by `extract.TestDiagRoundMoneyProps`
  (SPECTRA_DIAG=1) on golden/de_cache.dem.zst.
  **Source** — CS2OpenDev schema
  `CCSPlayerController_InGameMoneyServices`
  (m_iStartAccount / m_iCashSpentThisRound field docs,
  https://cs2opendev.github.io/CS2OpenDev-Docs/schemas/server/CCSPlayerController_InGameMoneyServices/);
  CS2OpenDev convars (`mp_buytime` default 90,
  https://cs2opendev.github.io/CS2OpenDev-Docs/convars/);
  demoinfocs-golang v6.0.0-rc.2 `pkg/demoinfocs/common/player.go`
  (`EquipmentValueRoundStart` / `MoneySpentThisRound` doc comments);
  local characterization on golden/de_cache.dem.zst (2026-11-18).

- **Map geometry format in a CS2 install (BSP or not)** — whether CS2 maps
  can be read as Source 1 `.bsp` (the format `saiko-tech/bsp-tracer` parses).
  Answer: **no.** CS2 ships compiled Source 2 maps: `game/csgo/maps/<map>.vpk`
  holds `maps/<map>.vmap_c` (a compiled vmap). Physics for collision is
  embedded in that resource (`embedded_physics` / `phys_data_block` strings
  in `de_cache.vpk`). There are no `.bsp` files in the install. bsp-tracer is
  a CS:GO (Source 1) BSP reader built on `galaco/bsp`, so it does not apply
  to CS2 maps. A tracer on CS2 needs a Source 2 vmap reader and the embedded
  physics decode. The map VPKs are separate from `pak01_dir.vpk`, which the
  repo's cs2find index does not cover.
  **Source** — local listing of `game/csgo/maps/de_cache.vpk` (2026-11-21;
  `grep` of directory strings, not a decode); bsp-tracer README and
  `pkg/bsptracer` imports (`github.com/saiko-tech/bsp-tracer`, MIT, last
  updated 2024-03-22; retrieved 2026-11-21).

- **Reading CS2 map geometry and collision (options, 2026-11-22)** — how to
  get triangles from a CS2 map without a BSP reader.
  - **ValveResourceFormat (VRF), C#, MIT.** The mature reference. It decodes
    `vmap_c` and `vphys` (physics collision) and exports glTF. The
    `MapExtract` class has `LoadWorldPhysics()`. Per its format-support
    guide, `vphys` geometry goes into vmdl/vmap exports. Older community forks
    list vphys as unsupported, so their tables are outdated.
  - **atomicbool/cs2-map-parser, C++, no license.** Extracts a `vphys` from a
    VPK and converts it to triangles for visibility checks. Not a Go option,
    and unlicensed, so it is reference-only.
  - **awpy / cs2-nav (Python, Rust).** Parse CS2 `.nav` navigation meshes.
    These are walkable areas, not collision geometry. Useful for a different
    question.
  - **galaco/bsp (Go).** Source 1 BSP only (versions 20 and 21). Does not
    read Source 2 vmaps.
  - **No Go library found** that reads CS2 `vmap` or `vphys`. A Go route needs
    a DMX/KV3 reader (vmap is a DMX file, binary encoding v4, with half-edge
    mesh data). Or shell out to VRF.
  **Source** — web search 2026-11-22; https://github.com/ValveResourceFormat/ValveResourceFormat;
  https://s2v.app/ValveResourceFormat/guides/format-support.html;
  https://s2v.app/ValveResourceFormat/api/ValveResourceFormat.IO.MapExtract.html;
  https://github.com/AtomicBool/cs2-map-parser; https://awpy.readthedocs.io/en/latest/nav.html;
  https://github.com/Galaco/bsp; https://developer.valvesoftware.com/wiki/VMAP.
  The VRF `MapExtract` method names come from the search snippet; check them
  against the repo before relying on them.

- **CS2 navigation meshes ship in the map VPKs (`maps/<map>.nav`, 2026-12-05)** —
  the bot pathfinding mesh is a DISTRIBUTED file, not runtime-generated:
  every gameplay map VPK in the local install (23 of 23 `de_*`/`cs_*`/`ar_*`
  plus `rush_001` and `lobby_mapveto`) contains an embedded
  `maps/<map>.nav` entry (de_nuke.nav 588,987 B; lobby_mapveto.nav 970 B;
  `_vanity` and `workshop_preview_*` shells have none or a 247-byte stub).
  `pak01_dir.vpk` carries only global nav config (`scripts/nav_hulls.vdata_c`,
  `scripts/navlinks.vdata_c`), never a per-map mesh. Format (VRF's reference
  reader): LE magic 0xFEEDFACE, version 36 / sub-version 1 / navgen version
  13 on all 10 competitive maps probed; then place names, a shared polygon
  vertex table (v≥31), areas (id, int64 attribute flags, hull index, polygon
  index → 3–4 corner polygon with per-corner z, per-corner connection lists
  of (area-id, edge-id), hiding-spot records, ladders-above/below id lists),
  a ladder table (id, width, top/bottom xyz, length, direction, and the
  connected top-forward/left/right/behind + bottom/left/right area ids),
  transformed bounds, generation params (per-hull radius/height/max-climb/
  max-slope/jump bounds — measured dust2+nuke: radius 16, height 71, crouch
  35.5, maxClimb 16, maxSlope 50°, jumpDown 157, jumpHorizBase 64,
  jumpUp 68), then KV3 blocks (movable-mesh settings, game data, extra gen
  params, custom data — CS2 stores bot analysis/hiding spots there).
  Attribute 0x10000 = CrouchHeight (44 areas de_nuke, 83 de_cache, 14
  de_dust2); the named flags (Jump 0x2, Stairs 0x1000, …) apply to v≥35,
  and no area in the maps probed carried any flag other than CrouchHeight —
  walk vs jump vs fall is NOT tagged per edge; it emerges from the hull's
  gen params. Measured by a scratch decode of the local install's files
  against VRF's reader: de_dust2 2,242 areas (exactly matches awpy's
  published count), de_nuke 3,040 areas + 6 ladders (rises 93–271 u; all
  ladder tops sit inside the single 3,032-area ground component — an
  8-area island at (948,−1180) is unreachable even via ladders),
  de_cache 2,209 + 1, de_mirage 2,544 + 2, de_inferno 2,739, de_overpass
  3,938 + 1, de_train 2,154 + 11, de_ancient 1,969, de_anubis 2,633,
  de_vertigo 2,105 (2,073 XY-stacked area pairs >48 u apart — the
  multi-level ambiguity is explicit in nav). Point checks on de_nuke: the
  documented walk-flood boundary crossing (2192,−576) and the east-edge
  ledge (3240,−1016) are OUTSIDE the nav union; the ramp foot (1624,−536)
  is inside with area z −412..−348 (pipeline: −416 floor → −352 ledge).
  **Source** — local install probe + scratch parser (2026-12-05):
  `maps/*.vpk` VPK v2 tree listing and a full decode of ten `.nav` files;
  VRF `ValveResourceFormat/NavMesh/{NavMeshFile,NavMeshArea,NavMeshConnection,
  NavMeshLadder,NavMeshGenerationParams,NavMeshGenerationHullParams,
  NavMeshHidingSpot,NavMeshTransformedBounds,NavAttributeFlags}.cs`
  (MIT, fetched 2026-12-05),
  https://github.com/ValveResourceFormat/ValveResourceFormat/tree/master/ValveResourceFormat/NavMesh
  and
  https://s2v.app/ValveResourceFormat/api/ValveResourceFormat.NavMesh.NavMeshFile.html
  (2026-12-05); awpy nav docs ("awpy-data supplies CS2 .nav files",
  "CS2 ships 36", dust2 2,242 areas),
  https://awpy.readthedocs.io/en/latest/nav.html (2026-12-05);
  Rust parser cs2-nav, https://docs.rs/cs2-nav (2026-12-05).

- **Nav corpus census, frame margins, and the train T-spawn gap
  (2026-12-05, adoption run)** — measured while landing the nav-backed
  zone path (owner ruling, 2026-12-05, FULL ADOPT):
  - Every shipped `.nav` parses CLEAN through the v36/navgen-13 gate on
    all ten supported maps; the four inline Binary-KV3 blocks' length
    arithmetic matched the decoder's ground truth on **40/40 blocks**
    across those files (no comp-with-blobs refusal ever fires).
  - **Ladder census** (climbable ladder table entries): de_train 11,
    de_nuke 6, de_mirage 2, de_cache / de_overpass / de_vertigo 1 each;
    de_ancient, de_anubis, de_dust2, de_inferno 0.
  - **Frame containment** (nav union vs physics-geometry AABB): margins
    ≥ 62u on every axis — de_nuke min 444u (z low), de_cache min 62u
    (z low; nav z 1586..1906 sits inside the elevated world 1524..3331).
    A +4096z stale-frame shift is refused (CheckFrame's 16u tolerance is
    far inside real in-frame slack).
  - **Coverage gap:** de_train's overview T-spawn marker (−1806, 1033)
    has NO nav area within ≥80u (cross-pattern probe), while geometry
    has occupied floor at z −232 only 14u away — a playable floor outside
    the nav union. A reachability seed anchored there cannot snap, and the
    nav path falls back to geometry for that map (reported, not silent).
  **Source** — install-gated tests `src/internal/navmesh/
  real_install_test.go` and the kv3DocLen cross-check against the
  research probe (2026-12-05); spawn probe points (2026-12-05).

- **Binary KV3 v5 and the physics layout in CS2 map resources (2026-11-22, spike)**
  - Resource container: 16-byte header (file size, header version 12, version,
    block offset, block count). Directory entries are 12 bytes: FourCC, offset
    relative to the offset field, size. The directory starts at `8 + blockOffset`.
  - `maps/de_cache.vmap_c` has blocks RERL, RED2 and an empty DATA. The KV3
    manifest is in **RED2** (it lists 803 child resources, including
    `maps/de_cache/world_physics.vmdl`).
  - `world_physics.vmdl_c`: block **PHYS** (22.7 MB KV3 v5, **zstd**
    compression = 2). `m_parts[0].m_rnShape.m_meshes` holds 11 triangle meshes:
    `m_Vertices` (float32 x3, 12 bytes each) and `m_Triangles` (three int32
    indices, 12 bytes each). Also `m_Nodes` (32-byte kd nodes) and
    `m_Materials` (one entry per triangle). Also `m_hulls` (4608 convex hulls).
  - Measured: 853,728 vertices, 1,543,751 triangles across the 11 meshes, all
    indices in range, all vertices inside their mesh bounds.
  **Source** — VRF (`ValveResourceFormat/Resource/Resource.cs`,
  `Resource/ResourceTypes/BinaryKV3*.cs`, `Resource/ResourceTypes/RubikonPhysics/Shapes/Mesh.cs`,
  `.../Shapes/Hull.cs`; MIT, fetched 2026-11-22 via gh api); the decode
  itself is the spike in `src/internal/source2/` and its end-to-end test
  `src/internal/mappack/source2_spike_test.go` (run against the local install).

- **Physics mesh BVH addressing (2026-11-22, measured)** — kd nodes are 32 bytes
  (min, packed type/offset, max, triangle offset). Split nodes (type 0..2) are
  depth-first: the first child is the next node, and the second child is at
  `index + ChildOffset` (relative, not absolute). Leaves (type 3) hold
  `ChildOffset` triangles from `TriangleOffset`. Verified on de_cache mesh 0: all
  311,281 inner nodes satisfy the invariant under this reading.
  **Source** — the layout in VRF `Resource/ResourceTypes/RubikonPhysics/Shapes/Mesh.cs`
  (fetched 2026-11-22), plus the measurement in `src/internal/mappack/source2_raycast_test.go`.

- **Player step height (walk up without jumping)** — 18 units is the
  Source-engine default (`sv_stepsize`) across the CS lineage: CS 1.6 and
  CS:Source list the default as 18, and the CS:GO mapper's reference gives
  "maximum object height for stepping without jumping: 18" (stairs 16 deep ×
  8 high). `sv_stepsize` exists in CS2's convar list (build 11268945,
  Nov 2026); a CS2-specific default value was not directly confirmed — treat
  18 as the conservative generic walk bound, not a measured CS2 value.
  Related movement constants measured by the community (awpy/cs2-nav):
  standing jump ≈ 55.8 units, crouch jump ≈ 66.0 units, gravity 800,
  player 32 wide × 72 tall × 54 crouch.
  **Source** — https://slashplay.gg/commands/counter-strike-source/sv_stepsize
  and https://slashplay.gg/commands/counter-strike-1-6/sv_stepsize
  (2026-12-04);
  https://www.worldofleveldesign.com/categories/csgo-tutorials/csgo-sdk-beginner-03-scale-dimension-proportion.php
  (2026-12-04); https://docs.rs/cs2-nav/latest/src/cs2_nav/constants.rs.html
  (2026-12-04); https://s2v.app/SchemaExplorer/cs2/convars (2026-12-04).

- **Player hull dimensions (32 wide, 54 crouched)** — the player's collision
  box is **32 units** wide and **54 units** tall while crouched (72 standing).
  The floor map's clearance probe is exactly that box: `PlayerWidth` 32 and
  `CrouchHeight` 54 in `internal/floors` (registered as FLOOR_PLAYER_WIDTH /
  FLOOR_CROUCH_HEIGHT). cs2-nav's constants carry the same numbers
  (`PLAYER_WIDTH` 32, `PLAYER_CROUCH_HEIGHT` 54) and cite Valve's mapper's
  reference for them.
  **Source** — https://docs.rs/cs2-nav/latest/src/cs2_nav/constants.rs.html
  (2026-12-14), citing
  https://developer.valvesoftware.com/wiki/Counter-Strike:_Global_Offensive/Mapper%27s_Reference
  (2026-12-14).

- **Jump height: 56 moving vs 65 stationary crouch (2026-12-05, owner)** —
  The crouch-jump max (65u) applies only to a STATIONARY vertical jump; a
  normal jump with horizontal travel tops out at **56 units** (owner,
  verbatim: "the max height is for a stationary vertical crouch jump.
  Normal jumps have a max height of 56 units (without crouching)").
  Corroboration: the awpy/cs2-nav constants cited in the step-height entry
  above (JUMP_HEIGHT 55.83, CROUCH_JUMP_HEIGHT 66.02). Applied in
  `internal/elevzone` as `NormalJumpRise = 56` — the moving quarter-ellipse
  bound — with `JumpRise = 65` retained for the stationary case (horizontal
  travel within one cell) and as the absolute rise cap; measured on the
  ten-map corpus before adopting, 0 jump edges depend on the stationary
  carve-out, while 2,742 of 6,836 recorded jump bridges fall outside the
  tightened moving ellipse.
  **Source** — owner ruling (2026-12-05);
  https://docs.rs/cs2-nav/latest/src/cs2_nav/constants.rs.html
  (2026-12-04).

- **Foliage/leaves and sight lines (do leaf cards occlude?)** — leaves and
  thin foliage are NOT occluders: sight through them is valid and bullets pass
  through. CS2's physics config registers the collision group
  `foliage_no_collision_pass_bullets` ("not solid to players or npc and passes
  bullets"), and its `grating` twin ("Solid to everything but bullets") shows
  the game distinguishes these cases explicitly. Competitive map maintenance
  treats foliage as visual clutter to trim when it hides players (CS:GO
  2019-12-13: Overpass "Pruned some shrubbery" after visibility complaints;
  CS2 2024-11-13: Overpass "Removed large ivy-models", "Deleted a tree that
  interfered with a line of sight", "Removed a chain link fence … that made
  players hard to see"). Tree trunks/branches are ordinary solid geometry
  (wallbangable like any surface) — only the leaf/branch cards are the
  judgment class. Caveat: a community test found tree canopies block
  smoke-grenade spread (the smoke volume collides with canopy geometry) —
  that is a different system from bullet/visibility lines.
  **Source** — https://cs2opendev.github.io/CS2OpenDev-Docs/props/
  (collision groups, build 27045800, Steam date 2026-11-30; retrieved
  2026-12-04); https://www.hltv.org/news/28643/csgo-update-brings-mirage-overpass-changes-tweaks-agent-visibility
  (2019-12-14); https://www.talkesport.com/news/cs2/new-cs2-update-brings-massive-tweaks-to-overpass-changes-explained/
  (2024-11-14); smoke-vs-trees community test
  https://www.youtube.com/watch?v=GZPFIhBhj6Q (retrieved 2026-12-04).

- **Ladder climbability and world physics geometry (can a ladder be
  identified generically?)** — NO, not from collision geometry alone.
  Climbability is not a geometric property: the Source convention is a
  brush carrying the ladder material/texture (e.g.
  `tools/toolsinvisibleladder`, surface property `ladder`) — the brush is
  an ordinary solid clip whose *material* makes it climbable, so a ladder
  brush is geometrically indistinguishable from any thin wall, and the
  physics extract (meshes + convex hulls) carries no material, contents,
  or surface-property fields (verified: `source2.Mesh`/`source2.Hull` are
  vertices/planes only). CS2 does declare a `func_ladder` entity class
  (`C_FuncLadder`, schema keyvalues `point1`/`m_vecLocalTop`,
  `m_bFakeLadder`), but a local probe of all ten supported maps' entity
  lumps (`maps/<map>/entities/*.vents_c` via the mappack decoder) found
  **zero** ladder entities — the shipped maps do not use the class, so
  even the generic classname signal never fires. Vents are not a separate
  class: vent tunnels modeled as world brushes are ordinary walkable
  geometry (their floors rasterize like any other); prop-built vent
  pieces fall under the known props-not-in-world-physics
  under-coverage. Consequence for the elevation-zone pipeline: a
  connection that in-game is a ladder climb is outside the walk/jump
  reachability model (assumption A3) and those regions stay
  occupancy-only — documented limitation, no per-map identification.
  **Source** — local entity-lump probe of the ten supported maps
  (2026-12-04); https://s2v.app/SchemaExplorer/cs2/client/C_FuncLadder
  (2026-12-04); TWHL func_ladder wiki
  https://twhl.info/wiki/page/func_ladder (2026-12-04); World of Level
  Design CS:GO ladder tutorial
  https://www.worldofleveldesign.com/categories/csgo-tutorials/csgo-ladders.php
  (2026-12-04).

- **Ladder identification via RENDER materials — the signal exists
  (2026-12-05, follow-up to the ladder entry above)** — The physics
  extract carries no material fields, but the render cache does: the
  `<map>.render.mats` sidecar names every render triangle's material, and
  the ladder props' compiled materials declare the surface property.
  Local probe (scratch Go test over the install, deleted after the run):
  de_nuke's `materials/models/props/de_nuke/hr_nuke/metal_ladder_001/
  metal_ladder_001{,b}.vmat_c` — in `pak01_dir.vpk`, NOT the map VPK —
  carry `m_stringAttributes: [{m_name: PhysicsSurfaceProperties,
  m_value: ladder}]`: declaration-based, not name-guessing. Sidecar
  census: ladder materials on 9/10 maps (nuke metal_ladder_001{,b};
  dust2/inferno/anubis dust_kasbah_ladder; inferno also
  models/generic/ladder_01; mirage ladderaluminium + ladderwood; de_ancient
  none). Those triangles sit in world coordinates in the render geometry
  and SPAN the gaps the walk/jump model cannot: on de_nuke one cluster
  covers x 926..1129, y −458..−138, z −398..98 (ground → the ladder-4 roof near
  Observation — corrected 2026-12-06: NOT above mini; the Mini place
  volume is at (669,−1663), ~1,100 u away) and another x 242..301, y −715..−359, z −1056..−145
  (ground → the roof above the T lobby, where the hand reference expects
  its −172/−180 surfaces). Consequence: ladder connectivity IS generically
  derivable — a climbable connection from the occupied nodes at a ladder's
  base to the occupied nodes at/inside its footprint top, keyed by the
  material declaration — but the elevation-zone pipeline reads only
  world_physics (props excluded) and its wiring lives in the held
  Phase-3 extraction files: designed, not wired; the ladder-4-roof and
  T-roof misses remain ladder-class until that lands. **The real Mini
  roof miss is NOT ladder-class** (no ladder material within 150 u of
  it) — it is the shared connectivity gap in the Mini-roof entry below.
  **Source** — local probe of the ten-map `.render.mats` sidecars and the
  `pak01_dir.vpk` material declarations (2026-12-05); the physics-extract
  limitation in the entry above (2026-12-04).

- **Out-of-bounds enforcement lives in neither the entity lumps nor
  world_physics (2026-12-05, quality-pass follow-up)** — Question: do the
  entity lumps carry boundary volumes (trigger_hurt / trigger_playerclip /
  func_playerclip) the elevation-zone pipeline could read as generic
  occupancy exclusions? Probe (scratch Go test over all ten maps'
  `maps/<map>/entities/*.vents_c`, deleted after the run): **no
  trigger_playerclip or func_playerclip on any map, and trigger_hurt only
  on de_vertigo** — ×6 there: one full-map death floor (z 9472..9664,
  x −4096..3296, y −3040..2560) plus five local hurt zones; the other
  nine maps ship no kill/boundary volumes at all. What exists is
  `func_brush` (1–53 per map, thin local blockers) and
  `func_clip_vphysics` (0–16 per map), which is solid to VPhysics objects
  only — "QPhysics objects (such as players) can pass freely". None of
  these volumes covers any of the nine sampled flood-escape crossings
  (nuke ×4, anubis ×2, dust2 ×3), and nuke's reachable set spans the
  entire worldcol extent — so neither data source encloses the playable
  area on the escape-heavy maps. `cs_minimap_boundary` (exactly four
  point markers per map, no model) forms a quadrilateral covering only
  69–89% of the drawn radar footprint (nuke 84.8 / anubis 89.2 /
  dust2 69.2 percent) and does not separate the crossings — not a usable
  boundary either. Consequence: the entity-volume exclusion fix
  (occupancy rejection inside trigger volumes via readModelHull +
  worldPlanes) is generic and cheap but has nothing to read on nine of
  ten maps; the outside-flood stays a model limit there.
  **Source** — local probe of the ten maps' entity lumps (2026-12-05);
  https://developer.valvesoftware.com/wiki/Func_clip_vphysics
  (2026-12-05).

- **No unread collision source exists in the map archives (2026-12-05,
  RED2 manifest probe)** — Question: the sampled escape crossings were
  open in `world_physics`, but other data sources carry PHYS blocks
  (entity models do) — is there a second collision tree the pipeline
  never reads? Probe (scratch Go test, deleted after the run):
  de_nuke's `maps/de_nuke.vmap_c` RED2 manifest has **820 children —
  exactly one physics model** (`world_physics.vmdl`, PHYS 4.69 MB, 11
  meshes / 5,988 hulls); the suffix histogram is 806 `.vmdl` (entity
  brush models plus worldnode render models), 3 `.vrman`, 1 `.vwnod`,
  1 `.vwrld`, 1 `.vvis`, 1 `.vents`, 6 `.vtex`, 1 `.vdata` — no clip or
  player-clip model, no second physics file. The unread resources were
  decoded and key-scanned recursively for collision markers
  (collis/phys/clip/trace/hull/solid): `worldnodes/n0.vwnod` DATA is
  the render scene graph (m_sceneObjects, m_aggregateSceneObjects,
  vis clusters — zero hits), `world.vwrld` DATA holds only
  m_entityLumps/m_worldNodes references, `world.vvis` is PVS, the
  `.vrman` files are manifests, and every worldnode aggregate `.vmdl`
  carries render blocks (MVTX/MIDX/MDAT) with **no PHYS block**. A
  walk-band probe ([z+18, z+54], the walk-edge midpoint rule) at the
  sampled crossings confirms `world_physics` is clear exactly where the
  model walked; the taller-box hits there are overhangs above the walk
  band and centre-probe blocks the model already resolves through
  corner placements. Conclusion: the out-of-bounds flood crosses
  geometry that is open in every collision source the archives carry —
  no read-side (barrier-missing) fix exists; only model-bound tuning or
  spatial rules can close it.
  **Source** — local probe of de_nuke's vmap_c RED2 manifest, the map
  VPK's 827 entries, and the unread resources' DATA blocks (2026-12-05).

- **Server visibility vs alpha-tested materials (do window bars / a grating
  texture block the server's line of sight?)** — The server never samples
  texture alpha. Visibility/bullet traces test a brush's (or model's)
  CONTENTS flags, which the map/material compiler assigns from the
  material's declarations (e.g. `$contents "grate"` /
  `%CompilePassBullets` for alpha-tested textures). Valve documents
  `CONTENTS_GRATE` as "alpha-tested 'grate' textures. Bullets/sight pass
  through, but solids don't", and `MASK_VISIBLE` ("everything that blocks
  line of sight for players" = `CONTENTS_SOLID|CONTENTS_MOVEABLE|
  CONTENTS_OPAQUE`) does NOT include `CONTENTS_GRATE` or `CONTENTS_WINDOW`
  — so a grate/alpha-cut brush is transparent to the engine's LOS trace,
  while bullet traces (`MASK_SHOT`, which in the CS2 client headers still
  lists `CONTENTS_GRATE`) stop on it. Two consequences for a sightline
  model: (1) the server's ground truth is per-brush contents assigned at
  compile time, never per-texel — a per-texel alpha model is a claim about
  the RENDERED world (what a player sees and aims through), which is the
  world Spectra's render-geometry occluder is validated against; (2) there
  is no server-side "mostly opaque" middle ground — for a surface the
  server deems sight-transparent, more openness never contradicts it, and
  blocking is the assumption that needs the render-world evidence.
  **Source** — https://developer.valvesoftware.com/wiki/CONTENTS_DETAIL
  (grate flag description; retrieved 2026-12-04);
  https://github.com/ValveSoftware/source-sdk-2013/blob/master/src/public/bspflags.h
  (CONTENTS_*/MASK_VISIBLE/MASK_SHOT; retrieved 2026-12-04);
  https://github.com/7sim/CS2-Internal/blob/main/core/sdk/interfaces/trace.h
  (CS2 runtime masks — CONTENTS_GRATE in MASK_SHOT; retrieved 2026-12-04).

- **Door entities in demos and in the entity lump (state, pose,
  destructibility) — do demos transmit enough for state-aware door
  occlusion?** — YES for the doors that exist on the shipped maps, on both
  axes the render-geometry policy was worried about (state AND pose):
  1. **Transmission.** `prop_door_rotating` entities appear in the demo
     entity stream as server class `CPropDoorRotating` (in PVS; they
     appear/disappear with PVS, and entity indices are recycled across the
     match — a physical door is re-seen under new ids). Probed: golden
     de_nuke (112 door entity instances), de_cache (26), de_inferno (26),
     and a de_inferno download demo (25); de_ancient, de_anubis, de_dust2
     and de_mirage demos had ZERO door entities, matching their lumps
     (no door entities). On de_nuke, 205 of 206 kills had at least one
     door entity in the stream at the kill tick, with states observed at
     kills: closed 578, open 80, closing 3, opening 2 (per-door
     observations) — doors are commonly NOT closed when a kill happens.
  2. **State.** Prop doors carry `m_eDoorState` (`DoorState_t`:
     0 DOOR_STATE_CLOSED, 1 OPENING, 2 OPEN, 3 CLOSING, 4 AJAR), NOT
     `m_toggle_state` — `m_toggle_state` (`TOGGLE_STATE`, 0 DOOR_OPEN, 1
     DOOR_CLOSED, 2 DOOR_OPENING, 3 DOOR_CLOSING) belongs to
     `CBaseToggle`/`CBaseDoor` (func_door brush doors), which no local
     demo contained, so **`m_toggle_state` transmission is unproven here**
     (no brush-door demo available; brush entities in general ARE
     transmitted — CFuncBrush/CBaseButton/CBreakable all appear in the
     de_nuke demo). Golden de_nuke: 138 `m_eDoorState` transitions over
     the match, states 0-3 all observed, with live opening→open→closing
     sequences (e.g. tick 84850 opening, 84878 open, 85028 closing).
  3. **Pose (the upgrade over open/closed gating).** The door leaf's
     actual orientation IS transmitted: `CBodyComponent.m_angRotation`
     updates EVERY TICK of a swing (yaw stepping ~3.125°/tick from 0° to
     ±90°, both directions observed), plus
     `CBodyComponent.m_cellX/Y/Z` + `m_vecX/Y/Z` origin. 1982 pose
     updates on the golden nuke demo. `m_closedAngles`/`m_closedPosition`
     are also in the stream. So an open door's leaf pose at a kill tick is
     recoverable from the demo — "actual leaf pose gating" is viable, not
     just open/closed gating. Swing direction varies per opening of the
     SAME door (the same de_nuke door opened to +90° on most openings and
     −90° on one),
     consistent with the owner's rule that a door swings away from its
     last opener — i.e. state alone never determines where the leaf is.
  4. **Entity lump (local install, all ten supported maps).** Doors are
     sparse: de_nuke 4× `prop_door_rotating`, de_vertigo 2×
     `func_door_rotating`, de_cache/de_inferno/de_overpass 1× each, and
     zero on de_ancient, de_anubis, de_dust2, de_mirage, de_train. Every
     door entity carries a `model` key ending `.vmdl` (props:
     `models/props/...vmdl`; the vertigo brush doors:
     an entity-scoped `maps/<map>/entities/<door>.vmdl`), so re-adding the excluded
     classes to `placedMeshes()` WOULD load their geometry (the `.vmdl`
     suffix check passes). No start-open key exists in the lump: every
     door has `spawnpos=0` (spawn-closed per `FuncDoorSpawnPos_t` /
     `PropDoorRotatingSpawnPos_t`: 0=closed, 1=open[forward/back]) and no
     start-open spawnflag bit, so the lump pose = closed assumption holds
     for the shipped maps. Keyvalues also include `forceclosed`,
     `distance`/`opendir`/`ajarangle`
     and sound overrides; `health=0`, `dmg=0` on all probed doors.
  5. **Destructibility — destruction IS observable; damage is an inferred
     model swap (2026-12-07).** A door is destroyed by deleting its entity: on golden
     de_nuke, the entity disappears from the demo's entity stream
     mid-round (no door stood at its origin again before the next round)
     24 times, all on the top-layer door at (257,-1310,-416) — the
     first at tick 11861, the last at 179282 — and 23 of those 24 had an
     HE detonation within 300 units and 300 ticks before. Every door
     entity is deleted and recreated as a new entity at each round start,
     and every recreated door carries its intact `m_hModel` (the 124
     generations' initial model is one value), so a respawn restores the
     intact door. Extraction records these as destroyed spans (doors.json
     key `g`; the replay does not draw them; the sight-line occluder lets
     them through). Round-boundary churn is excluded: deletions at a round
     start, and the teardown of several doors at a round end.
     Door entities transmit no health/lifeState/damage property
     (`m_iHealth` is transmitted for player pawns only); damage is seen only
     through `CBodyComponent.m_hModel` (below). The schema corroborates a
     separate destruction mechanism: `CPropDoorRotating` is derived from
     `CPropDoorRotatingBreakable`, and `CBreakableProp` carries `m_iHealth`,
     `m_OnBreak`, `m_hBreaker`, none of which are transmitted for doors.
     **Damage, inferred (2026-12-07).** `CBodyComponent.m_hModel` is a
     resource handle compared for equality only; its names are not
     recovered (the handles did not match a MurmurHash64A of any door
     model path in the install, but the known-intact handle did not match
     either, so that test is no counter-evidence). Evidence on golden
     de_nuke: every door entity is created with one handle (the intact
     model, 13506340285893956814); six door entities change to a different
     handle, first to 11854304573097678638 at 22342 (two doors), 61959 (the
     top-layer door), 70626, 149758 and 149835; no change happens at a round
     start; every recreated door is intact again. The top-layer door then
     steps 11854… -> 5550701383053343002 (62125) -> 14367283058860035795
     (63056) and is deleted at 63893 (destroyed). The install ships de_nuke
     door models named `metal_door_001_br_dm01_01`, `_br_dm02_01`,
     `_br_dm02_02`, `_br_dm03_01`, `_br_dm03_02` beside `metal_door_001`
     (the `dm` variants are the likely damage stages; the handles are not
     matched to them). Inference, not verified: a changed model means the
     door took damage, and the handle goes back to intact on respawn. The
     rule the replay uses is per entity: damaged = its model differs from
     the one its entity was created with, until destroyed, deleted or
     recreated. A door first seen already damaged (a POV demo joined late)
     reads as intact. Shot test (`TestDoorShotDump`, 3,841 weapon_fire
     events incl. knives, a shot counts within 40 units of the posed leaf,
     occlusion ignored): within 64 ticks before the 8 swap events, 1 had a
     shot (63056, Tec-9 and M4A1 misses of 29-40 units); within 128 ticks,
     3 had a damage-capable hit (all on the top-layer door; the others
     rest on flashbangs or nothing); 2 at 22342 have no shot, HE or bomb
     nearby. Controls: 10 of 200 random mid-round ticks hit the same 64-tick
     test (5%). Doors clearly shot without a swap are common (516 shots on
     the top-layer door, 6 followed by a swap). The shot test is therefore
     INCONCLUSIVE, neither confirming nor refuting the rule: it depends on
     guessed windows, ignores occlusion, and misses unknown damage sources
     (explosions outside the HE list, bombs, other players' damage not
     tied to a shot).
     Built on this inference: doors.json key `d` (damaged spans), drawn
     yellow by the replay; the sight-line occluder is unchanged. The schema corroborates that
     destruction is a separate mechanism: `CPropDoorRotating` is derived
     from `CPropDoorRotatingBreakable`, and `CBreakableProp` carries
     `m_iHealth`, `m_OnBreak`, `m_hBreaker`, none of which are transmitted
     for doors. Earlier text said "mostly NO" (2026-12-04, no door shot in
     the probed demos); the 2026-12-07 de_nuke evidence supersedes it for
     whole-door destruction.
  6. **Double-hinged doors — owner-asserted** ("all doors in CS2 are
     double-hinged"), NOT corroborated by the schema or lump: each door is
     ONE entity with one origin/angles/model (a double doorway is two
     separate one-leaf entities side by side, not one two-leaf entity;
     `m_hDoorList` on `CBasePropDoor` links grouped doors). Whether the
     leaf model itself contains both leaves could not be checked here.
  **Source** — local demoinfocs-v6 probe of seven golden demos plus one
  download demo (golden `de_nuke`, `de_cache`, `de_inferno`, …; 2026-12-04,
  test `TestGoldenNukeDoorStateTransmitted` in `internal/extract` pins the
  nuke result); local entity-lump probe of the ten supported maps via the
  mappack decoder (2026-12-04);
  https://cs2opendev.github.io/CS2OpenDev-Docs/schemas/server/TOGGLE_STATE/
  (build 27045800, retrieved 2026-12-04);
  https://cs2opendev.github.io/CS2OpenDev-Docs/schemas/server/DoorState_t/
  (2026-12-04);
  https://cs2opendev.github.io/CS2OpenDev-Docs/schemas/server/CBaseDoor/
  (2026-12-04);
  https://cs2opendev.github.io/CS2OpenDev-Docs/schemas/server/CPropDoorRotating/
  (2026-12-04);
  https://cs2opendev.github.io/CS2OpenDev-Docs/schemas/server/FuncDoorSpawnPos_t/
  (2026-12-04);
  https://cs2opendev.github.io/CS2OpenDev-Docs/schemas/server/PropDoorRotatingSpawnPos_t/
  (2026-12-04); owner domain facts (destructible/partial, double-hinged,
  swing-away-from-opener), marked above where unverified (2026-12-04).

- **Door leaf orientation: render mesh vs collision hull (prop doors)** —
  for the door models probed, the render mesh and the PHYS collision hull
  of the SAME model can disagree on the leaf's horizontal axis. On
  `models/props/de_nuke/hr_nuke/metal_door_001/metal_door_001_br.vmdl` (all
  four nuke doors) the render leaf is 60 u along model +X (bounds X 0..60,
  Y ±5.6, Z 0.5..110) while the PHYS hull is 60 u along model +Y (X ±1,
  Y 0..60, Z 0..110). On `models/props_downtown/metal_door_112.vmdl`
  (de_overpass, yaw 270) the render bounds are Y-up (X 0..55, Y 0..111,
  Z ±4) while the hull is Z-up (X ±1, Y 0.8..55, Z 0.2..111). The
  inferno and cache door models agree (render and hull both 54-57 u along
  X). In the static world, the vertical faces of the nuke doors at
  (305,-1350) and (257,-1310) (yaw 0) lie in planes of constant X, i.e. the
  doorway runs along Y, matching the hull, not the render. The two bottom
  nuke doors' hulls tile the plane x=1047 from y=-920 to -1040, meeting at
  y=-980 when shut. Bones: every model here has one bone with rest rotation
  (0.7071, 0, 0, 0.7071) (90 deg about X) and, where present, an inverse bind
  pose of the inverse of that rotation; these cancel at rest, so the bone
  data alone does NOT explain the render/hull gap (the nuke and inferno
  models carry the same bone). The cause of the render-side difference is
  not established. The door leaf is chosen per model (`mappack`
  `doorLeafGeometry`): render box within 8 u of the PHYS hull box (min and
  max, each axis) keeps the render meshes ("agree": cache, inferno, the
  vertigo models); else the render meshes are rotated by the one of the 24
  axis-aligned rotations that fits within 8 u ("rotate": nuke, overpass);
  else the hull box alone ("fallback", not hit on the probed models).
  Measured per model (u): nuke render (0..60, ±5.6, 0.5..110) rotated +90
  deg about Z vs hull (±1, 0..60, 0..110), max component difference 4.6;
  cache 3.6; inferno 4.2; overpass rotated (decision "rotate"; the exact
  rotation was not printed), within 8. The two vertigo func_door_rotating
  models are tiny in their model (render about 3×0.4×6 u, hull about
  4×1.4×7 u), so they "agree" at a size far below a door leaf; their
  geometry is not a door leaf and was left as extracted. No probed door
  material was dropped as see-through.
  **Animation question (open).** Whether the gap comes from the model's
  default or closed animation sequence (the `ref` ANIM, one frame, not
  decoded here) rather than the bind pose: not verified. A WebSearch for the
  ValveResourceFormat skinning/rest-pose code returned no source. The general
  skinning rule (pose world × inverse bind = identity at rest) would make the
  rest pose the bind pose, which predicts no gap; so a non-bind rest pose
  would have to come from the animation data, which has not been checked.
  **Source** — local install, `cs2find model` (block and KV3 dump of the
  models above), `cs2find doorwall` (static render world, lump doors and the
  per-model leaf decision and materials) and `cs2find framecheck` (prop
  models), de_nuke/de_cache/de_inferno/de_overpass/de_vertigo, 2026-12-07.
  Observed on the local install's build only.

- **Falls: may a player descend any height, and does fall damage gate
  movement? (the elevation pipeline's fall-edge basis)** — DESCENT IS
  UNBOUNDED; fall damage is a LANDING COST, not a movement gate (it does
  not prevent the fall, so it never bounds the drop height). The common
  shorthand "CS2 has no fall damage" is FALSE: fall damage exists and
  scales with drop height — the mapper reference's table lists 162u or
  less as zero damage for every technique (the smallest listed damaging
  drop is 151u, crouch-jump off while staying crouched), 200u deals
  11–12, 400u deals 62–64 (50–51 running off), it caps at 695 under
  sv_maxvelocity 3500, sv_falldamage_scale can scale it (down to 0),
  and landing crouched costs slightly more than uncrouched. The
  game-side signal exists in demos (spectra's SOS work: `Player.DamageFall`
  ↔ `weapon:'World'` hurt rows, sourced earlier in this file), which is
  damage attribution — nothing about it stops the fall. Movement-wise a
  player leaving a ledge with open air below descends any depth with no
  input and no height cap, so the reachability model may use an
  ANY-depth fall edge (horizontal travel still needs a frozen bound —
  see `internal/elevzone`'s JumpDist rationale).
  **Source** — https://counter-strike.how/viewtopic.php?p=3081 (a
  structured summary of Valve's Counter-Strike: Global Offensive
  Mapper's Reference reachable-heights and fall-damage tables;
  retrieved 2026-12-04) + this file's own SOS probe record of
  `Player.DamageFall`/`weapon:'World'` (2026-11-09).

- **Grenade throw mechanics, and the smoke volume model (CS2)** — what the
  demo cannot tell us, and what the game does. THROW STRENGTH: four input
  forms — full (left-click), lob/short (right-click), medium (both buttons;
  two orders give a longer L→R and shorter R→L medium), plus jump-throw,
  and run-throw: **player movement velocity is added to the grenade's
  initial velocity** (running forward throws further/flatter). The DEMO
  DOES RECORD the strength: the held grenade's weapon entity carries
  `m_flThrowStrength` (1 = left click, 0 = right click, strictly between =
  middle). Measured on golden de_nuke, 440 throws, read in the last
  FrameDone before the projectile is created (at the event the weapon may
  be gone): 1 → 407, 0 → 19, between (0.46–0.52) → 14. The same frame's
  thrower pawn gives, for those 440: crouch 8 (`Flags().Ducking()` and
  `m_pMovementServices.m_flDuckAmount ≠ 0` agree), airborne 47, horizontal
  speed still (exactly 0) 73, walking (≤ 130 u/s) 69, running 298, and a
  direction relative to view yaw (f 350, fl 7, l 1, bl 1, b 6, br 1, r 1,
  fr 0; none for the 73 still). `Player.Velocity()` reads exactly 0 until
  the parser has tracked a player on demos without networked velocity
  (demoinfocs' lazy tracking), so speed is differenced from the thrower's
  own consecutive origins over the real tick gap instead.
  SMOKE VOLUME: the cloud releases "instantly after a very short fuse
  time" that starts ONLY on landing (never midair — so a smoke's
  `smokegrenade_detonate` position ≈ its rest position). The volume
  behaves as a **voxel flood fill from the rest cell bounded by solid
  geometry**, but **no official constants exist to quote** — voxel size,
  fill budget, radius, and bloom duration are unpublished (community
  reimplementation values disagree); `SMOKE_RADIUS = 144` in the replay is
  CS:GO's documented radius (288 u diameter), NOT a measured CS2 value.
  Interactions: bullets punch temporary holes; HE/C4 explosions
  temporarily dissipate the cloud (2026-07-20 patch extended this to the
  bomb); smoke extinguishes molotov/incendiary fire and a firebomb thrown
  into smoke never ignites (spectra stores the demo-side signals — see
  "Smoke ⇄ fire interactions"). `sv_gravity` default = 800 u/s². An
  external design doc's fitted constants (elasticity 0.45, overbounce 2.0,
  ±2 u hull, 0.5 m/s rest stop, per-tick velocity scale 0.40) are ONE
  project's telemetry fit, not published game values — its claimed
  cross-confirmation against Source SDK 2013's `basegrenade_shared.cpp`
  does not hold (that file defers bounce to engine physics and contains
  none of those constants) — do not cite them as truth.
  **Source** —
  https://counterstrike.fandom.com/wiki/Smoke_Grenade ;
  https://neuralboost.gg/blog/counter-strike-2-smoke-grenades-how-smokes-work ;
  https://www.cs2tricks.com/posts/how-to-jump-throw-and-run-throw-grenades-in-cs2-7b46 ;
  https://dignitas.gg/articles/the-5-different-ways-to-throw-a-grenade ;
  https://morevfxacademy.com/counter-strike-2-smoke-in-unreal-engine-5/ ;
  https://github.com/GarrettGunnell/CS2-Smoke-Grenades ;
  https://totalcsgo.com/commands/svgravity ;
  https://raw.githubusercontent.com/ValveSoftware/source-sdk-2013/master/src/game/shared/basegrenade_shared.cpp
  (all retrieved 2026-12-05).

- **awpy's CS2 nav parsing (status of a third-party tool)** — awpy lacked
  support for nav format v36 (issue #485, opened 2026-03-04); CLOSED
  2026-10-14 — "V3's native NavMesh parser supports NAV version 36". Not
  an authority for spectra' own reader (internal/navmesh gates v36/navgen
  13 itself), but the cross-reference exists.
  **Source** — https://github.com/pnxenopoulos/awpy/issues/485 (retrieved
  2026-12-05).

- **Inferno (molly/incendiary) fire: cell structure, spread, extinguish — and the per-cell state the DEMO carries** — how CS2 fire grows, what puts it out, and what a replay may truthfully draw. MECHANICS: the fire is a **grid of surface cells (~48 u spacing, ≤ ~16 burning at once, footprint radius ~117–144 u)** that ignites outward from the impact point over ~1.83 s (median to peak), is out by 6–7 s (demo-measured lifetimes: Incendiary 352 t = 5.500 s, Molotov 449/450 t ≈ 7.03 s — see "Smoke ⇄ fire interactions"); per-cell placement comes from a position-hashed PRNG (decompiled, unpublished); detonates only on surfaces ≤ 30° from horizontal (`weapon_molotov_maxdetonateslope`, default byte-verified 30.0), 2 s air fuse. EXTINGUISH: **smoke kills the inferno when > 1/3 of its fire areas are covered** (wiki rule; threshold quoted verbatim from the server's own log string) or the smoke hits the fire's center (scope.gg's read of the CS:GO code — below the threshold "part of the flames would still burn", i.e. covered cells die and the rest keep burning = partial extinguish); flames never deploy inside smoke (a firebomb landing in smoke produces no `inferno_startburn` — 25/1065 dev-library bounces); smokes *above* the fire's height don't count (2025-08-01); **HE does not extinguish** (the code path was commented out, never implemented); bullets: no evidence either way; the C4 blast extinguishes fire + disperses smoke (2026-07-20). The coverage-test *geometry* is not reverse-engineered. **DEMO TRUTH:** game events give only whole-fire granularity (`inferno_startburn`/`inferno_expire`, early expire = extinguished, plus the SOS cues) — but the **`CInferno` entity's networked per-cell state** (`m_fireCount`, `m_firePositions`/`m_fireXDelta/Y/ZDelta`, `m_bFireIsBurning[64]`, `m_fireParentPositions`, `m_nInfernoType`, `m_bWasCreatedInSmoke`) is in the demo's entity stream: demoinfocs v6 exposes it as `common.Inferno.Fires()`/`Fires().Active()` (`common/inferno.go`) and dispatches **`events.InfernoFireOut`** (entity-state-driven; the true flame-out moment, vs `InfernoExpired` = entity destroy ~20 s) — **pinned EQUAL to the generic `inferno_expire` on 88/88 golden fires (delta 0 ticks, `TestGoldenFireOutStamp`): the generic event spectra already consumes as the area end IS the flame-out tick**, so paired fires need no end correction and only unpaired fires benefit from the stamp. So **partial, cell-by-cell extinguish IS renderable from the demo** — correcting the earlier "not observable" wording above, which was scoped to game events — *pending a golden-pool diag confirming the props arrive populated*. Never-sent props default to "not burning" (POV-demo PVS re-entry). `m_nInfernoType` also fixes the burn row's hardcoded `weapon='Incendiary Grenade'` (demoinfocs `infernoStartBurn`/`infernoExpire` hardcode `common.EqIncendiary`). Growth simulation is unnecessary — growth is recorded.
  **Source** — memorin.app/mechanics/molotov-fire (cell grid/radius/timing measured from networked per-cell data; 30° slope + 1/3 threshold transcribed/byte-verified from the server binary, 2026-12-05); counterstrike.fandom.com/wiki/Molotov and /wiki/Incendiary_Grenade (one-third rule; retrieved 2026-12-05); blog.scope.gg/molotov-facts-en (CS:GO code: center-hit or 1/3; HE extinguish commented out; up to 16 flames; 2021-01-30, retrieved 2026-12-05); csgo.info "CS2 Molotov vs Smoke Rules, 2012 to 2026" (2025-08-01 height rule, overlapping-smoke fixes, 2026-07-20 C4; 2026-11-09, retrieved 2026-12-05); cs2opendev.github.io/CS2OpenDev-Docs/schemas/server/CInferno/ (field list; 2026-12-05); demoinfocs-golang v6.0.0-rc.2 module cache `common/inferno.go`, `game_events.go processInfernoFireOut`, `events.InfernoFireOut` docs (read 2026-12-05); sportskeeda molotov-spread (2023-03-23); counter-strike.how/viewtopic.php?t=1644 (2026-10-23, damage cadence — single-source).

- **Smoke volume: the community voxel-flood-fill model (and one external solver's design doc)** — the algorithm CS2 smokes are universally re-implemented with, and its limits. **PROBED AND POPULATED (2026-12-05, golden de_cache): the smoke's voxel shape IS networked in the demo** — `CSmokeGrenadeProjectile.m_VoxelFrameData` (3072-slot array), `m_nVoxelFrameDataSize` (peaks 2,385–2,933 per smoke, 176,380 frames >0) and `m_nVoxelUpdate` (25,107 bumps, ~200 distinct values per smoke life) arrive with **zero absent frames** across all 127 smoke generations — pinned by `internal/extract` `TestGoldenSmokeVoxelNetworked`. So a replay smoke shape can be **render-truth** — pending one open step: the log's cell semantics (10-byte delta entries, index→world map) are NOT yet decoded (see the HE⇄smoke entry) — and the flood-fill model below is the FALLBACK for a demo that lacks the props (POV PVS gaps), not the primary — see the HE⇄smoke dispersal entry for the buffer's use. Community consensus (Acerola's Unity recreation 2023-05-30; Icy-Monster/Roblox-CS2-Smoke 2023-10-02; Roblox devforum threads; r/GraphicsProgramming 2023-03-22; UE5/DX11/80.lv links in the grenade entry): **seed the rest cell → per-step BFS flood to unblocked neighbour cells, clipped by an ellipsoid max radius AND a fill budget/steps-per-cell counter so the flood "runs out of gas"** — wall-aware, wrap-around growth with an eased burst-then-approach bloom; bullet holes carve cells, HE/C4 temporarily disperse. **All constants (voxel size, budget, radius, bloom timing) are unpublished and disagree across reimplementations** (neuralboost finding, grenade entry). The external `NC1107/cs2-smoke-solver` DESIGN.md (Draft, retrieved 2026-12-05) specifies the same core — solid-occupancy grid from *physics* collision (never render geometry), BFS from the rest cell with fill budget + radius bound, settled-state target, ~1 s bloom — plus a **conservative mode** (flood within a deliberately underestimated radius = precision-safe subset) and the admission that constants need in-game calibration; it explicitly scopes OUT fire ("molly extinguish" listed out of scope) and its cited `basegrenade_shared.cpp` cross-confirmation of bounce constants does not hold (see the grenade entry). Verified sources: ValveResourceFormat, awpy #485 (closed 2026-10-14), CounterStrikeSharp (github.com/roflmuffin, 1.4 k stars, 2026-12-05). ADR-006's note: a 16 u voxel grid seals Dust2's ~10 u mid-doors gap — sub-voxel features need exact geometry or acceptance of the approximation.
  **Source** — raw.githubusercontent.com/NC1107/cs2-smoke-solver/refs/heads/master/DESIGN.md (2026-12-05); youtube.com/watch?v=ryB8hT5TMSg (Acerola, 2023-05-30, retrieved 2026-12-05); github.com/Icy-Monster/Roblox-CS2-Smoke + devforum.roblox.com/t/voxelized-smoke/2627924 (2023-10-02, retrieved 2026-12-05); reddit.com/r/GraphicsProgramming/comments/11yxsxf (2023-03-22, retrieved 2026-12-05); plus the CS2.md grenade-entry links (2026-12-05).

- **HE/C4 explosions ⇄ smoke: the dispersal mechanic, its demo signals, and the modeling rule** — what the game does and what a replay may claim. MECHANIC: an HE explosion **locally carves a hole** in a live smoke cloud that **regrows in a couple of seconds** (community-tested: shot holes <1 s, HE "up to three seconds when blown", cs.money 2023-03-24; Valve then **reduced "HE grenade effect times on smoke"** on **2023-06-06**, new value never published; "punches a real hole through … closes it again", ggclan 2026-09-08). Valve 2024-10-28 scoped it precisely: "HE grenade explosions **within** smoke now clear the accumulated smoke screen effect on players **within range of the HE grenade explosion**" (no range given). **No evidence the det→expired lifetime changes** (our 1412-tick modal over 707 pairs, unconditioned on HE proximity — a conditioned histogram is the cheap confirmation). Each HE carves independently; no stacking rule documented (title-level community claims). **Which blasts count:** HE yes; **C4 since the 2026-07-20 patch** ("interacts with smoke grenade clouds and molotov/incendiary fire" — the same blast-radius rule generalized, still no numbers); **decoy explosion NO** (tested), flash/molotov/objects no (cs.money 2023), bullets/shotguns are a separate sub-second mechanic (6/6/2023: "Shotguns now create larger holes in smoke volumes"). **Radius and duration are unpublished everywhere — any number is a model constant needing owner sign-off.** **DEMO TRUTH:** there is **no blow-open game event** (full CS2 event inventory has only `smokegrenade_detonate`/`smokegrenade_expired`; demoinfocs registers only those two) and spectra captures no smoke-disperse SOS cue — but the install has an uncaptured **`SmokeGrenade.Clear` → `sounds/weapons/smokegrenade/smoke_clear.vsnd`** soundevent of unknown trigger (census + correlation vs expire vs HE pending). **Bigger — PROBED AND DECODED (2026-12-05, golden de_cache, `internal/extract` `TestGoldenSmokeVoxelFormat`): the voxel shape IS networked, and `m_VoxelFrameData` is an APPEND-ONLY framed LOG, not a snapshot.** Every snapshot walks exactly to `m_nVoxelFrameDataSize` as `u16 frameIndex (== frame ordinal) | u16 payloadLen | payload`; bytes below the previous size never change and everything at/after `size` is zero, so `m_nVoxelFrameDataSize` is the log length (final **1,842–3,003 B**, median 2,669, against the fixed 3072-slot array; all 127 smoke generations arrive populated with zero absent frames; client-only fields `m_bSmokeVolumeDataReceived` etc. absent by design — pinned by `TestGoldenSmokeVoxelNetworked`). Payloads are three forms: one immutable **seed frame** (frameIndex 0, 688–818 B), **delta frames** `[00][02][u16 count][u8] + count×10-byte entries` (len == 5+10·count holds on every one), and 3-byte **empty frames** (~87 % of frames). ~1.9 % of frames carry a distinct first byte and occur **only in the last ~20 % of a smoke's life** (late/fade phase, semantics open). **`m_nVoxelUpdate` is a fixed 7-tick heartbeat** (24,042 gaps of 7, 937 of 8) — it carries **no event information**, so a "counter bump" is not an observable signal. **HE blow-open: NOT in the buffer — verdict NO.** Of golden's 81 HE detonations, 74 pair to a live same-round smoke and **33 land within 300 u** of one; across all of them there is no update burst (10.31 bumps in `[he−8,he+64]` vs 9.78 in the equal-length pre-window), no size/non-zero drop (0/74), and no carve-scale append (largest 119 B; window growth 106 B vs 137 B predicted by the smoke's own cadence). A carve of ≥ ~15 cells would append ≥150 B and is therefore excluded. **The blow-open stays a MODEL**, anchored in demo truth (`grenadeBlast` rows + smoke det/expire rows); D and R_HE remain unpublished constants needing owner sign-off. This agrees with independent RE (memorin.app, retrieved 2026-12-05) that the hole is a client-side shader effect fed by a 5-entry HE blast trail (200 u core / 240 u feather / 250 u influence / 2 % residual / recovery smoothstep 0.5→5 s ^1.8), not a change to the networked grid. **Cell semantics DECODED (2026-12-05, golden de_cache, `TestGoldenSmokeVoxelFormat` §C):** every frame payload is `[u8 stopSeeding 0/1][u8 sectionFlags ∈ {0,2,3}]`; bit0 → `u8 count` + `count × 8-byte cells [x y z state×5]`, x,y,z ∈ [0,32); bit1 → `u16 count` + `count × 10-byte words [u16 wordIndex <512][u64 rejection mask]`; tail → `u8 extraCount` + `extraCount × 20-byte aux records` (golden: 0 everywhere). The occupancy list is transmitted **once, at frame 0** (127/127 smokes, 40–44 cells, byte-identical for the whole life) and never replaced — **the evolving cloud is NOT in the log**: it carries simulation inputs (seed cells, per-frame rejection-word masks, a stop-seeding flag arriving only in the last 4–15 % of frame life), and the filled volume is the client simulation's output. **Index→world: 32³ grid of 20 u cells centred on the detonation position, world = det + (cell − 15.5)·20 per axis**, pinned by geometry on all 127 smokes (farthest seed 90–147 u ≈ the known ~144 u circle; closest always 14 u; z-span 60–260 u; barycentre ≤4 cells of centre; 95.6 % of cells at/above det height → z-up). The r11 delta-entry read is corrected: entries start at payload[4] (the old "flag byte" was the word index's low byte; the payload's last byte is the always-zero aux count). **memorin.app verdicts (retrieved 2026-12-05): 32³/20 u/networked — CONFIRMED; Morton — REFUTED as stated (networked cells are explicit x,y,z; the 512-word index may be Morton-packed per cs2parser, unverified); HE 200/240/250 u shader trail — UNVERIFIABLE from the demo, consistent with the HE-in-buffer verdict NO; "decoded occupancy reproduces shapes" — UNVERIFIABLE (requires their simulation, not run here).** Independent decoder corroborates: `github.com/osztenkurden/cs2parser` `src/helpers/smokeVoxel.ts` (commit f3e672a, 2026-05-27) parses our golden logs 23,124/23,124 exactly with the same world mapping; its density simulation is experimental and unverified by us. **Reconstruction ESTABLISHED (2026-12-06, `TestGoldenSmokeVoxelReconstruction`, 127/127):** the rejection words are the server's per-cell geometry refusals — one bit per 32³ cell (512×64-bit words), each cell evaluated **once** (43 bits/frame over ~25 of 198 frames; 68 % of the life-union arrives in the first 10 frames — a lazily-evaluated, mostly-up-front envelope; the life-union = the smoke's blocked set). **Index mapping = Morton with X least-significant, bit LSB-first**: `idx = spread5(x) | spread5(y)<<1 | spread5(z)<<2`, `word = idx>>6` — selected from 24 candidates (6 linear orders + 6 Morton permutations × both bit orders) on two independent signals: envelope spatial coherence 0.684 vs 0.360 for every linear order, and **0 of 1,680 seed cells rejected** (every other permutation: 210+; MSB bit order: 214). The cs2parser decoder reads cells as `[z,y,x]` with an X-mirror and center 16 — **contradicted by our golden pins** (bytes 0/1 are the centered horizontal axes, byte 2 is up: 95.6 % of seeds at/above det, barycentre ≤4 cells of centre on bytes 0/1); their coordinate claims were disregarded and no code was ported (GPL-3.0 vs spectra' MIT — read for semantic understanding only). **Reconstruction model (pinned):** seed at frame 0 (seed wins over a rejection mention — 1/127 collision) → one bounded 6-neighbour flood layer per 7-tick heartbeat frame (frame n at det+7n) → growth ≤144 u horizontal radius and vertically inside the seed's own z-envelope (the seed spans the cloud's full height at frame 0, 60–260 u) → halt at stop-seeding (0.86–0.96 of frame life; growth always finishes ~148 frames earlier — inert-but-honoured). Average cloud 747 cells at +64 ticks → 786 final; bloom to ≥90 % of final radius within 64 ticks on 127/127. **Open:** descent (stairs/ledges below the cloud's own bottom — the envelope carries no floor data, and the log cannot distinguish "tested and open" from "never tested", so under-draws); the horizontal byte→world-X sign/mirror is unverified (the tell would be a footprint displaced against map walls — a radar-overlay eyeball); the 5 state bytes per seed cell remain undecoded; the frame clock drifts ≤1 tick per 8 frames (inert tail only). `m_extent` does not network (135-prop census). `SmokeGrenade.Clear` → `smoke_clear.vsnd` (hash 0x8289A36F) census = **0 occurrences** in golden's 25,266 SOS messages — trigger not exercised by this pool, pinned as a negative. Pairing note: `m_vSmokeDetonationPos` reads **0,0,0 while the projectile is in flight** — take the smoke's position from the projectile origin at `SmokeStart`. Model rule for rendering: carve off HE `grenadeBlast` rows (tick + position) + smoke det/expire rows over `[blast, blast+D]` within `R_HE`, regrow after (proposal: D≈2 s, R_HE=144 u reusing `renderer.js`'s constant — **owner sign-off required**).
  **Source** — steamanalyst.com/updates/counter-strike-2-update-2023-06-06 (Valve 6/6/2023 verbatim); neuralboost.gg/blog/counter-strike-2-smoke-grenades-how-smokes-work (Valve 10/28/2024 + 7/20/2026 quotes; 2026-10-02, upd. 2026-11-02); cs.money/blog/games/mythbusting-cs-2-smokes/ (≤3 s HE / <1 s shots, decoy-no-effect; 2023-03-24); ggclan.com/news/how-smokes-work-in-cs2-volumetric-utility-guide (hole+refill; 2026-09-08); csguess.com/blog/cs2-bomb-damage-rework-explained + insider-gaming.com/cs2-update-bomb-smoke-interaction (C4 blast-radius dispersal); counterstrike.fandom.com/wiki/Smoke_Grenade (via search snippets — direct fetch 403); cs2opendev.github.io/CS2OpenDev-Docs/game-events/ and /schemas/{server,client}/…SmokeGrenadeProjectile (event inventory + voxel fields; build 27045800 · 2026-11-30); local probe `go run ./cmd/cs2find events smoke|disperse|clear` (21,220 soundevent names); demoinfocs-golang v6.0.0-rc.2 module cache `game_events.go:275-276`; spectra `internal/extract/handlers.go:326,339`, `agg.go:1180`, `sound_diag_test.go:396-442`; memorin.app/mechanics/smoke-voxels (32³/Morton grid + HE-shader-constants lead — unverified from our bytes; page dated 2026-07-14, retrieved 2026-12-05); github.com/osztenkurden/cs2parser commit f3e672a — src/helpers/smokeVoxel.ts (independent journal decoder + experimental density sim; 2026-05-27, retrieved 2026-12-05); all 2026-12-05.

- **Nuke Mini's roof: a connectivity gap SHIPPED NAV AND THE OWN MESH BOTH SHARE (2026-12-06 click diagnosis)** — the owner clicked Mini in the meshlab lab (probe cell (42,−104), world (673,−1654); the app's own `map_zones` place volume puts **Mini at (669,−1663), 10 u away**) expecting a zone; neither substrate produces one. GROUND TRUTH: three nav surfaces stack at the click — −412 (Upper, reachable), **−236 (Upper, the roof — UNREACHABLE)**, −636 (Lower, reachable); the intended −412/−236 pair is same-band, so the stage-4 band rule is NOT involved. ATTRIBUTION (instrumented per stage): rasterization fine (all three surfaces present, `occ=true`); **reach is the drop** — Mini's roof is a **22-area island (x 480..872, y −1792..−1555, z ≈−236) plus gateway 1881 (z −170) whose ONLY contact with the rest of the mesh is a single one-way edge 1723→1722 (a drop OUT, −236→−364) — there is no ingress at all; stage 4 fine (force-marking the roof reachable makes exactly hand box [2] appear: x 656, y −1728, 48×176, ref −323.5). **Nav edge semantics measured (de_nuke): 7,344 mutual + 332 one-way edges, and all 332 one-way are stored DOWNWARD (0 up, 0 flat)** — asymmetry = jump-down, so directed traversal-as-stored matches game semantics (file-only BFS misses 509 areas; with ladders 201, of which 193 are drop-only-but-undirectedly-connected). The in-game ingress onto Mini's roof is something neither substrate models (prop/boost/unmodeled climb; no ladder material within 150 u). Forced-undirected reach WOULD emit the hand-shaped box but admits all 193 drop-only areas map-wide (false-positive risk). **Also corrected here:** last night's nav-adopt "mini FIXED, 17 boxes" was measured at the ladder-4 roof (x 1232..1264, y −544..−528 — hand box [3] territory, ~1,100 u from Mini, nearest place Observation) — two different locations; the label was wrong, the boxes were real (13 in navzones at that window). Eval numbers unchanged: nuke samples geometric 21/50, nav 6/50.
  **REPAIR (owner ruling applied, 2026-12-06):** shipped nav IS the substrate and our own post-processing finds the drop-only islands — `Params.IslandAdmit` (`internal/elevzone/navpath.go`): after the directed area-graph BFS, a second pass floods the UNDIRECTED closure of the same graph (stored connections read both ways ∪ ladder links) seeded from every directed-reachable area; what it newly reaches is admitted as reachable WITH ISLAND PROVENANCE (`NavDiag.island_areas/island_surfaces`, the layers report's counts + per-surface `island` flag, `SurfaceInfo.island` + the admitting drop edge's two nav area ids, and its own `NodeState` so the cell layer colors it — an island wins the cell, else a directed-reachable floor stacked under an island roof would hide it). Stage 4 is untouched machinery and a zone shape never carries the flag; seed-less components (8 on nuke) stay unreachable — no edge ties them to a seed. Default OFF (production and every pre-existing pin byte-identical); `cs2find navzones --no-islands` is the characterization baseline and reproduces the pre-repair output — `zones_de_nuke.json` byte-identical, and layers/svg/eval differ ONLY by the new zero-valued provenance columns/counts and the SVG's extra legend line (verified field-by-field, 34,045 surface rows unchanged); `navzones` and the meshlab lab default it ON. The lab gained a substrate control (shipped nav vs own mesh), the island checkbox as a live A/B (part of the reach cache key), an island color + legend entry, probe provenance with the drop edge, and island counts in the stats bar; `RerunReach` now refuses a nav-backed analysis (the geometric BFS over an area-polygon lattice answers a different question).

  **EVAL (`cs2find navzones`, gap 65, tables composed with the pre-repair run):** de_nuke admits **193 island areas / 1,606 surfaces with exactly 8 seed-less areas left out** — the diagnosis's numbers to the digit. Islands admitted map-wide: cache 106, mirage 123, dust2 56, vertigo 46, overpass 43, ancient 32, inferno 31, anubis 20 (train falls back to geometry — its `spawn-t` seed sits outside the nav union). Aggregate symmetric difference over the referenced maps: geometry (zones8) **6.0712** → nav no-repair **0.7135** → nav + islands **0.6812** (FN 2,054,750 → 1,912,526 u²; FP 16,026 → 64,778 u² — the hand reference is admittedly incomplete, so FP growth is *unjudged* area, not measured error). Per map: nuke 0.6542→0.6328 (343→403 boxes), cache 0.8447→0.7530 (37→158), inferno 0.8693→0.8225 (9→15); anubis/dust2/mirage unchanged (islands admitted, no new ambiguity). **Mini's roof box now emits exactly as predicted** — x 656, y −1728, 48×176, ref −323.5, z[−420,−227), absent with admission OFF and present ON, 100 % inside hand region [2]. Nuke's changed box keys audit: 120 added (95 fully hand-covered, 4 partial, **21 with no hand overlap — 45,312 u², all in one NE cluster at x 1312..1472, y −2080..−1776: unjudged, flagged rather than defended**) and 60 removed, every one a re-partition still ≥99 % covered by the new set (zero coverage lost). **The sample target (6/50 → ~21/50) was NOT met — nuke samples stay 6/50, and the measured reason is that no miss is a reach miss:** of the 44 misses, 37 sit on cells with exactly ONE nav surface (stage 4 finds no cluster pair there → no box), 5 land in nav-union rasterization holes (e.g. (974.97, −280.06)), 2 sit in an ambiguous cell no emitted box covers — all already-reachable, so island admission cannot move this number; the nav-vs-geometry sample gap is raster/cluster structure, not connectivity. Determinism: two full `navzones --all` runs produced 40/40 byte-identical files (eval_summary equal except `generated_at`).
  **Source — diagnosis:** r13 scratch probes over `/tmp/opencode/nav/de_nuke.nav` + `layers_de_nuke.json` + the meshlab `GET /probe` (2026-12-06, deliberately uncommitted — non-hermetic); app `map_zones` place volumes (read-only DB); hand boxes `src/frontend/public/maps/de_nuke/meta.json` (layout pinned by `nuke-elevation.test.js`). **Source — repair + eval:** island-admission and meshlab-substrate commits of that date (`elevzone` nav post-pass, `navmesh` direct field stores, `mappack` lab substrate); tables from `cs2find navzones` runs over the local install — pre-repair `/tmp/opencode/navzones` vs repaired `/tmp/opencode/navisland/on_all` (deliberately uncommitted, Valve-derived).

- **Nuke's rafter arms: the drop is PAIRING, not reach (2026-12-06, stage-attributed).** The owner's miss — "nav-based elevation boxes are currently missing the north and west rafters on the top level" — the hand rafter boxes [4..6] (ref −260 ±124, Upper band) measured 15.5 % / 0 % / 2 % covered. Attribution, in order: (1) **rasterization fine** — the rafter areas at **z −124** exist under all three arms (north x 299..978 y −340..−283, west x 291..327 y −957..−367, east x 957..1037 y −951..−283) and every cell centre inside them yields a surface; (2) **reach fine** — 0 unreachable and 0 island-only surfaces in all three hand footprints, so neither the 8 seed-less areas nor the one-way edges are involved: the rafters are DIRECTLY reachable, island admission was never the missing piece here; (3) **the drop is stage-4 pairing** — a 16 u cell never holds both the rafter and its same-band partner. West: the rafter column (x 291..327) and the Upper-floor column (x 323..470) are edge-adjacent but share no cell centre, and the rafter cells have *nothing* beneath them. North/East: the rafter cells do stack surfaces, but only **cross-band** Lower ones (−636 catwalk, −764 floor), which the owner's band ruling correctly excludes (different panel). **Fix:** `Stage4Opts.PairRadius` (default 0 — geometric `Analyze`, the fallback byte-identity and every pre-existing pin unchanged) widens a cell's surface set to its 8-neighbourhood, so two footprints that touch across a cell boundary form the pair they can never form per cell; `cs2find navzones` runs it at 1 (`--pair 0` = the per-cell baseline, `--pair n` sets it). de_nuke gap 65: 403 → 942 boxes, sym/ref **0.6328 → 0.4791** (FN 989,122 → 652,910), exact-union hand coverage [4] 15.5 % → 43.3 %, [5] 0 % → 37.7 %, [6] 2.0 % → 43.4 %, and the nuke setpos replay **6/50 → 18/50** (the first three new hits are the east/west rafter samples). The rule is pairing-only: nothing about the rafters is seeded, admitted or hand-fed.
- **Zone clustering (stage 4c) — `elevzone/cluster.go` (2026-12-06, owner: "way too many generated zones… some kind of clustering-style algorithm").** A nav-path post-step after stage 4, opt-in per tool (`cs2find navzones` default ON, `--no-cluster` off; the geometric `Analyze` never calls it, and meshlab keeps the raw stage-4 list). **Rule — one global parameter, no map-specifics:** two boxes LINK when the distance between their **centres** is ≤ `ClusterRadius` (= `2·CellSize`, derived from the lattice alone) **and** they are in the **same level band** (`bandIndexFor` over the pack's layers — a Lower zone never merges into an Upper one); linkage is single-linkage union-find over ascending index pairs. Centre distance, not edge distance: stage 4 tiles cells, so neighbours always touch and edge distance would chain the map at radius 0. **Output:** one axis-aligned region per group — bounding rectangle, `z_min/z_max` = the union of the members' scopes, `reference_z = (z_min+z_max)/2`, `above = below = (z_max−z_min)/2 − Headroom` (the region semantics' own formulas). A group of one passes through VERBATIM. Because the members' union is a subset of the bounding rectangle, **clustering only ever adds XY area: FN is monotonically non-increasing — coverage can never regress** (pinned in `cluster_test.go`). Determinism: index-ordered union-find, groups emitted in ascending minimum-member order, then `sortRegions`' total order — two runs are byte-identical. **The Mini roof zone survives whole** (`TestNavZonesClusteringKeepsTheMiniRoofZoneWhole`, install-gated): exactly one region sits at the roof anchor (nav cell (42,−104)), with the same footprint and reference as the unclustered run, still inside hand region [2], and its scope + thresholds still resolve the roof at z −236 as *above*; a cluster that absorbed or split it fails the pin. Radius sweep on de_nuke (pairing on): 32 → 221 boxes sym 0.4479 (default), 48 → 105 / 0.4131 (Mini absorbed), 65 → 61 / 0.3485 (Mini absorbed), 96 → 28 / 0.4433 — larger radii merge harder but swallow the Mini box, which is why the default sits at two lattice cells.

- **Combined eval (`cs2find navzones --all`, islands + pairing + clustering, gap 65) vs the island baseline `/tmp/opencode/navisland/on_all`:** aggregate over the six referenced maps sym/ref **0.6812 → 0.5403** (gap 18: 0.6804 → 0.5634), **FN 1,912,526 → 1,340,426 (−572,100 — no map's FN grew)**, FP 64,778 → 227,654 (unjudged, as always), total boxes 905 → 483. Per map: nuke 403 → 221 (0.6328 → 0.4479), cache 158 → 38 (0.7530 → 0.6506), dust2 48 → 26 (0.4924 → 0.3950), inferno 15 → 15 (0.8225 → 0.6861), anubis 2 → 13 (0.5561 → 0.4784), mirage 18 → 33 (0.8179 → 0.8170) — anubis/mirage gain boxes (pairing adds cells there faster than radius-32 clusters them) while their sym still improves. Determinism: two full `--all` runs → 41 files, byte-identical except `eval_summary.json`'s `generated_at`.

- **Radar PNG alpha: the playable/non-playable boundary (and section-radar footprints)** — (historic: Spectra no longer reads radar pictures, so this measurement is the record of the retired radar cull, not a live input) what a map pack's radar alpha channel marks, measured for the zone-march mask (`cs2find marchzones`). The histogram over every pixel is bimodal: a mass at alpha < 8 (non-playable: the void outside the map, background) and a mass at alpha 250–255 (playable paint), with only ~1–4 % anti-aliased edge in between (six maps sampled: transparent 52–84 %, opaque 15–47 % of pixels). **CULL WHERE TRANSPARENT, KEEP WHERE OPAQUE** — bomb-site centres sample 255 (an inferno site-centre sample sits at 152, so a threshold of 128 keeps semi-transparent playable paint while culling the faint haze over void — nuke's image corners sample 18–30, not 0). The opposite reading (opaque = non-playable) is refuted by the same samples. Sectioned maps: nuke ships `radar_lower.png` beside `radar.png`, `layers[]` maps each file to a z band (Upper [−495, 10000), Lower [−10000, −495) from the overview's `verticalsections` AltitudeMin/Max) sharing one transform (verified: both radars same pos/scale). Footprints: the Lower radar's painted footprint is a strict subset of the primary's — 98.0 % of its painted pixels lie inside the primary radar's painted set (IoU 0.27, because Upper paints far more area) — so the PRIMARY radar's alpha is a safe XY playable bound for both sections on nuke; using one mask per map does not cull lower-floor playable XY. Pack rasters are written at 2× the logical radar dimensions (`radar.width` 1024, PNG 2048) — sample through px = (x−pos_x)/scale × pngWidth/logicalWidth.
  **Source** — measured from the locally extracted packs in `$XDG_DATA_HOME/spectra/maps/<map>/radar.png` (identical bytes to the durable zone-review copies) with the bundled metas' transforms; site-centre alpha, corner alpha and histograms over de_nuke/de_dust2/de_inferno/de_anubis/de_cache/de_mirage, plus de_nuke radar vs radar_lower footprint containment (2026-12-06).
- **Radar overview `rotate` and painted edges (floor-map cull, measured 2026-12-08)** — what the overview `rotate` key holds in the installed overviews, and where a radar's painted (alpha != 0) pixels reach its image edge, for the radar-keeper cull of the floor map (`mappack/floorkeep.go`). `rotate` is `1` on de_dust2 and cs_italy, `0` on de_ancient, de_mirage and de_overpass, and absent on the rest; no installed overview says 270, so the "inferno 270°" note above does not match the install (de_inferno has no `rotate` key). The app ignores the key: the pack keeps only pos_x, pos_y and scale (`packXform`), and `makeTransform` in `mapxform.js` maps every radar with the unrotated formula. Under that formula de_dust2's golden-demo stands sit on painted pixels 105790 times and on clear pixels 4 times, so the unrotated mapping holds there. Every decoded source radar is 1024×1024. Painted pixels reach the image edge on cs_italy (top 60 px, bottom 24 px), de_cbble (bottom 39 px), de_overpass (bottom 12 px) and de_nuke (both layers: the whole left, right and bottom columns/rows, plus 2 and 14 px at the top; the nonzero corner alpha noted above). The other radars have no painted pixel on any edge. Culling beyond the image edge is an owner ruling for performance; the counts of standable spots it removes are in the floor-cull measurement, not here.
  **Replaced 2026-12-27:** the floor map is no longer culled by radar pixels but bounded by the overview's own square (`pos_x`, `pos_y`, 1024 x `scale`; `loadFloorBound`). Same confirmed spots and byte-equal elevation documents for the recorded matches of 7 maps (7.3 million positions). The rule below is the record of the old cull.
  **Outside pixels (the cull rule, 2026-12-08).** A pixel is outside when its alpha is exactly 0 in every radar layer and the flood from the image border reaches it through such pixels in four directions only (a diagonal-only gap does not leak). Pixels beyond the image count as outside. Enclosed clear pixels are kept, and hidden text or a letter in a corner does not hem the fill in. Layers are merged pixel for pixel; layers of different sizes get no keeper. Corners: TL, TR, BL and BR are clear on all 13 installed radars except de_nuke, where all four are painted (both layers). Seeding the flood from the four corners only would leave the outside set unchanged on 9 maps, smaller by one pixel on de_overpass and by 9394 on de_cbble, and empty on de_nuke (0 outside pixels against 878876 from border seeding), so border seeding is used. The Mirage underpass at world (-1032, -280) is clear and enclosed (radar pixel (439, 398) is not reachable from the border), so the flood keeps it.
  **Source** — measured from the installed `pak01_dir.vpk` overviews and radar textures (`cs2find overview`, the floor-cull keeper), and the golden demos in `golden/`, 2026-12-08.
- **Grenade purchase / carry limits (per player, per round)** — how many
  grenades one player may hold, used as the max-quantity caps in the
  Settings loadout editor. In Competitive, Premier and Wingman a player
  carries at most **4 grenades total**, of which at most **2 are
  flashbangs** and **at most 1 of every other kind** (smoke, HE, molotov
  or incendiary, decoy) — the buy menu refuses a second of any of them,
  and a full 4-grenade inventory blocks a further purchase even after a
  throw (the 2023-09-23 change made the 4 total a per-round purchase cap
  as well as a carry cap). Casual differs (3 total, 1 flashbang) and is
  not the mode spectra' demos come from. The limits are game-mode cvars:
  `ammo_grenade_limit_total` (4) and `ammo_grenade_limit_flashbang` (2).
  Non-grenade gear has no stacking: one of each weapon, one armor set,
  one defuse kit.
  **Source** — caseway.net CS2 grenade guide (carry limits + the two
  cvars), counterstrike.fandom.com/wiki/Flashbang (2 flashes, the
  4-grenade absolute maximum), csguess.com CS2 grenade purchase-limit
  explainer (the 2023-09-23 four-per-round purchase rule), csdb.gg
  grenade guide (per-type carry limits) and cs2tricks.com grenade guide
  (four across three slots); all retrieved 2026-12-06.
- **HE carve model constants RATIFIED, and ONE canonical smoke reconstruction (owner, 2026-12-06)** — the "owner sign-off required" open in the HE⇄smoke entry above is now granted: **D = 128 ticks, R_HE = 144 u, HE `grenadeBlast` rows only** (no C4/flash/decoy carve in the model; shot-hole carve not modeled). These remain MODEL constants — Valve still publishes no radius or duration (see above) — but they are the ratified spectra model. **Single-source rule:** the reconstruction lives once in `internal/smokevox` (decode `m_VoxelFrameData` → per-heartbeat flood growth → HE carve over `[blast, blast+128]` within 144 u; a carved cell reads CLEAR) and every consumer reads it: the replay draws the sidecar `cells` stream (`replay/smokevoxels.js`), and encounter-window detection gates on the SAME clouds (`extract.smokeGate` → `encounter.SmokedAt`, the 144 u sphere only as the no-journal fallback), so a sightline through a blown-open hole qualifies. A Go↔JS cross-pin (`internal/smokevox/testdata/crosspin.json`, asserted by `TestCrossPinGoReconstruction` and `smokevoxels.test.js`) keeps the two readers byte-identical. Golden pins: reconstruction 127/127 smokes; flag sphere-vs-cells delta 986,952 samples / 118 volumes joined / 81 HE blasts (`TestGoldenSmokedFlagSphereVsCells`); detection-gate characterization (`TestGoldenDetectionGateCharacterization`) windows 248 → 453, samples 986,952 → 790,477, 180 stored metric values moved — every shift sourced from detection, never from metric SQL (no metric mentions smoke).
  **Source** — owner ruling 2026-12-06; repo pins `src/internal/smokevox/`, `src/internal/extract/windows.go` (gate), `src/internal/encounter/smoke.go` (`SmokedAt`), `src/internal/sidecar/smokevoxels.go` (wire `cells`); no new external source — the underlying constants stay unpublished (HE⇄smoke entry above, its sources retrieved 2026-12-05).

- **Island-cull jump bounds: crouch-jump height 65 u, jump range 250 u
  horizontal (2026-12-06)** — Question: which GLOBAL constants may the
  zone-march island cull's jump edges cite (the owner's no-magic-numbers,
  no-per-map-config rule)? Answer: the two already-ratified
  `internal/elevzone` constants, no new numbers. **JumpRise = 65 u** is
  the stationary vertical crouch-jump max (owner ruling 2026-12-05 — "the
  max height is for a stationary vertical crouch jump"; awpy/cs2-nav
  `CROUCH_JUMP_HEIGHT` 66.02 corroborates), with `NormalJumpRise = 56 u`
  for any horizontal travel; **JumpDist = 250 u** is the long-jump
  horizontal bound (owner-given), and community measurement agrees a
  normal long jump covers 250–260 u (practical absolute limit ≈ 250 u).
  The cull's edge test is the canonical coupled envelope
  `jumpEnvValue` — (d/250)² + (rise/bound)² ≤ 1 — never the (250, 65)
  rectangle (the owner's own ruling on that pair: it must fail).
  **Crouch-jump vs the stage-2 crouch probe [z+18, z+54]:** those are the
  step band (sv_stepsize 18) and the crouched-hull clearance (54) —
  standing clearance, NOT jump height; the island cull compares LEVEL
  rises against 65 and never reads hull clearance.
  **Source** — owner rulings 2026-12-05 (recorded in the "Jump height:
  56 moving vs 65 stationary crouch" entry above);
  https://docs.rs/cs2-nav/latest/src/cs2_nav/constants.rs.html
  (CROUCH_JUMP_HEIGHT 66.02, retrieved 2026-12-04);
  https://steamcommunity.com/sharedfiles/filedetails/?id=3591379257
  ("A normal Long jump is 250–260 units", retrieved 2026-12-06);
  https://www.youtube.com/watch?v=xqvXCOGTSOQ (long-jump distances,
  "the absolute limit is around 250 units", retrieved 2026-12-06).

- **Ladder census vs the ladder DECLARATION (2026-12-07, island-cull
  roots follow-up)** — Question: the sidecar census reports ladder-NAMED
  materials on 9/10 maps, yet climbable spans derive on only 3
  (nuke/overpass/vertigo) — is the span derivation broken or the census
  over-claiming? Probe (scratch test over the ten `.render.mats` tables
  with the chained map-VPK → pak01 declaration reader, deleted after the
  run): every ladder-named material RESOLVES — the split is in the
  declaration itself. de_nuke `metal_ladder_001{,b}` and de_overpass
  `construction/ladder/ladder_stand_1` declare
  `PhysicsSurfaceProperties: ladder` (spans derive; overpass's spans top
  out at z≈399.5 — no ladder geometry reaches its z≈1700 shell). The
  rest: dust2/anubis/inferno `dust_kasbah_ladder` declares **wood**,
  inferno `models/generic/ladder_01` declares none, mirage
  `ladderaluminium` declares none and `ladderwood` **woodladder**,
  de_train `train_ladder_old_wood_01` **woodladder**; de_ancient has
  none. So the census is name-level and the derivation is
  declaration-correct: only `ladder` counts, `woodladder` is a DISTINCT
  surface property that this code does not treat as climbable, and
  whether CS2 climbs `woodladder` is an OPEN question (nothing in this
  repo answers it — do not assume). Resolving declarations through the
  map VPK as well as pak01 (the reader's documented chain) changes no
  span count on the ten maps today but is required for a map-local
  ladder material to be seen at all.
  **Source** — local probe of the ten-map `.render.mats` sidecars and
  both VPKs' material declarations (2026-12-07).

- **Team purchase restrictions (which side may BUY which item)** — the
  side-exclusive buy-menu items, used as the loadout editor's picker
  filter. `scripts/weapons.vdata_c` does **NOT** carry them: a full key
  dump of `weapon_ak47` / `item_defuser` (and the filtered scan of every
  loadout-able entry) shows `m_nPrice`, `m_GearSlot`, `m_WeaponType`,
  `taxonomy` … and no team/allowed-purchaser field, so the restriction
  is a cited constant set in `frontend/src/lib/loadoutdefs.js`, not
  extracted data. **T-only:** Glock-18, Tec-9, Galil AR, AK-47, SG 553,
  G3SG1, MAC-10, Sawed-Off, Molotov. **CT-only:** P2000, USP-S,
  Five-SeveN, FAMAS, M4A4, M4A1 (the M4A1-S), AUG, SCAR-20, MP9,
  MAG-7, Incendiary Grenade, Defuse Kit. **Both sides:** every other
  catalog item — AWP, SSG 08, MP7, MP5-SD, PP-Bizon, UMP-45, P90, Nova,
  XM1014, M249, Negev, P250, Desert Eagle, Dual Berettas, CZ75 Auto,
  R8 Revolver, **Zeus x27**, Kevlar Vest, Kevlar + Helmet, and the
  flashbang / HE / smoke / decoy grenades. (A picked-up weapon may be
  used by either side; only PURCHASE is restricted.) Note the loadout
  slots are a separate layer (M4A4 vs M4A1-S, USP-S vs P2000 …) —
  spectra' catalog lists every purchasable item, so the picker filter
  is the side restriction only.
  **Source** — counterstrike.fandom.com/wiki/Buy_menu (T/CT weapon
  columns, retrieved 2026-12-07); cs2.gs/weapons (per-weapon Team
  column, retrieved 2026-12-07); pickorban.com/games/cs2/weapons (side
  column, read from the game files via SteamDatabase
  GameTracking-CS2, checked 2026-11-09); csdb.gg/weapons ("Loadouts:
  CT vs T Access", retrieved 2026-12-07); local probe of
  `scripts/weapons.vdata_c` KV3 keys (no team field, 2026-12-07).
- **Native radar PNG recipe + upscale baseline** — (historic: the shipped pack no longer writes or upscales a radar picture; the map is drawn as tiles) `cs2find get
  panorama/images/overheadmaps/<map>_radar_psd.vtex_c` decodes a map's
  radar at its native 1024×1024 RGBA (never upscaled; the vtex has one
  mip and no larger source — confirmed again on dust2/mirage/nuke/anubis,
  2026-12-07), which is the right read-only input for any
  radar-resolution work. For reference, spectra' shipped extraction
  path (`radarUpscale` = Lanczos-3 ×2 + unsharp in
  `internal/mappack/extract.go`) costs ≈258 ms median per 1024² image on
  this 16-core box (2026-12-07, timed via the research harness) — the
  yardstick any AI-upscale alternative is measured against.
  **Source** — local `cs2find get` decodes + in-package timing harness
  (2026-12-07).

- **Smoke reach: travel budget vs straight-line radius (model rule, not a
  game constant)** — how far a smoke spreads round walls in the replay.
  This is an OWNER RULING (2026-12-07) about the reconstruction model, NOT a
  measured Valve constant: the 144 u reach is spent on travel. A cell fills
  only if its horizontal distance from the detonation plus its detour
  (geodesic cost around blocked cells, minus the open-space cost) is ≤ 144 u.
  An open smoke has zero detour, so it keeps the plain 144 u disc.
  **Source** — owner ruling in the smoke-growth work, 2026-12-07; implemented
  in `internal/smokevox/smokevox.go` (travelEligible) and mirrored in
  `frontend/src/lib/replay/smokevoxels.js`.

- **Smoke rejection masks vs the growing front (measurement)** — can the
  per-frame rejection masks calibrate smoke growth speed? No: the masks do
  not track the growing front. The reconstruction unions every frame's
  rejection words over the smoke's life (a cell refused at any time stays
  blocked), so the masks cannot say when the front reached a cell and
  cannot calibrate speed. **Source** — measured 2026-12-07 with the
  opt-in diagnostic `TestSmokeGrowthEvidence`
  (`src/internal/extract/smokegrowth_diag_test.go`, commit c48a1a51 on
  branch `work/smoke-growth`), which dumps per-frame rejection cells and
  our model's births per smoke from a demo.

- **Active-duty map pool (2026-12-07)** — which maps are in the
  Competitive Active Duty pool, and how the install says so. Install
  signal (local probe via `cs2find text gamemodes.txt`, 2026-12-07): the
  `templates#include` → `competitive` block lists the Competitive queue's
  map groups by key (`mg_de_dust2` … `mg_cs_italy`), and each
  `mapgroups` entry has a `grouptype`. Groups with `grouptype "active"`
  that the competitive template names are dust2, inferno, mirage, nuke,
  ancient, anubis, cache. `mg_de_train`, `mg_de_overpass`,
  `mg_de_vertigo` are `"reserves"`. The stale `mg_active` group
  (inferno, train, mirage, nuke, dust2, overpass, vertigo) is not in the
  template and is ignored. Web: the seven current pool maps are ancient,
  anubis, cache, dust2, inferno, mirage, nuke; Anubis replaced Train in
  Premier Season 4 (21 January 2026), and Cache replaced Overpass on 8
  July 2026 at the start of Premier Season 5 (the page quotes Valve's
  announcement). **Source** — https://turbosmurfs.gg/article/cs2-map-pool
  (fetched 2026-12-07). Single web source for the July change; the
  install's grouptypes agree with it.
- **Competitive template map groups (2026-12-08)** — which map groups does
  the Competitive queue list, and what kind is each? Install signal: the
  `competitive` template in `gamemodes.txt` names 13 map groups (de_cbble,
  de_inferno, de_mirage, de_dust2, de_anubis, de_nuke, de_cache, de_vertigo,
  de_ancient, de_train, de_overpass, cs_office, cs_italy). Their `grouptype`:
  `active` for the seven Active Duty maps; `reserves` for de_cbble,
  de_overpass, de_train and de_vertigo; `hostage` for cs_office and cs_italy
  (the hostage maps have no bombsites). Spectra reads this at run time
  (`mappack.ProbeMaps`, `parseCompetitiveGroups`), so no map list is kept in
  the code. Each map's VPK (`maps/<map>.vpk`) and overview
  (`resource/overviews/<map>.txt`) are present in the install for all 13.
  **Source** — local read of the install's `gamemodes.txt` and per-map files
  through the mappack probe (`TestRealInstallProbe`, 2026-12-08). The variant
  overviews the owner's research found in pak01 (for example
  `de_overpass_2v2`) are not named by the template, so the probe does not
  offer them.
- **Classic mesh draw calls name their buffers (2026-12-08)** — which vertex
  and index buffer does a draw call read? A classic (`vbib_block`) mesh holds a
  list of vertex buffers and a list of index buffers in its VBIB block; each
  draw call's `m_vertexBuffers[].m_hBuffer` and `m_indexBuffer.m_hBuffer` are
  positions in those lists, not always 0. cs_italy's world meshes use vertex
  buffer 1 and index buffer 1, so the old reader that accepted only 0/0 failed
  its 20 world models. The reader now reads each pair of buffers a mesh's draw
  calls use, with the draw's base vertex added to its indices and every index
  checked against its own vertex buffer. Meshes that use only 0/0 produce the
  same output as before (dust2 and nuke packs, radar, render, floors and doors
  hash-equal before and after). **Source** — the install's cs_italy `.vmdl`
  draw-call records read through the mappack reader (2026-12-08, the
  `draw call uses buffer 1/1` error), and the synthetic two-buffer test
  `TestClassicMeshTwoVertexAndIndexBuffers`. Not checked: the handle-as-list-
  position reading against an external reference, and the placed cs_italy
  geometry by eye; the extraction now completes with no reported errors.
- **Weapon names on fire and grenade-throw events** — which demo event
  names are firearms? The parser fires its shot event for a grenade throw
  and for a knife swing too, so a fired name is not always a gun. Every
  knife model maps to one equipment type whose name is `Knife`
  (`eqElementToName[EqKnife]`), and a thrown grenade's name is its
  utility name (`HE Grenade`, `Molotov`, `Incendiary Grenade`, …). **Answer**
  — in the golden demo's weapon-fire rows, the names beside the firearms are
  the six utility grenades and `Knife`. **Source** — demoinfocs-golang v6
  (`pkg/demoinfocs/common/equipment.go`, `knife.go`, v6.0.0-rc.2), read
  2026-12-07; the golden observation is from a parse on 2026-12-07 (the
  `TestGoldenContentNotices` run).

- **Bomb-countdown song (`Music.BombTenSecCount`, the ~10 s music before the
  blast)** — the file behind the default music kit's countdown. **Answer** —
  `sounds/music/valve_cs2_01/bombtenseccount.vsnd_c` (the CS2 default kit's
  `valve_cs2_01` set; replays carry no music-kit choice). Decoded it is a
  **12.0 s** MP3, 44.1 kHz stereo. spectra queues it to end on the blast
  tick (the `bomb ten seconds` manifest group, sfx.js `bombSongWindow`, sized
  from the buffer's duration). The end-on-blast timing is the owner's ruling,
  not a documented game value.
  **Source** — local `cs2find sound` extraction of pak01_dir.vpk plus
  `ffprobe` (2026-12-09). The soundevent name `Music.BombTenSecCount` came
  from the session's research pass and was not re-verified. No web source was
  checked.

- **Captain assignments in a demo (does a CS2 demo record each team's
  captain?)** — **Answer** — No. Neither the demo data nor the parser surface
  carries a captain: demoinfocs-golang v6 (v6.0.0-rc.2) contains zero
  `captain` occurrences anywhere in the module, and its `common.Player`,
  `common.PlayerInfo` and `common.TeamState` (team id, score, clan name,
  country flag) expose no captain flag or entity property; CS2 has no
  in-game captain concept to record. Spectra therefore derives each team's
  representative itself at ingest (`team_captains`, `store.synthCaptains`),
  keeping the seam where a parser-exposed assignment would enter without a
  schema change.
  **Source** — local grep of the demoinfocs-golang v6.0.0-rc.2 module cache
  (0 matches, 2026-12-12) +
  https://pkg.go.dev/github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/common#Player
  (2026-12-12).

- **Crouched player hull height (54 units)** — **Answer** — a crouched
  player's collision hull is **54 units** tall (standing hull 72, width and
  depth 32). So a crouched player needs 54 units of vertical clearance, and
  two floor heights less than 54 apart cannot hold a player between them —
  the basis of the floor map's clearance probe (`floors.CrouchHeight`) and
  the replay's elevation level split (`LEVEL_GAP`, the same value the zone
  editor's floor gap uses). In code the value is registered once as the
  threshold `CROUCH_HEIGHT` (`thresholds.CrouchHeight`).
  **Source** —
  https://docs.rs/cs2-nav/latest/src/cs2_nav/constants.rs.html
  (`PLAYER_CROUCH_HEIGHT: f64 = 54.0`, beside `PLAYER_HEIGHT: 72.0` and
  `PLAYER_WIDTH: 32.0`, the file citing Valve's CS:GO Mapper's Reference;
  retrieved 2026-12-14); Valve Developer Community, *Counter-Strike: Global
  Offensive Mapper's Reference* (player dimensions: 72 standing, 54
  crouched, 32 wide), as quoted at
  https://www.worldofleveldesign.com/categories/csgo-tutorials/csgo-sdk-beginner-03-scale-dimension-proportion.php
  (2013-02-05, retrieved 2026-12-14).

- **Planted C4 ending sounds (the whine and the warning beeps before the
  blast)** — the game client plays two sounds in the last seconds of the
  fuse that demos do not carry. The soundevents are
  `C4.ExplodeTriggerTrip` → `sounds/items/nvg_on.vsnd_c` (1.76 s, a
  rising whine; event volume 1.0; distance volume 1.0 near, 0.607 at 3000
  units) and `C4.ExplodeWarning` → `sounds/ui/arm_bomb.vsnd_c` (1.24 s,
  12 fast beeps in the first 1.03 s; event volume 0.8; distance volume
  1.0 near, 0.713 at 3000 units). Every golden demo has `bomb_explode`
  exactly 2624 ticks (41.0 s) after the plant, i.e. 1 s after the 40 s
  timer's zero. **Placement (spectra's rule, not a measured game
  timing):** the warning beeps start 1.0 s before the blast (the timer's
  zero), inferred from the file's length; the whine starts 2.0 s before
  the blast, from the owner's description of a whine leading into the
  beeps. Both are constants in sfx.js (`C4_WHINE_LEAD_S`,
  `C4_WARN_LEAD_S`). Both play only while the bomb really ticks (a defuse
  or round end cuts them; with no `bomb_explode` row the 40 s timer is the
  blast, as for the beeps). **Source** — lead's local read of the game's
  `game_sounds_items.vsndevts_c` / `game_sounds_ui.vsndevts_c` event
  values and the golden demos (2026-12-28); owner's description (2026-12-28).

- **HE grenade blast reach and damage (weapon_hegrenade)** — `m_flRange`
  = **350 units** (the blast's reach, the radius the replay's HE ring is
  sized from) and `m_nDamage` = **99**. **Source** — the local CS2 install's
  `scripts/weapons.vdata_c`, `weapon_hegrenade` block, read by the lead on
  2026-12-28 (not web-verified).

- **Planted C4 timer (CPlantedC4 m_flTimerLength)** — the fuse length the
  server set for this match. **Answer** — **40 s** in every golden demo
  (7 of 7), readable on the planted entity as soon as it exists (the
  frame the plant completes, not at the `bomb_planted` dispatch, which
  comes first). Stored per plant as `c4TimerS` (bomb_plant detail);
  absent = unknown, and the replay shows no countdown, beeps or song.
  The `mp_c4timer` convar is NOT in any golden demo (`BombTime()` reads
  nothing there), so the entity is the only source found. **Source** —
  local probe over `golden/*.dem.zst`, demoinfocs v6.0.0-rc.2 sendtables,
  2026-12-29.

- **Defuse length (CPlantedC4 m_flDefuseLength)** — the defuse time the
  server set for an attempt. **Answer** — **10 s** without a kit and
  **5 s** with one (every defuse start in the golden demos). It is 0
  on the planted entity until a defuse starts, so it is read at each
  `bomb_defuse_start` and stored per attempt as `defuseS`. Absent =
  unknown: no defuse ring. **Source** — the same local probe, 2026-12-29.

- **Server settings in the demo (mp_maxrounds, mp_starting_losses)** —
  the match's round limit and the loss count each half starts from.
  **Answer** — `mp_maxrounds` = **24** and `mp_starting_losses` = **1**
  in all seven golden demos, both present from tick 0 (demoinfocs
  `GameState().Rules().ConVars()`, the SetConVar messages). Stored per
  match as nullable `matches.mp_maxrounds` / `mp_starting_losses`; a demo
  without the convar stores NULL and the consumers show it as unknown.
  The loss-bonus start reads `mp_starting_losses`. **Source** — the same
  local probe, 2026-12-29.
