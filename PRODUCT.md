# PRODUCT.md

The product constitution for Spectra. **This document is the authority on
what Spectra is and isn't** — written primarily for AI agents (directive
tone), secondarily for human contributors. Operational mechanics live in
`AGENTS.md`, CS2 domain facts in `CS2.md`, the roadmap execution plan
(with per-item research) in `roadmap/PATH.md`.

## Vision

- **One-liner:** "The ultimate 2D demo viewer."
- **North star:** be the best 2D offline demo playback and analysis
  tool for CS2, bar none.
- **3-year target:** the gold-standard 2D demo viewer and analysis tool
  that no other offering can compete with.
- **Never sells.** Built for the community out of love; everybody
  deserves the best possible demo viewing and analysis experience free
  of charge, forever. MIT-licensed, no monetization path, ever.

## Target user & core loop

- **Primary user ranking:** player reviewing own demos > coach/analyst
  > data nerd (SQL) > content creator > casual viewer.
- **The median user** is a competitive player looking to improve their
  play through analysis.
- **The one loop:** **Import → Watch → Learn.** Everything else in the
  app exists to support it.
- **The ideal session:** open the app, load a demo of interest, deepen
  knowledge of strategy, tactics, and team play by watching it.
- **Positioning spectrum:** viewer > analyst > notebook — all three
  matter.
- **Primary feeling:** **cockpit** (everything within reach), then
  instrument, cinema, notebook — all matter.

## What Spectra is best at

"Competitors are also good at X" is never enough; these are the
differentiators:

- **Open source.**
- **Voice comms** — the main differentiator: in-demo voice replay
  exists today, with voice analysis as the stretch.
- **Fully offline.**
- **Sharing** (clips, reports, screenshots) is an important part of the
  product even though nothing is cloud-hosted.

## Principles

### Constitution (never violate)

- **No accounts, no upload, ever — ABSOLUTE (owner, 2026-12-14):**
  nothing the user makes or does leaves the machine — no telemetry, no
  cloud.
- **Offline promise, precisely defined:** the ability to reach the web
  does NOT violate it (curl is open source, user-controlled, and its
  function is to reach the web). What violates it is **anything the
  user makes or does leaving the machine**. So:
  user-initiated/optional network actions are acceptable — fetching
  is fine, uploading is not.
- **Freshness:** a stored metric value is shown only when it is current
  with the data it was computed from. While a recompute is pending the
  slot shows a processing or behind state, never a stale number. A
  metric's stored expression is its formula and is shown wherever the
  metric is shown. The app does not promise that a metric's formula,
  sample size, or meaning is correct; that responsibility sits with
  whoever wrote the metric (see **Power surfaces** below). Builtins follow
  the conventions in `AGENTS.md` rigorously. A report refuses to render
  while the scope's analysis is not current, and a failed match's
  refusal names the reprocess action; a failed match's metric cells
  read failed with that reason — never a stale number and never a
  perpetually pending one. DATA-BOUNDARY-EXCEPTION-1.
- **Power surfaces, with accepted footguns (owner, 2026-11-20):**
  - **User metrics are raw SQL**, read-only: one statement, no writes,
    no view creation, and only the app's metric-readable tables are
    readable. Every table they read is resolved at save so freshness can
    be tracked. Run
    on the read-only connection, so a slow metric never blocks writes
    to the library. No timeout, no row cap, no sample-size guarantee,
    and no automatic bot filtering — all accepted footguns. A user can
    cancel a running metric. The save gate's expression compiler reads
    `metric_values` itself, under the alias it generates for a
    `metric('…')` reference it has already resolved; no author
    statement reaches the table under any other alias.
    DATA-BOUNDARY-EXCEPTION-2.
  - **User components are Svelte** — the same language as the app's
    own views — and may read metrics and the app's read-only tables.
    The stored metric-value tables (`metric_values`, `metric_runs`,
    `metric_mark_seq`, `metric_deps`) and raw database pages
    (`sqlite_dbpage`) are refused; stored metric values are read
    through `metric(…)` with freshness. Each component renders inside its own error boundary, so a
    failing component shows a dismissible error in its own frame and
    never takes down the app. Wrong, slow, biased, or bot-contaminated
    output from user metrics and components is accepted.
  - **Builtins are the exception to the footguns:** they are authored
    to the builtin conventions in `AGENTS.md`.
- **User-facing text speaks the user's domain — never implementation
  language:** every string the UI or an export renders (labels, titles,
  tooltips, empty states, chips, placeholder/help copy, glossary and
  seed-doc prose, exported report prose, surfaced errors) names what the
  user knows — matches, players, rounds, stats, metrics, built-ins,
  processing/behind states — and never an implementation artifact: no
  programming language, no database table or column, no developer
  shorthand. Metric expression text, the expression editor and the SQL
  console are power surfaces: they speak developer by design.
- **Only ready matches count (owner, 2026-12-17):** a statistic whose
  population is matches — a career total, a record, any aggregate over
  the library — counts only matches whose analysis has committed
  (`ready`). A match still queued, processing, or failed is absent from
  that population: never a zero contribution, never a partial one. Every
  such statistic shares one predicate, so the totals and the record can
  never disagree about which matches count. Surfaces that show matches
  as records (the library list, event rows) still show them whatever
  their status — the rule governs statistics, not records.
- **User-facing text is tiered by length:** common locations stay terse —
  short, but never lying or misleading; hints may run a little longer;
  anything longer than that demands a help button linking to the user
  guide, which carries the full detailed explanation.
- **Chips are lowercase** (owner, 2026-12-08; exceptions ratified 2026-12-09): every chip's text is lowercase. Two exceptions are ratified:
  T and CT side chips, and player and team names, which keep their own case. Kill-flag codes, W/L, round
  labels and SQL types are not exceptions. The rule and its audit live in AGENTS.md (Conventions) and
  `src/frontend/src/lib/chipcase.test.js`.
- **Input hints speak in actions:** an input's placeholder tells the user
  what to do — an imperative ("Search players…"), never a bare example
  ("e.g. de_mirage").
- **Feature-parity with competitors is evidence, never justification.**
- **Never present a feature the app cannot fully support offline.**
- **Valve IP never ships:** extracted CS2 assets are re-extractable
  from the user's install, never bundled.
- **Breaking changes:** at-will before the first release; after 1.0,
  major versions only. Breaking contract changes are allowed in any
  release insofar as that release is properly semver'd (so only a major
  may carry one), and a major version necessarily implies a breaking
  change.
- **The manual stays in lockstep:** any change that alters user-visible
  behavior, surfaces, or wording updates the user guide in the SAME
  change — the manual is never a follow-up. **Exception (owner,
  2026-12-14): content notices are exempt** — a notice appears in place,
  explains itself, and needs no guide section. **Also out of scope:
  self-explanatory dynamic behavior** (owner, 2026-12-14) — transient
  notices and in-place refreshes (an open replay updating when a
  background re-run finishes, say) demonstrate themselves and need no
  guide line. Both carve-outs are the owner's "working surfaces only"
  direction: the guide tracks working surfaces, not copy that explains
  itself on screen.

### Facts, analysis outputs, metrics and records — every number has a class

Ratified 2026-11-18; revised 2026-11-20, 2026-12-14. Every number the app renders
belongs to one of four classes:

- **Fact** — a recorded observation at its declared grain: the minimal
  data the metrics need to work (a player's kill and its tick, a round's
  equipment values, the final scoreline). A fact is not a computation:
  nothing is derived from facts when they are stored or read.
  **Metadata is not a computation (owner, 2026-12-14):** unit
  conversions of stored facts, counts of stored rows, and status badges
  formed by combining stored facts (a chat-locked badge, a key-found
  badge) written with the row are metadata; gameplay statistics are
  never derived at import.
- **Analysis output** — a stored rule output produced by an analysis
  derivation (crediting, pairing, classification, attribution…): a
  computation, deliberately stored when analysis runs, never derived at
  read. A surface may render an analysis output directly, or a metric
  may aggregate it.
- **Metric** — a stored SQL expression over stored rows (facts and
  analysis outputs): the gameplay-statistics
  layer. Seeded built-ins and user definitions are the same kind of
  thing. Its stored expression is its formula, and **Freshness** above is
  its contract.
- **Record** — rows, labels and series displayed as what they are:
  event rows, chat, player names, chart series. A record never
  poses as a statistic, and a statistic never hides behind a record.

These classes are the vocabulary for what a number is, and they classify
a value by where it is STORED: a stored rule output (a buy class, a
crediting) is an analysis output, whatever a surface calls it. A derived
number is an analysis output (stored by analysis) or a metric (stored
SQL) — never derived at read, whether one surface shows it or several,
except a configuration surface's draft, valued against stored prices at
read and never persisted (configuration is not data;
DATA-BOUNDARY-EXCEPTION-4), and except the
**Replay exemption** below. Views may sort, group and format rows they
have fetched; they do not compute statistics.

**Where a number may be computed (owner, 2026-11-28).**

1. **Metric (SQL, stored or live).** Any value that summarises rows (a sum,
   mean, count, rate, maximum), or that another surface or a user would
   quote. This is the default. *Live* means computed on read — the
   Builder's preview or a freshness recompute — and shown with its state;
   it is never a separate class of number.
2. **View (presentation only).** Four kinds of work, and nothing else:
   - ordering, grouping, paging and formatting rows the view has fetched;
   - shaping a fetched series for display: smoothing (a rolling mean),
     bucketing, axis scaling;
   - one pairwise operation on two displayed metric values for the same
     subject, such as a difference or ratio, ONLY when both tests hold:
     (a) the comparison is combinatorial, so storing every combination
     would explode the database (for example, one value per teammate
     pair); and (b) no other metric depends on the result. Anything else
     that combines two values is a metric. The operands are metric values,
     never raw rows, and there is no aggregation. Minimum and maximum are
     ordering, not statistics;
   - labelling: the view states the formula in its tooltip or title.
3. **Cost.** A view computation is proportional to the rows on screen. It
   never runs SQL and never fetches again.

**Two carve-outs (owner, 2026-12-14).** Rule 2's bucketing may run in
the service: the heatmap raster buckets raw facts server-side for
display — never stored, never freshness-tracked, and shared with no
other surface (DATA-BOUNDARY-EXCEPTION-6). And a component may read
RECORDS through its query read (DATA-BOUNDARY-EXCEPTION-7); a view
never runs SQL for a STATISTIC — a count, sum or rate is a metric. **DATA-BOUNDARY-EXCEPTION-12: a heatmap or zones view may show the result of SQL supplied in its configuration, run when viewed and never stored.**

**Replay exemption (owner, 2026-11-28).** The replay's live values are
exempt (DATA-BOUNDARY-EXCEPTION-8): playhead-bounded live values
computed from the replay's own stream — running kills, deaths, assists
and damage at the playhead, the HUD scoreline, any other value the
stream carries. They are bounded by
the playhead and never stored. A replay value that another surface also
shows is not exempt; it must be a metric.

A chart series is an instance of rule 2.

**No data-confidence concepts (owner, 2026-11-28).** A metric shows its
computed value whenever its denominator is above zero, even when the
sample is small. The product does not badge, dash, hollow or caveat values
for sample size or coverage, and shows no "insufficient" state. A zero
denominator, a missing source row, and a rule about which records qualify
(for example the K/D convention of one death as the floor) are not
confidence concepts and stay.

### Data-boundary exceptions (owner, 2026-12-14)

PRODUCT.md is the authority on data-boundary exceptions. Every exception
carries the ID `DATA-BOUNDARY-EXCEPTION-N`, declared inline at the rule
it carves out: **Freshness** and **Power surfaces** in the Constitution
above, the configuration-draft carve-out, the two view carve-outs and
the **Replay exemption** above. An exception whose rule lives in
`AGENTS.md` is declared by the compact entry below, which names the
section holding that rule — the engineering rule itself is never copied
into this document:

- **DATA-BOUNDARY-EXCEPTION-3 — encounter windows are built in analysis,**
  from the analysis sidecar plus leased render geometry: architectural
  placement, not an import violation. Rule: `AGENTS.md` "Where does a
  value live?" → *Architectural exceptions (declared in PRODUCT.md)*.
- **DATA-BOUNDARY-EXCEPTION-5 — zone-value reads re-derive, server-side,
  the same guarded population** the stored `match_zone_*` metrics read —
  a stored metric cannot answer HeatmapFilter predicates. Rule:
  `AGENTS.md` Conventions → **Shared statistics are metrics**.
- **DATA-BOUNDARY-EXCEPTION-9 — six pre-paint preference caches**
  (theme, font-size, colorblind, high vis, animations, css-overrides) keep a
  synchronous localStorage copy read before boot; the kvstore pref is
  the durable record; never view or navigation state. Rule: `AGENTS.md`
  Conventions → **Prefs**.
- **DATA-BOUNDARY-EXCEPTION-10 — Replay's smoke/fire fallback
  durations** are display estimates over stored rows, single-copy
  beside the renderer, deliberately unregistered in the threshold
  catalog. Rule: `AGENTS.md` "Adding a threshold (one source of truth)".
- **DATA-BOUNDARY-EXCEPTION-11 — a bot-takeover identity remap at
  import** swaps the bot's recorded identity for the human it covers —
  observed-identity honesty, not label precision. Rule: `AGENTS.md`
  "Import stores facts only".
- **DATA-BOUNDARY-EXCEPTION-12: a heatmap or zones view may show the result of SQL supplied in its configuration, run when viewed and never stored.** Rule: `AGENTS.md` Conventions → **Heatmap raster bucketing runs in the service** (DATA-BOUNDARY-EXCEPTION-6).

### Defaults (violate only with strong reason)

- **Depth governs adoption of new features, but Spectra is a cockpit
  first:** power-user features are welcome, but they must never harm
  the standard experience.
- **Simplicity wins over density;** power-user features still matter.
- **The recurring shape of features: sensible built-ins,
  user-extendable.** Mistake flagging, strategy tooling, ratings,
  metrics, and lineups all follow it: built-ins good enough for the
  median user, extension mechanisms for those who want more.
- **Data portability:** coarse-grained options and manual steps
  (digging into local directories) are acceptable ways to get data out;
  the SQL console and CSV export are the floor. Long-term interest:
  **workspaces** — the library reconceptualized as a thing that can be
  opened, modified, closed, exported.
- **Platform support is bounded** by where CS2 actually runs with asset
  extraction — see Non-goals.
- **Storage growth is not a big concern;** performance is almost always
  the priority — but the user must have ways to self-manage and
  eventually automate storage management (extending the existing
  free-copy idea).
- **Loading ladder — anticipate, then show honest progress:** pre-emptive
  background loading of data we can reasonably expect the user to
  request in the near future is the default; failing that, pre-load with
  an honest progress indication (an unknown denominator means
  indeterminate, never a fabricated percentage); only when no honest indication is possible do
  we fall back to a bare loading indicator — whose shape is the centered
  spinner with its details text underneath, never a number (see
  **Progress presentation** below). This is about perceived
  latency and honest feedback serving the **cockpit** (everything within
  reach) feeling and the **Freshness** principle — not prefetching
  everything at any cost: wasted work must always be cheap to abandon
  (a bail-out), so eager loading never becomes a resource obsession, and
  loading flags are transient — they never persist or restore.
- **Progress presentation — outside a cell it is centered:** a progress
  display shown OUTSIDE a table cell (row-shaped list items count as
  cells) is centered: a progress **ring** when the work can be
  quantified, a **spinner** when it cannot — an unknown denominator is
  indeterminate, so never a fabricated percentage — with its details
  text underneath it: what is actually happening (the existing stage
  vocabulary) plus the honest count or percentage. **Busy buttons are
  exempt** — a button that is working keeps its plain "Generating…"
  label. Progress inside a table cell or list row stays compact and
  inline (the small pill + bar): density there is deliberate, and the
  column-width arithmetic in the library tables depends on it. This is
  about perceived latency and honest feedback serving the **cockpit**
  feeling — the same motivation as the loading ladder above.
- **Every error indication is dismissible:** an error may gate an
  action, but the user must always be able to clear it in place — close
  it, acknowledge it, or make it go away by retrying — never be left
  stuck with a message whose only escape is navigating elsewhere or
  restarting the app. Errors stay honest about what happened and what
  to do next, and they are transient like every other UI flag.
- **CS2 data setup is a required first-run screen:** it opens on every
  launch while any kind is missing — Map data (the map tiles and the map
  shapes for sight-line checks), Icons, Sounds, Weapon data (the weapon
  stats the analytics read) — while an extracted map pack is stale
  (read by an older version of Spectra), or while the last extraction's
  database update was never applied (the read must run again), and it
  cannot be dismissed. There is no "Not now", and Escape and backdrop clicks do
  nothing. If CS2 is not found the only action is "Choose folder…";
  otherwise "Read CS2 data". "Import data" sits beside that action (and
  beside "Choose folder…" when CS2 is not found): it reads a CS2 data zip
  made by Export data in Settings, so a new or freshly cleaned machine can
  take the data from another one instead of reading the game files. The
  screen stays open until reading or importing finishes with every kind
  present, every pack current, and the extraction applied, and the floating
  work indicator is hidden while it is up, because the read is foreground work. Importing a
  demo is refused when its own map has not been extracted from the game
  files: the import names the map and says to read the CS2 data, and other
  maps stay importable. A read or import that ends with the data ready does not
  close the screen by itself: it shows the finished list, the line that the data
  is ready, and two actions, **Done** (closes the screen and goes on to the app)
  and **Back** (the normal view again, with its two tabs, **CS2 data** and
  **High-res radars**, where the maps can be changed or rendered). The same goes
  for a read started elsewhere that ends with the data ready. Nothing closes the
  screen on its own: no progress, status check or refresh does. After Back the
  first start can close with **Done** once the data is ready. A missing kind (a
  CS2 update, a deleted data folder), a pack read by an older version of
  Spectra, or an unapplied extraction brings the same blocking screen
  back, and while the data is not ready the first start cannot be closed.
  The screen's two tabs are shown once a map has been read; the tab of the work
  that runs is the one shown, and the other tab is disabled while it runs.
- **Event surfaces record what happened:** kill feed, chat, round-MVP
  and similar event rows show bot names as they occurred; bots are
  filtered from rosters, aggregates and selections.
- **Warnings are errors (owner, 2026-12-29).** A warning from our own build,
  compilers, linters, tests or tools is a defect: it is fixed at its cause,
  and it fails the build or the check that prints it, so none can pile up.
  Ignoring one is a last resort, only when it cannot be fixed on our side
  (a false alarm, or a fault inside a dependency with no fixed release).
  The exception then covers that one warning at that one place, never a whole
  category or folder, and says beside it why it stays and what would let us
  remove it. A dependency update is finished only when the warnings it
  brings are gone too. This is about how Spectra is built; notices the app
  shows its user are not covered.
- **No free-floating data files (owner, 2026-12-09).** Data the app
  extracts or derives lives in the database. Files hold only bulk data
  streams — the replay's positions, state, grenade tracks, smoke, fires,
  doors and voice, the feed row streams (rows, events, sounds, generic),
  and the analysis sidecar's frames and raw facts, read by analysis:
  the encounter build, floor learning and the presence/heatmap raster —
  plus media (map tiles, icons, sounds, avatars), geometry
  consumed by renderers and occluders, managed demo copies, and plugin
  bundles. This list is illustrative — real categories, not a closed
  inventory. Configuration (preferences, demo folders) is not data.

### Preferences

- **Determinism** (same demo + same version ⇒ identical numbers) —
  preferred; can't imagine breaking it.
- **Performance** handled as needed when things get out of hand, not as
  a standing obsession.
- **Dependency minimalism:** prefer stdlib/existing deps (modernc
  sqlite, no cgo).
- **Aesthetic:** as close to **VS Code's design language** as possible.

## Non-goals

Each item is marked `never` (hard no) or `later` (deferred, not
rejected).

### Never

- **Non-defuse maps.** Spectra supports defuse maps only (base name `de_`, the
  rule in `mappack.IsMapName`). Other maps, such as the `cs_` hostage maps, are
  never offered, read or stored as map data.
- **3D replay.**
- **In-engine first-person playback.** Animated or interactive playback is out of scope. A one-time rendered still of a first-person view is allowed.
- **Anything touching the running CS2 process** — overlays, hooks, live
  sync / tick-jumping into the game client.
- **Becoming a replay tool for other games** (e.g. Valorant).
- **Aim-trainer / skill-practice features** — carve-out: copy-pasteable
  `setpos_exact` / `setang_exact` lineup commands are fine.
- **Betting / odds integrations.**
- **Pro match catalogs, VOD links, browsable online content** — too
  liable to break.
- **Multi-window / multi-monitor layouts.**
- **Theming / skins.**
- **Veto simulation.**
- **BO3 / BO5 series aggregation.**
- **Game-binary introspection from CS2 DLLs.**
- **Windows registry install discovery** — current discovery is strong
  enough.
- **Embeddable Go/npm library API** — the desktop app is the whole
  product; a library API would add too much LoE to everything.
- **CS:GO demo support.**
- **macOS builds** — CS2 asset extraction is core to the experience;
  better to offer nothing on macOS than a crappy experience.
- **linux-arm64** — CS2 can't run on ARM; same "extraction is core"
  reasoning.
- **Niche event-family completeness for its own sake** — chicken /
  coach / hostage rows, per-purchase economy rows. Exceptions: grenade
  bounce/destroy rows are already leveraged for trajectory
  reconstruction, and coach **voice** is wanted eventually (no golden
  demo with a coach yet).

### Later

- **Localization** — start with the most commonly spoken languages in
  CS2 and work down.
- **Per-shot aim telemetry.**

### Explicitly allowed (do NOT treat as an anti-goal)

- **Plugins that execute arbitrary user code** — "hey man, what they
  want to do is their business." User extensibility is welcome in
  general.

## Feature decision rubric

When evaluating a new feature proposal:

1. Does it serve the **Import → Watch → Learn** loop and the primary
   user (competitive player improving through analysis)?
2. Competitor interest is **evidence, not justification**. Depth over
   breadth. Cockpit-first: never harm the standard experience.
   Simplicity wins.
3. Prefer the **built-ins + user-extendable** shape.
4. Anything requiring network-dependent content or external state is
   suspect.
5. Roadmap candidates and the execution plan live in
   `roadmap/PATH.md`; new candidates are added **only when the owner
   asks** — agents do not append feature ideas to it. The owner is the
   PO; rejections are not recorded anywhere — removed means removed.
6. `roadmap/PATH.md` carries the priority order and the completion
   checkboxes; when the owner has explicitly opened roadmap work, keep
   it updated as work lands.

## README rule

`README.md` is the app's **front page** — the GitHub repo is the
primary distribution channel, so README is player-facing product copy
(features, download), NOT developer documentation. Dev depth belongs in
`AGENTS.md` or the Makefile; keep README brief (its Developers section
= "how to run this repo locally", nothing deeper), and no screenshots
for now.
