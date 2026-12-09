// The user guide's WRITTEN sections — the researched content draft
// (2026-11-14) ported verbatim into the content model. Every claim in it
// was verified against the tree at port time; the draft's accuracy
// appendix (research artifact, stays in /tmp) cites each claim to
// file:line. user-guide.js composes these around the metric-language
// chapter: the draft's section order puts the manual between
// `metric-builder` and `reports`, which is why there are two exports.
//
// Port mechanics (same contract as metric-language.js): the wording is
// content, not chrome — do not "improve" a claim without re-verifying it
// against its cited source. The draft's `##` section headings become the
// section `title` (the popup renders the <h2>); content headings stay
// `#` (→ <h3>, no level skips). The draft's inline TOC was dropped (the
// popup renders its own — lead ruling 2026-11-14), its body carries NO
// links (same-document links would be `[text](#section-id)`, the
// DocBlocks/DocsPopup mechanism the metric-language chapter already
// uses), and no prose hard-codes a count (built-ins, sources, heatmap
// kinds, report templates, columns) — names are listed instead.
export const guideSectionsBeforeManual = [
  {
    id: 'introduction',
    title: 'Introduction',
    blocks: `Spectra is an **offline Counter-Strike 2 demo viewer and match analysis toolkit**. Everything runs
on your machine: no account, no sign-in, no upload, no subscription. The CS2 data section of
Settings says it plainly: *nothing is uploaded, and no Valve assets ship with the app.*

The whole app is built around one loop: **import a demo → watch it → learn from it.** Every
screen exists to serve that loop.

The bar on the left edge is the way around:

- **Library**: your imported matches. Every match detail view starts here.
- **Match**: the match itself, reached from any Library row. This tab is greyed out until you open one, and then goes back to the last match you had open.
- **Profiles**: every player in your library, and each player's career page. Clicking it again returns to the page you last had open in Profiles.
- **Metric builder**: where numbers are defined and previewed.
- **Reports builder**: where report templates are written.
- **Component builder**: where the pieces of a view are written.
- **SQL console**: read-only queries over your whole library.
- **Settings**: at the bottom of the bar.

The Metric builder, Reports builder, Component builder and SQL console sit in one folder: the code button above Help opens it. Help is the button directly above Settings.

One more thing is worth knowing on day one:

- **This guide** opens from the Help button on the sidebar (directly above Settings) and floats over whatever you were doing — your work stays exactly where it was behind it. The \`?\` in the Metric builder's header opens the same guide straight at the **Metric language** reference. The view headers carry their own \`?\` too — **Replay**, **Match**, **Library**, **Reports**, the **Reports builder**, the **Component builder**, **Settings** and the **SQL console** open the guide at the section that covers what you are looking at, and Match's follows the tab you are on. The contents list on the left shows every section in document order, and the section you last went to is highlighted. The header search marks the matching text in the section headings and the body, and never filters the list: press \`Enter\` for the next match, \`Shift+Enter\` for the previous one, or use the two arrow buttons beside the search box.

Nothing in Spectra needs the network to work. Two things reach out on their own. At launch, Spectra
checks for a newer version of itself (see **Getting started**). After an import, it fetches each
new player's profile picture from Steam's community site, at most once a day per player. Demos and
match data are never uploaded. You can also ask Spectra to check for an update from Settings.`,
  },
  {
    id: 'getting-started',
    title: 'Getting started',
    blocks: `**1. The app opens on the Library.** That is your home base: the list of matches you have
imported, the **Import…** button, and anything currently importing.

**2. Set up CS2 data the first time.** Spectra reads your Counter-Strike 2 installation for **CS2 data**, the data that import, the replay and the analysis depend on. **Which maps Spectra reads:** Spectra supports defuse maps only. The **Maps** list (on this screen and in **Settings → CS2 data**) shows the defuse maps your CS2 install offers in its Active Duty and reserve pools. Collapsed it is one line, *Maps: 7 selected*; open it to see the **Active Duty** maps and the other maps in a list you can scroll, and to turn maps on or off. The Active Duty maps, and any map you already have extracted, are on by default, so a map that Valve adds to the Active Duty pool is read on the next read with no Spectra update. Turn a map off and Spectra keeps its data but stops refreshing it. Your choices save at once and apply the next time you read the CS2 data. A map that cannot be read is an error when it is Active Duty, and a note otherwise. At least one map must be selected to read. The setup screen shows the CS2 data as Ready or Missing. It says so plainly: *Data is read from your game files and stored in Spectra's data folder on this machine. Nothing is uploaded, and nothing from Counter-Strike ships with the app.*

Setup is required. The screen cannot be dismissed: there is no "Not now", and Escape and clicking outside it do nothing. It offers these actions:

- **Read CS2 data**: reads the CS2 data. One percentage tracks the whole read, from the first map to the last, and the line under it says what the read is doing (finishing, at the end). It never goes back, and it stops short of 100% until the new data is in place. The screen stays open until reading finishes and the CS2 data is Ready, then it closes. The floating work indicator is hidden while the screen is up.
- **Choose folder…** — point Spectra at your CS2 install, if it was not found. If CS2 is not found, this is the only action on the screen.
- **Retry**: shown only when Spectra could not check your install. It runs the check again.

Until the CS2 data is present, Spectra cannot import matches. Import needs all of it, with at least one map read in full (its radar image and map shapes). A match on a map whose data you have not read gets a content note instead of blocking the import. If CS2 is updated or the data folder is deleted, the same screen returns on the next launch. You can also read the data any time from **Settings → CS2 data** (it is safe to run again, and worth re-running after a CS2 update).

**3. Import a demo** — see **Importing demos** below.

**4. Open a match and press Watch replay** — see **Understanding a match** and **The replay**.

**5. Updates.** When Spectra launches it checks GitHub Releases for a newer version, silently. When one exists, a **Software update** dialog opens with its release notes and three choices: **Install** downloads and checks it, then **Restart now** finishes the update (**Later** keeps the current version and asks again next launch; **Skip this version** stops offering that release until Spectra restarts). **Cancel** stops a download and keeps the release on offer. **Settings → About → Check for Updates…** checks on demand and opens the same dialog, even for a version you skipped; it tells you when you are already up to date. Development builds do not check for updates: the dialog says so.`,
  },
  {
    id: 'importing-demos',
    title: 'Importing demos',
    blocks: `Spectra reads \`.dem\` and \`.dem.zst\` demo files. Anything else is refused with *"unsupported file
type (expected .dem or .dem.zst)"*.

# Ways in

- **Import…** (Library header) — opens your system's file picker; select one or several demos.
- **Drop files** anywhere on the Library panel — the whole panel is a drop target.
- **Import dirs** — folders you nominate in **Settings → Import dirs**. The Library lists the \`.dem\` / \`.dem.zst\` files found under them in the **Demos from your import dirs** panel, each with its own one-click **Import** and a **Refresh** to rescan. Each row shows the file name, its folder, when it was modified, and whether it is already in the library. Subfolders are scanned up to four levels deep; hidden folders are skipped; empty files are skipped; demos already in the library are left out. Until you customize it, the defaults are your Downloads folder and CS2's own replay folder, where the client saves downloaded matches.

Importing never moves, modifies or deletes your original files: importing only reads them. The one way a demo file leaves disk through Spectra is an explicit action: each file in the **Demos from your import dirs** panel offers **Delete from disk**, which asks first and removes that file.

# What happens during an import

Imports run in the background; you keep working. Each import is one row from the moment you start
it until it is ready. The row stays in the same place as it moves from queued, to checking and
copying the file, to reading the demo, saving and analyzing, so nothing disappears and reappears
at the end. Imports still running sit at the top of the list. When one finishes it stays where it
is until you sort, filter, load more or reopen the Library, and then it takes its place in the
order.

The import's bar is one bar for the whole import, from the first step to the last. It only moves
forward. While work goes on the bar keeps a moving highlight, even when the number holds still for
a while. When a step is quiet for a few seconds, the chip also shows how long it has been quiet, so
a slow step never looks frozen. You can cancel an import while it runs: **Remove** takes a queued one
out of line, and **Cancel** stops a running one. The number of heavy background tasks (imports, rules
re-runs, asset extraction) running at once is controlled by **Settings → Background work → Parallel
work**.

If an import fails, it lands in the **Recent import problems** panel at the top of the Library
with the file name and the reason, so a bad file never disappears silently. **Dismiss** on that panel
hides the current problems; a new problem brings the panel back.

# Duplicates are caught by content

Importing a demo you already have reports *"already imported (match N)"* on that import — the
check compares file contents, so a renamed or re-downloaded copy of the same demo is still
recognized. The same check runs while scanning import dirs, which is why the panel can mark a
file as already imported before you touch it.

# Keeping a copy (and giving the space back)

By default Spectra keeps its own copy of every imported demo (**Settings → Import dirs → Copy
demos into Spectra's data folder**) so **Re-parse** keeps working even if your original file moves
or disappears. Turn that off and imports only reference your original file — nothing is
duplicated, but Re-parse then needs that file to still exist.

Copies are evictable at any time:

- **Free copy** on a Library row deletes just that match's copy — the match keeps everything it saved, including the replay.
- **Settings → Data → Free all demo copies** reclaims the whole folder at once. It asks first, reports the bytes freed, and refuses to run while an import is still going. Matches and their data stay, but Re-parse then needs your original files.`,
  },
  {
    id: 'library',
    title: 'The Library',
    blocks: `The Library is the table of everything you have imported, and the hub every match view is
reached from. Click a row with a **ready** status to open that match in the **Match** tab. Rows that are still importing, or failed, do not open.

# The table

One row per match: **Map** (with the map's own icon in front of the name
once the CS2 assets have been extracted), **Matchup** (the two team names, or the demo file name until the row
has finished importing once), **W Score** and **L Score** (the winner's and loser's scores — both score
cells and the two team names are tinted with the team colour: each team keeps its own colour all match, lime or magenta, whichever side it plays; the team that finished on CT is lime), **Rounds**, **Duration**, **Size**, **Imported** (when
Spectra read the file), **Status**, and the row's actions. Map, W Score, L Score, Rounds, Duration, Size, Imported and
Status sort by clicking their header; Matchup and the actions do not.

A row that has never finished importing shows a dash wherever no value has ever been computed,
never a made-up 0. Its Matchup cell shows the demo's file name instead of the team names.

# Filtering and sorting

Filters sit in the header, and they combine: **Map** (type or pick a suggestion, e.g.
\`de_mirage\`) and **Player** (every player in your library). A filled input is an active filter;
each has its own clear, and **Clear filters** resets them. The list loads in pages — **Load more**
appends the next window beneath the rows already on screen.

# Status and actions

The **Status** column carries a chip: \`ready\`, \`failed\` (with the reason on hover), or
\`queued\` / \`parsing\` with a live progress bar and the current stage. The bar's number is the
progress of the whole import, so it reads the same from the first step to the last, and it stays
just short of full until the import is finished. Depending on the row's state you get:

- **Cancel / Remove** — while an import or re-parse owns the row: **Remove** takes a queued one out of line (nothing read yet), **Cancel** stops a running one.
- **Re-parse** — runs the import again from Spectra's copy when one exists (or your original file when it doesn't). It is also the fix the app offers when a match turns out to have no replay data (see **The replay**).
- **Free copy** — shown only while a managed copy exists.
- **Delete** — removes the match's data, behind a confirmation. If a managed copy exists, a second confirmation offers to delete that copy too; otherwise your original file is never touched.

# Problems and empty states

**Recent import problems** lists the most recent failed or cancelled imports and re-parses by file name, with their status and the
reason, and drops a problem once a later import or re-parse of the same match succeeds. When the library is empty the panel says *No matches yet* and points at the Import button
or a drag-and-drop — and a failed load never masquerades as an empty library; the error is shown
instead.`,
  },
  {
    id: 'understanding-a-match',
    title: 'Understanding a match',
    blocks: `A match page opens from any Library row — or from the **Match** sidebar tab, which goes
back to the last match you had open. It is a header and a row of tabs.

# The header

The two team names and the final scoreline, then **Watch replay** (the primary action — it opens
the replay at its default starting point; if a replay is still running in the background, it returns to that replay where you left it), followed by the map, the match duration, the patch,
and the match's status chip. The map's logo, when Spectra has one for it, sits centred in the header between the names and the **?** help button. A lock badge after the chip means the match has encrypted chat whose key
is missing; its tooltip says the matching \`.dem.info\` file is needed to read it. If the import produced warnings, a dismissible **Import warnings**
panel lists them — a very long list shows its opening entries and says how many more there are;
when there are none it says *None — this demo imported cleanly.*

# This match has content Spectra doesn't know

Above the import warnings, a red panel **This match has content Spectra doesn't know** appears when the
demo uses a map, a firearm or a grenade that Spectra does not fully support, or a weapon the CS2 parser
could not name. A map your CS2 install does not offer has no radar, zone or line-of-sight data, and the note says Spectra can't read it. A map the install offers whose data is not extracted asks you to turn it on under **Maps**, read the CS2 data again, then reprocess the match. A firearm it
does not support is left out of the counter-strafing stats, and the replay shows no tracers for it. A
grenade it does not support adds nothing to the utility stats. A weapon the parser could not name is
reported by the name the game gave it, when there is one. The firearm and grenade notes need a Spectra update.
A firearm whose CS2 data you have not read asks you to read the CS2 data again in Settings, then
reprocess the match. The panel is computed each time you open the match, so it clears once the data is
read, and it never needs a re-import. When an import or a reprocess finishes, the Library shows one line
saying how many of the finished matches have such content; open the match to see what it is.

# The tabs

**Overview · Scoreboard · Rounds · Economy · Combat · Utility · Positioning · Aim · Reports.**
Some tabs hold sub-tabs, shown as a row under the tab bar: **Rounds** (Match rounds, Round events), **Economy**
(Economy overview, Economy rounds), **Combat** (Kill tags, Openings, Trades, Duels, Clutches), **Utility** (Summary,
Charts, Utility throw log) and **Aim** (Encounters, Weapons). Overview, Positioning and Reports have none.
Each tab remembers its own sub-tab for the match while the app is open, so switching tabs and coming back keeps your choice.
The tab you are on travels with you: open a round, the replay or a player's
profile from a tab, go back, and you land on that same tab again.

Every player name and team name in the Match tabs takes its team's colour, lime or magenta (the team that finished on CT is lime). A team keeps that colour all match, whichever side it plays in a round. The CT and T colours mark the sides themselves, in the side chips, side columns and bars, and never a name.

**Overview** — top-player cards. Each card is one player, picked by the z-score over the
favourable stats (kills, deaths and assists per round, ADR, KAST %, opening success, trade rate and
clutch wins), with ADR breaking ties. The card names the player and their team, then shows the two
favourable stats where that player's z-score is highest: each with its stored value and a small bar
for its share of the lobby's best. A player's name opens their profile. The rosters with K/D/A and
ADR sit under the cards. Where no player can be ranked, the cards are replaced by a line that
states why.

**Scoreboard** — one row per human player (bots never appear here). Each team is a block under a
header that names the team and its score. The columns are name, then kills, deaths, assists,
damage, utility damage, ADR, KAST%, HS%, K/D, KDA, plus-minus, the multi-kill counts (2K to 5K),
Entry%, opening kills, opening deaths, opening plus-minus, trade kills and best streak. They are always
all shown, with no column control. The **Side** filter above the table shows both sides, T only or
CT only; under a side, each figure is that side's own, and a player with no rounds on that side is
hidden. It opens sorted by kills, highest first. Click a header to sort on it. A newly clicked column becomes the
main sort, and the columns you sorted on before break its ties; clicking the main column again reverses it. A yellow dot is a stat with no data for that player. A value that is being
worked out, or is out of date, shows its last stored number; a stat with no stored number yet shows a blue dot while it
is being worked out or is owed a recalculation, and a yellow dot otherwise. Only a stat that failed to calculate shows a red dot; hover over the dot to read the error.
A row click opens the replay following that player, and the name cell opens their profile. Each column marks its best value, the lowest for deaths and the highest for every other column.
The scoreboard always opens in this one-row-per-player layout. To get a different layout,
open the scoreboard in the Component builder and edit it. **Restore to default** there brings the shipped layout back.

**Rounds** — one row per round: a ▶ that watches the round in the replay, the number, the winner (the side it won on, then the team), win reason, duration, bomb site, MVP, the first blood, the kill count, and the score after the round, each number in its team's colour. The score follows the teams across the halftime swap. The ▶
opens the replay at that round's own start with the round's span looped and a return to this tab;
clicking the row (or pressing Enter on it) expands it in place to the round's details — one round
expands at a time, expanding another collapses the one you had open: the kill feed, the bomb timeline
and the round's chat. The kill feed and the bomb
timeline each start with a ▶ that watches that event. A dash is a round fact the demo does not
record, such as a round with no bomb site. The rounds table is a component like the scoreboard:
to change its columns or its layout, open it in the Component builder and edit it. The **Round events**
sub-tab beside it draws one row per round and one column per player (the roster grouped by team), each
cell that player's capped damage in that round shaded in the team's colour toward the match maximum, with the round's kill,
assist and death counts; click a cell to open that round in **Match rounds**, expanded.
`,
  },
  {
    id: 'match-analysis',
    title: 'Match analysis',
    blocks: `The analysis tabs of a match do the heavy work. Calculated figures in them carry their formula or
their rule on hover. A column header with a dotted underline has its definition on hover, and a dashed
**inferred** chip marks a value Spectra derived from the demo rather than read from it.

# Economy

- **The curve** — *Equip value per round* or *Team net worth per round*, one line per team, with a legend and a round strip under it (the strip's key marks each round's verdict — favourite won, underdog won, even buy, or a question mark for no verdict). Each round button is cut corner to corner: the upper-left half is the colour of the team that won the round and the lower-right half is the colour of the side that team played then, so a team keeps its colour all match while the side colour changes at halftime. Hover for values; click a column or a round strip button to open that round's row in **Economy rounds**, expanded.
- **Summary cards** — a card per buy class, **Pistol**, **Eco**, **Hero**, **Force** and **Full buy**, each with a win-rate bar per team (the team's win rate in that buy class; a class with no stored value shows a dash for each team), then, on a line of their own, the **favourite**, **underdog** and **even** win rates, split per team: each team's wins in that role over its rounds in it. A round is a favourite round for the team whose buy class ranks above the other side's, an underdog round for the lower one, and an even round when the two classes are equal; a round with no winner or an unknown buy class is in none. A **Hero** buy is a side where exactly one player reaches the full-buy loadout while the side's total equipment value stays below the force-buy threshold. Each card's tooltip states its formula.
- **Rounds** — one row per round: a ▶ that watches the round in the replay, the round's winner, each team's buy columns, the buy class and the side that team played that round as a CT or T chip (click a buy class for the reason it was classified that way). The CT team's columns read from their right edge, with the buy class before the side chip, and the T team's columns from their left edge, with the side chip before the buy class, so each pair mirrors across the middle of the table. The table's columns are named after the two teams, in each team's colour, and a team keeps its own columns for the whole match, including after the halftime side switch; each team's deaths in that round sit under its name, drawn as skull icons in the team's colour, one per death (a round in which the team had no deaths shows nothing; a dash where the round's deaths are not stored; the number shows instead when the skull icon has not been extracted), and each team's round loss bonus drawn as a stack of five pips filled up to that team's step, in the team's colour (hover a cell for the exact amount). The round number is a button that opens that round in **Match rounds**, expanded. The loss-bonus ladder runs $1400 → $3400 in $500 steps: a loss steps it up, a win steps it down (never a full reset), and every half starts one level up, so a pistol loss pays $1900. Click a round's row (or press Enter on it) to expand it in place: the gear both teams held that round — each team's player, their equipment value and their loadout drawn as the item icons in the colour of the side that team held that round, mirrored across the two team columns (the plain name shows when an icon is missing). A loadout has two lines: the guns and armour on the first, the grenades, kit and other items on the second, and a line with nothing on it is left out. The two loadouts meet at the middle of the row: the CT loadout reads from utility on the left up to the primary weapon at the middle, the T loadout reads from the primary on the left to the utility on the right; the C4 and the knives are not listed. Each side's roster is sorted by equipment value, highest first, and the two are paired line against line, the shorter side padded with a dash; the last line is each side's total over the rows shown. One row expands at a time — expanding another collapses the one you had open — and clicking the open row again collapses it. A match imported before loadouts were recorded shows no gear rather than guessed gear; reprocessing it records the loadouts.

# Utility

- **Summary** — the first sub-tab: how many of each kind were thrown (flashes, smokes, HE, molotovs, decoys and the total) and how well they worked — flash success, enemies blinded and blind time per flash, blind kills, flash assists, HE damage per HE and the other per-nade effect measures. Its **Waste at death** group shows the list-price value of the utility each player still held when they died, by kind.
- **The throw log** — the **Utility throw log** sub-tab, the last of the three (after **Summary** and **Charts**). It holds the **Kind** and **Thrower** filters with a live *n of m grenades* count. The log is one summary row per round, showing the round's scoreline, its throw count and its kind mix. Clicking a row (or pressing Enter on it) expands it to that round's throws; several rounds can be open at once. Each throw shows its kind and thrower, then chips for how it was thrown: **left** (a full throw), **middle** or **right** (a lob) for the throw strength; **standing** or **crouching**; **jumping** when the thrower was in the air; **still**, **walking** or **running** for the thrower's speed; and, when they were moving, an arrow for the direction they moved in relative to where they were looking (up is forward, down is back, and the diagonals point between them). A chip only appears when the demo recorded that part of the throw. Then come the time into the round, damage, total blind time and affected players. **Detonation position** is the named zone where the grenade went off, and **Throw position** is the named zone the thrower threw from. The copy button beside the throw position copies the console commands that put you at that spot, facing the same way; they work with cheats enabled, such as on a local practice server. Each ▶ seeks to the throw, loops around it for five seconds either side, and follows the thrower. The filters narrow which throws count; there is no round selector.
- **Utility damage per round** — a bar per round, split by the team whose players threw the grenades. The bars are the match's stored values and do not follow the throw log's Kind and Thrower filters; the card hides itself only when the match has no damage to plot. Each round button under the card opens that round in the throw log, expanded, showing its HE and molotov throws.
- **Blind time per round** — the same bars for the total blind time each team's flashes applied (calculated from the demo's blind events); it hides itself too when the match has no blind time. Like the damage bars, it does not follow the throw log's filters.
- **Smokes thrown per round** — the same bars for the number of smokes each team threw in each round; it hides itself when the match has no smokes. Like the other two, it does not follow the throw log's filters. Each round button under it opens that round in the throw log, expanded, showing its smokes. The blind-time card's round buttons open that round's flashes the same way.

# Combat

- **Kill tags** — every detected kill, one row per kill, filtered through a **Kind** dropdown of checkboxes — **opening** / **trade** / **traded** / **untraded** (one kill can carry several; checked kinds combine as OR, so a kill matching any of them shows, and the closed dropdown states the current selection, reading **All kinds** whenever nothing narrows the list) and by a **Round** dropdown beside it — **All rounds** is selected by default, and each round option is labelled by its scoreline (**RD7 | 4-3**). Each row shows the round, the time in the round, its kind chips, the killer and victim, distance, and a ▶ that follows the *killer*. By default the **opening** kind is the one checked, so the list opens on the opening kills of every round; check or uncheck kinds to change it. Unchecking every kind shows all kills, so no kind filter applies.
- **Openings** — one row per player: opening attempt, success, death and traded-death rates, with each side's attempts and deaths in that side's colour.
- **Trades** — one row per player: trade opportunities, trade kills, trade success and attempt rates, traded deaths, the traded-death rate and trade involvement per round — every figure a stored metric, with the best value marked on the higher-is-better columns.
- **Duels** — the kill matrix: rows are killers, columns victims, and each cell is the stored kill count for that pair. The row totals are each killer's kills and the column totals are each victim's deaths.
- **Clutches** — the detected 1vN situations (found by counting who is still alive when a side drops to one player), with round, size, player, outcome, bomb state (shown only when a listed clutch has one); **won** and **lost** toggles choose which outcomes are listed (won is on and lost is off when the tab opens), and ▶ follows the lone player, looping from the solo player's first kill to their last, padded by five seconds (or the clutch's span when they had no kills). The bomb cell reads as a chip such as **bomb carried**. The section opens with team figures: **Clutches won** and **Clutch situations** as a pie per team, and **Clutch win %** as a ring per team.

# Positioning

The Positioning tab is the heatmap view. Pick a **Kind**, choose **Floor** (on multi-floor maps), narrow by **Team**, **Player**, **Side at round** and a
round range, then press **Generate** — heatmaps are computed on demand, and changing a control marks
the one on screen as needing a **Regenerate**. The filter controls sit on the map card itself,
The radar grows to fill the window height that is free below the card, keeping its shape, so it is as large as the window allows; the hint sits over its bottom-left corner and the buttons over its bottom-right corner, so the whole radar stays on screen. **Generate** waits there from the first open onward — beside
**Save image** and **Clear** once a heatmap exists (**Clear** drops the generated raster back to the pre-generate state) — with the round options labelled by their scoreline (**RD7 | 4-3**). The **Zones** toggle shows or hides outlines of the map's named places over the card, each with its name (a map whose zones have not been extracted says so — the radar and heatmap still work). Kinds are grouped as:

- **Overview** — Presence, Kills, Deaths, Damage and K/D.
- **Grenade thrown** — one per grenade type.
- **Grenade detonation** — one per grenade type.

The map carries a legend showing the value range the colours stand for (K/D is drawn on a
two-sided scale). With **Colorblind mode** on, the kills ramp runs from dark amber to pale cream. Once a heatmap is generated, **Save image** in the map card's corner writes
the picture — radar and heatmap together — to a file you choose. On kinds that carry event
rows, dragging a box over the map opens the replay filtered to what happened there, using exactly the box you drew. A single click opens the square around that cell, padded to the heatmap's reach. Presence has no event rows, so a click or drag on it opens nothing and says so, instead of pretending a selection did something. Changing **Floor** redraws the radar for that floor and clears the heatmap until you press **Regenerate**.

# Aim

The **Aim** tab has two sub-tabs. **Encounters** is one row per player, grouped by team, with the match's aim
figures: engagements, time to damage, time to kill, time to first shot, the median crosshair placement in degrees,
accuracy, counter-strafe rate, spray accuracy, and the spotted accuracy and spotted head accuracy (shots fired
inside an encounter window). The best value in each column is marked. **Weapons** is grouped by team, then player:
each player line expands to that player's weapons, grouped by weapon type and sorted by kills, grenades left out. Each weapon row shows damage, damage per round, kills, headshots, headshot %, shots, hits, accuracy, head accuracy, time to damage and time to kill.

# Trade kills

A death is **traded** when a living human teammate of the victim, within **1000 game units** (the default) of the
victim's death position at the moment of death, kills the killer within **5 seconds** (the default) after the death.
That teammate's kill is a **trade kill**. The two numbers are Analysis rules: the trade window and the
trade-opportunity distance can be changed in **Settings → Analysis rules**, and a change recalculates the numbers
that depend on them.

A teammate can also answer a death without ever being counted as an opportunity — too far from it, or with the
position of the death or of that teammate unknown. That kill counts as both a **trade kill** and an opportunity
of its own, so a player's trade rate can never exceed 100%.`,
  },
  {
    id: 'replay',
    title: 'The replay',
    blocks: `The replay is Spectra's 2D viewer: a radar map of the demo playing out in real time, no CS2
install required.

With **Colorblind mode** on, the map adds shapes and dashes to the colours: T players are diamonds and CT players circles, T tracers are dotted, grenade flight lines use long dashes for CT and short dots for T, a smoke cloud gets a CT or T label at its centre, a plain smoke circle gets a dashed outline for T, a defuse arc and a damaged door are dashed, T deaths get a diamond around their X, and kill-feed names carry a CT or T tag.

**Above** and **below** marks show where two floors overlap on one radar picture. A player, or a dropped item, standing on the upper floor of such a spot gets a ⊥ mark under it; one standing on the lower floor gets a T mark above it. The marks come from floors that players have stood on in any imported match on that map. Spectra learns them in the background, so more matches on a map can only add to them. They need your CS2 data to have been read: after you upgrade Spectra, read the CS2 data once (**Settings → CS2 data**) for the marks to appear. Where a spot has three or more floors, only the top and bottom ones are marked.

# Opening it

- **Watch replay** in a match header.
- Any ▶ or watch button in the analysis views, round details — an event-level drill loops five seconds either side of that event and often starts the camera following a specific player; a round-level one starts at the round's start and loops the round. The replay's own event feed does the same in place, without leaving the replay.
- A roster or scoreboard row click — opens the replay following that player.

Leaving the replay does not stop it: it collapses into a small dock in the bottom-right corner
and keeps its place. **Minimize** puts it back in the dock; the dock's **✕** closes it for good
(it reloads when reopened); the dock's own play/pause works without expanding. Theater mode
hides the top bar and the transport for a clean view.

# Top bar

**Close**, **Minimize** and **Theater** sit on the left, the round ribbon is in the middle (each round button is cut the same way as in the Economy curve, and the current round has a bold number and an accent outline), and the **?** help and the event-feed toggle are on the right. **Close** leaves the replay and unloads it. **Minimize** goes back to where you came from and keeps the replay in the dock.

# Transport

A full-width scrubber with event markers and the playhead time, then: play/pause, frame step,
**back / forward** (skip five seconds), **previous / next round**, playback speed (**0.25× to 8×**), **Skip freeze
time** (auto-jump the pre-round freeze during playback), a **Loop range** control (set from/to
times, toggle the loop, or loop five seconds either side of the playhead), camera mode, follow-player, UI overlay toggles, drop markers, volume, snapshot, clip
recording, and a keyboard-hints icon whose tooltip lists the keys.

# Camera

- **Smart** — keeps every player and the bomb on screen with smooth pan/zoom; dragging or wheeling takes over into Free.
- **Free** — fully manual.
- **Follow** — locks onto a player (pick from the list; \`1\`–\`9\` select, \`0\` picks, \`F\` toggles; dragging releases).

# On stage

Two columns of player cards (finished-CT left, finished-T right) show each player's health,
armour, dead/follow state, a speaking dot while voice plays, and — for the audio — a **mute
button per player** and a **team mute** (the team's button sits in its column's header, beside the team name). Toggle overlays individually: **Score/timer**, **Kill
feed**, **Chat** (the in-game chat rendered in the scene) and **Stage indicators**. **Drops**
Clicking a card follows that player, and clicking the followed player's card again releases the camera. **Drops** opens a popover with **Guns**, **Utility** and **Kits** checkboxes that show dropped weapons, utility and defuse kits on the map. All three are off by default.

# Volume popover

Each player's mute button, and each team's, opens a volume popover: a 0–100 voice-volume slider and a
mute toggle for that one player or team. Muting keeps the level, so unmuting returns to the slider's
setting. A player's level and their team's level multiply, so both apply to that player's voice. The
levels are **session-only**: they are not saved, so a reload starts every player and team back at 100.
The popover closes on a click outside it or on \`Escape\`.

# Team show and hide

Each team column has an **eye** button beside its volume control. A shown team is the default: its players
are drawn on the radar as usual. Hiding a team draws its players only while an enemy can see them, using
the shot-based encounter windows: a player is drawn while they are inside a window with an enemy. Hiding only
changes the radar: the Smart camera still frames every player, hidden or not. The setting is **session-only**
and is not saved.

# Smoke and fire lifetime

Each smoke or fire that is active on the radar carries a faint white timer inside its shape. The timer is a circle
centered on the effect that starts large enough to cover the whole shape and shrinks steadily as the effect's
remaining lifetime runs out. It never shows outside the smoke or fire, and it disappears exactly when the effect
does, including when a round ends early. A smoke or fire ends at the demo's recorded end when one was recorded: the
expiry pairing, and for a fire also the moment its last burning spot went out — when the demo carries both, the
earlier of the two wins. Where none was, the end is an estimate from the typical length of that effect (about 22 seconds for smoke; 5.5 seconds for
an incendiary and 7 seconds for a Molotov fire), so the timer on those is approximate. A fire draws the burning
areas the demo recorded for it, one footprint per burning spot, so ground a smoke has smothered stops showing
while the rest of the fire burns on; a fire without that recording draws as a plain circle instead. A smoke draws
the voxel cloud its own recorded simulation data describes — its footprint, its height, and the geometry it
refused to fill — and a smoke without that recording draws as a plain circle instead.

# Doors

Where a map has doors, the radar draws each one as a thin black line along the door at the angle the demo
actually had it — shut, swung open, or part-way through a swing — turning on its hinge while it moves.
That angle always comes from the demo: where the demo recorded none, the door stays at the closed
position it was placed in — and on a multi-level map each door draws on the floor it belongs to. A door the
demo shows destroyed (its entity removed mid-round) is not drawn until a door stands at its spot again or the
next round starts, when every door comes back. A door whose model the demo shows changed from its original one (the door is damaged) is
drawn as a yellow line instead of a black one (dashed in colorblind mode), until it is destroyed, its model goes back to the original, or the round restarts. A map with no
door data of its own draws no doors at all.

# Status rows

The bottom-right of the stage lists the controls that are not at their default, one row each, and nothing
when everything is at default: **Following <name>** while a player is followed; **loop: from–to** while a loop
is set; **skip freeze: on** while skip freeze is on; **camera: Free** while the camera is in Free (a Follow with no
player to follow shows **camera: Follow** instead; while a player is followed, the camera row is left out because the
follow row already says so); and a note when the match's map has no radar image or its name is unknown, and the stage falls back to a
plain grid. For a map your CS2 install does not offer, or one whose data is not read, the note is the same text as the match's content notice (see **Understanding a match**); otherwise it says the map has no radar image, or that the map name is unknown. Smart, the default camera, has no row. The rows are the **Stage indicators** overlay, so turning that
overlay off hides them. They are display only: change the controls themselves.

# Sound

The transport's volume button opens a popover with faders — **voice, guns, utility, C4, announcer, footsteps** — each
with its own mute (footsteps ship muted, at 80 % volume). The same faders live in Settings → Audio & voice and
survive restarts. Sound effects come from your own CS2 install; voice is decoded as the replay
plays and stays in sync, with no extra disk space. Some demo sources record no voice at all.

# Capturing

- **Snapshot** (\`S\`) saves a PNG of the current frame.
- **Record clip** records a WebM clip — the loop range if one is set, otherwise 10 seconds from the playhead. The clip is picture only unless voice is on, in which case the voice mix is recorded with it; guns and the other sound effects are not. A chip beside the button shows the clip's state: while it records, *recording · 3.2 / 10.0 s* counts the seconds captured against the clip's length; *encoding…* follows once the clip reaches its end, and *saving…* while the save dialog is open, each with a spinner. The record button waits until the clip is saved. An error there, such as a missing encoder, is shown in full. On Linux, WebM encoding needs the GStreamer \`gst-plugins-good\` package.

# The event feed

The rail on the right is the event browser for the match. One **Filters** toggle reveals
everything: a **Categories** multi-select (kills, deaths, round wins, round starts, bomb,
grenade throws/detonations/landings/bounces, dropped items, damage, flashes & blinds, joins &
leaves, buys, footsteps — round starts are on by default), then round range, player, side, start side, weapon,
distance range (**Dist**), **Headshots only** and a **Position** row where the world-space bounds are typed in
directly (minimum and maximum on each axis) or cleared, plus **saved filter presets** (save, apply,
delete, reset). The loaded feed exports as **CSV or JSON**. Selecting an event opens its detail
pane with the participants, a filter over its payload keys and a raw-JSON toggle. The row's play
button — and **Watch this event** in that pane — open a loop five seconds either side of the event and start playing from the beginning of that loop; **Hear around the
event** does the same with voice on.

# Keyboard shortcuts

| Key | Action | Key | Action |
|---|---|---|---|
| \`Space\` | play / pause | \`L\` | toggle loop |
| \`,\` \`.\` | speed down / up | \`F\` | toggle follow |
| \`←\` \`→\` | step one frame | \`1\`–\`9\`, \`0\` | select a player to follow (\`0\` is the tenth player, in a ten-player match only) |
| \`Shift\`+\`←\` \`→\` | step ~1 second | \`X\` | skip freeze time |
| \`[\` \`]\` | previous / next round | \`S\` | snapshot |

If a match has no replay data, the stage says so and offers **Go to Library** — running
**Re-parse** on the match in the Library is the fix.`,
  },
  {
    id: 'profiles',
    title: 'Profiles',
    blocks: `**Profiles** (sidebar) is the directory of every human player in your library — *click a row for
their profile* — with a search box, a live count, and sortable **Player / ADR / Last
import** columns, plus a **Matches** column. Every column sorts. Empty states say *No players yet* (with a pointer to importing) or *No players
match "…"*. The sidebar's **Profiles** tab opens this directory the first time you use it, then
takes you back to the last player you had open.

A player page opens with a back button (to wherever you came from), the player's name and Steam
id, and a player search box to jump to someone else. Below the header is a row of **tabs**: **Overview · Aim ·
Utility · Positioning · Combat · Economy · Others · Matches · Reports**. The tab you are on is kept in the address.
Some tabs hold sub-tabs, shown as a row under the tab bar. The profile is not one long scrolling page: each tab
shows only its own panels.

# Overview

- **Headline cards** — square name/value cards, in the same order for every player: **Kills per round**,
  **Deaths per round**, **K/D**, **ADR** (with its σ), **Win %**, **KAST**, **Opening success %** and **Clutch win %**.
  The Opening and Clutch cards open the **Combat** tab, and the Kills per round, Deaths per round, Win % and KAST cards
  scroll to the **Trend** panel. Each card shows a number, a yellow dot when there is no data for this player, a blue
  dot while a value is still being read or computed, or a red dot when it failed.
- **Trend** — any match-scope metric you have (ADR, KAST%, K/D, HS%, …) across the player's matches: search the metric
  picker for the one you want, then click a point to open that match. The Trend is the one panel that follows the
  profile's scope controls: **Matches** (last 30 by default, or all matches), **Map** and **Side** (Both, T or CT), with **Clear all**.
- **Sides** — a CT row and a T row with rounds, round win %, ADR, APR, KAST %, K/D, KPR and DPR.

# Aim

Two sub-tabs. **Encounters** holds the player's aim cards: time to damage, time to kill, time to first shot, crosshair
placement, accuracy, head accuracy, spray accuracy, spotted accuracy, spotted head accuracy and counter-strafe rate (the spotted figures
count shots fired inside an encounter window). Below the cards, a by-weapon table gives time to damage and time to kill for each weapon. **Weapons** holds the headshot and accuracy rates and the hit-location
share for each weapon.

# Utility

The player's career utility figures, in two groups, **Effect** and **Mistakes**: the rates, the per-flash and per-round
values, and the unused utility per round and per death. Counts are not shown.

# Positioning

The player's career heatmap on one map. The panel has its own map control; the profile's scope does not reach it.

# Combat

Three sub-tabs. **Openings** gives the career opening rates in a headline table and the opening rates match by match.
**Trades** gives the career trade figures, including the trade rate (see **Trade kills** under **Match analysis**).
**Clutches** gives one card per size, from 1v1 to 1v5, with the win rate and the number of situations. Below the cards, a list of the clutch situations (date, match, round, size and outcome) has **won** and **lost** toggles.

# Economy

One card per buy class, in the order pistol, eco, hero, force, full: the round win rate as a ring, with the round count under it. On a line of their own below them, three cards for the rounds the player played as the **favorite**, the **underdog** and in an **even** buy (the two sides' buy classes are equal): the round win rate as a ring, with the round count under it. A card with no such rounds shows no value, never 0%.

# Others

Two sub-tabs. **Teammates** lists the players the profile's player shared a team with, with the round win rate with and
without each one. **Opponents** lists the players faced, with the matchup K/D and the round win rate with and without
each one. The difference shown is one subtraction of two stored values.

# Matches

Three sub-tabs. **History** lists the matches, most recent first: import date (CS2 demos record no played time, so this is
when Spectra read the file), map, win or loss, score, starting side, K/D, ADR and KAST%. Click a row to open the match.
**Maps** gives matches, win rate, ADR, KPR, DPR, APR and K/D per map; click a row to open the Library filtered to that player and map.
**Records** shows the player's all-time records, each with the match that set it.

# Reports

The Reports tab on a profile produces the **Career report** for this player. See **Reports**.`,
  },
  {
    id: 'metric-builder',
    title: 'The metric Builder',
    blocks: `**Metric builder** (sidebar) is where numbers are defined. A **metric** is one number for one subject: a
player ("this player's trade rate"), a match or a team. Every metric carries its own written formula, and a
value is never invented: missing data shows as a yellow dot, never as a zero.

The **left column** lists every metric, grouped **Builtins / Custom / Plugins**. Above the list, the search box
and the **Filters** dropdown sit on one row; the dropdown groups **Origin** and **Type** (the metric's format).
Each row has an on/off switch and, for metrics you created, a trash button. Preview a metric from its editor. Each row
shows its format, its state, and a marker for built-in or plugin metrics. A switched-off metric is kept, with its
values, but is never computed; it shows the **disabled** state. You can switch a metric off only when no enabled
metric reads it and no component uses it, and you can switch one on only when every metric it reads is on. The switches are locked while a sweep is computing metrics. **New** starts a fresh metric, and **Running metrics** lists
the metrics being computed right now, each with its own **Cancel** (see *Cancelling a running metric*). Metrics
appear in their default order: there is no ordering dialog, pinning or hiding. A long list loads in pages, and **Load more** at its foot adds the next.

The **editor** on the right has:

- **Name** (the identifier other formulas reference), **Title** (the display label) and an optional **Short name**, thirty characters at most, for narrow columns.
- **Scope** is not a field you set. The binds in the statement decide it: a statement that reads \`:steam_id\` is a career (profile) metric, one value per player across their matches. Any other metric is a match metric. The preview says which one it is.
- **Format**: auto, int, float1, float2, percent or currency. **identity** is not offered here: it exists only as a filter, in the list's **Filters** dropdown under **Type**, which finds the metrics that name a player.
- **Doc**: the plain-language formula shown in the ⓘ beside the metric's title in the list. It is required; saving without it is refused.
- **Expression**: the statement itself. The live check reads *checking…*, then *Valid*, or the error and its byte position in your text.

The actions line at the bottom of the editor holds the validity indicator on the left, then **Preview**, then
**Save metric**. For a metric you created, a trash button deletes it. For a built-in you have edited, **Restore to
default** sits there too.

The editor heading carries the metric's state chip (*fresh*, *behind*, *processing*, *failed* or *no-data*) and a chip
that says whether it is built-in or a read-only plugin source. The button at the top right of the editor expands it to
the full window, and Escape collapses it.

**Raw SQL.** Every expression is one read-only SQL statement, and the save gate checks it. A write, a second statement,
a table a metric may not read, or a \`metric()\` reference to a metric that does not exist is refused, with the reason,
and nothing is saved. A \`metric()\` reference to a saved metric is allowed: it makes that metric a dependency, so a
change to it marks this one behind. The statement must return the columns \`subject_key\`, \`dim\` and \`value\`; any other
column is kept as extra detail. A NULL \`value\` shows as a yellow dot, never as zero. The binds decide the scope: \`:match_id\`
runs once per ready match, \`:steam_id\` once per human player, and \`:match_id\` with \`:round\` once per round. A statement can
also use **macros**, short names for larger pieces of SQL, which are expanded when the statement is checked. The
metric language chapter lists the tables, the checks and the macros.

**Preview** opens a full-screen view that the X or Escape closes, with the rows sorted highest value first. For a metric
you have saved and not changed since, it shows the stored values: the rows the screens read, with the match they come
from, or the career values of every player. Nothing is calculated for the preview. A statement you have not saved, or
have changed since saving, is refused with the message *previewing raw SQL isn't available yet; save the metric and its
values appear once it has run*, and the live check is what you have until you save it. Saving a metric with a changed statement marks its values
behind, and they are worked out again when a view next reads them.

**Save metric** stores it; the button reads *Saved* while nothing has changed.

When you open a metric, or save it, the expression is brought into the canonical layout: keywords in capitals and one
clause per line. Macros are left exactly as you wrote them.

**Built-in metrics are edited in place.** A built-in loads with a \`built-in\` chip. Change its **Expression** and **Save**
keeps the edit: the metric's numbers recompute with it. Its name, title and format stay as shipped, and an edited
built-in shows an *edited* chip. **Restore to default** discards the edit, brings the shipped expression back and
recomputes the numbers with it. You can still preview and reference built-ins. Plugin metrics carry a *read-only
source* chip; saving one stores a copy as your own metric.

A view shows what its component shows. The Match view's scoreboard, the profile cards and the Reports list each show
their default columns and cards in their default order. Nothing in the app pins, reorders or hides them: to change a
view, edit its component in the Component builder, or use one of your components as the view (see *The Component
builder*).

For the formula language itself (sources, scopes, references, macros, worked examples and every error message), see
the next section. The **?** in the view's header opens the same chapter.`,
  },
  {
    id: 'metric-cancel',
    title: 'Cancelling a running metric',
    blocks: `A metric is **running** while Spectra computes it: when you save a metric, and when a sweep
recomputes metrics after an import or a save. The Builder's **Running metrics** button opens the list of
metrics running right now, each with its own **Cancel**. The list refreshes while it is open; a metric
that finishes drops off it.

Cancelling stops that metric at once and writes **no new values** for it. With no current values, its state reads as *failed* with the
reason *cancelled*, in the list row and in the editor's state chip. Its earlier values, if any, stay in the store but are not
shown, because reads serve only current rows. A metric that builds on it cannot be worked out either: its reads report
that the metric it reads is held. Other metrics keep running.

A cancelled metric does **not** run again on its own — not after an import, and not when a metric it
depends on changes. It runs again only when you **save** it. That save clears the cancel, and the next
sweep computes it and the metrics that depend on it. Until then, its values stay absent: the cells that
would show it read as failed, never as an old number.
`,
  },
];

export const guideSectionsAfterManual = [
  {
    id: 'reports',
    title: 'Reports',
    blocks: `**Reports** builds a document from a match or from a player's career. It lives as a tab on every match
(where the target is that match), and the same page is reachable on its own with a match picker.

**Template & target** — pick one of the templates: **Match report** or **Career report** (plus any a plugin contributes);
each card shows its scope and its origin. A match report reads the match the tab belongs to, or the one the match picker above the
page holds. A career report reads one player: on a Player Profile's Reports tab that is the profile's player; on this
page you pick the player beside the template. A match's Reports tab offers only the match templates.

**Save report** renders the template's body and hands the document to the save dialog. It stays off until the target
is picked, and reads *Generating…* while the report renders. A failure shows in a banner above the templates. Reports are
Markdown, and the suggested filename is the template's name with the match id or the player's Steam id, ending in .md.

# Built-in reports

The two built-in templates are **Match report** and **Career report**. Each is a Markdown copy of the view it comes
from: each tab becomes a heading, each sub-tab a subheading, and each panel a table (or, on a profile, a summary line). Charts are left out, the
Positioning heatmaps are left out, and the Reports tab itself is left out. The Match report copies the match view
and the Career report copies the player's profile.`,
  },
  {
    id: 'reports-builder',
    title: 'The Reports builder',
    blocks: `**Reports builder** (sidebar) is where report templates are written. The templates a report is built from (the match
and career documents, plus any a plugin contributes) are picked in **Reports**; this view writes them.

The **left panel** lists every template: its title, then a **scope** chip (match or profile). A template that is built-in or from a plugin also shows a marker naming that; one of yours shows none.
**New** starts a fresh template. The search box matches titles, and the **Filters** dropdown, beside it, groups
**Origin** and **Scope**: uncheck a box to hide that kind of template. Click a row to load it into the editor;
for a template you created, the row carries a trash button that deletes it.

The **editor** has **Title**, **Scope** (**match**, one match, or **profile**, one player across all their matches) and the **Template body**: the document itself, written with
\`{{ … }}\` placeholders that fill in from the match or the player the report points at. To write your own from a
built-in, copy its body into a **New** template. **Save template** stores it as yours.

The bottom-right corner of the editor holds the preview controls, in order: **Preview target**, **Preview**, **Save template**.
The target is a match for the match scope, and a player for the profile scope. **Preview** renders the body
you are editing, unsaved, in a full-screen view that shows the document exactly as it would be written out, and the X or
Escape closes it. Nothing is chosen for you: Preview stays off until you pick a target.

**Inside the braces.** Every \`{{ … }}\` names one value by its path from the top of the data: \`{{.Match.Map}}\` is the
match's map, \`{{.Rounds}}\` the match's rounds. What sits at the top follows the template's **Scope**:

- **match**: \`{{.Match}}\` (the match itself: map, file, score, round count, duration, tick rate, import details), \`{{.CTName}}\` and \`{{.TName}}\` (the teams' display names), \`{{.Scoreboard}}\` (a row per player), \`{{.Rounds}}\` (a row per round), \`{{.Economy}}\` (each round's buys: equipment, money and loss bonus per side, buy class), \`{{.Clutches}}\` (round, player, size, outcome), \`{{.Utility}}\` (each throw: tick, thrower, kind, damage, flash, site), \`{{.Metrics}}\`, \`{{.GeneratedAt}}\` (when it rendered).
- **profile**: \`{{.Name}}\`, \`{{.SteamID}}\`, \`{{.Matches}}\` (the player's match history: imported time, map, win, score, start side, kills, deaths, ADR, KAST), \`{{.Metrics}}\` (the career values, by name: \`{{index .Metrics "career_adr"}}\`, a dash where a value is not current) and \`{{.GeneratedAt}}\`. A profile report covers one player across every match they played, so it needs no match.

To walk a list, \`{{range .Scoreboard}} … {{end}}\` loops it, and \`.\` becomes the row being printed (\`{{.Name}}\`, \`{{.Kills}}\`), with \`$\` still meaning the top of the data. \`{{.Metrics}}\` (match scope) is looked up rather than looped: it carries the stat values the built-ins print (ADR, HS%, KD, KDA, assists, openings, trades, best streak, enemies flashed) under each player's \`SteamID\`, a dash where a value is not current, fetched as \`{{index $.Metrics .SteamID}}\`. Number formatting (\`{{printf "%.1f" .DurationS}}\`) and value tests (\`{{if eq .Channel "all"}}\`) appear in the built-ins as well, and each built-in's body loads in the editor, so the templates are worked examples to copy from.

**Built-in templates are edited in place.** A built-in loads with a \`built-in\` chip. Change its **Template body** and **Save** keeps the edit: every report that uses the template shows it. Its title and scope stay as shipped. An edited built-in shows an *edited* chip, and **Restore to default** beside Save discards the edit and brings the shipped text back. You can still read and preview built-ins. Plugin templates carry a *read-only source* chip; saving one stores a copy as your own. Only your own templates can be deleted.`,
  },
  {
    id: 'component-builder',
    title: 'The Component builder',
    blocks: `**Component builder** (sidebar) is where components are written. A component is a small piece of a view that shows
figures from your matches: it reads the stored stats it asks for and shows them the way it is written. This view writes
and checks them; **Preview** shows one running as it would on a match or a player you choose.

The **left panel** lists the components. **Built-in** comes first: the components the app's views are made of, and the
example to copy from. Below it, **Yours** lists the components you saved, and **Plugins** lists the components that installed plugins supply. A plugin's component is read-only: change its name and save to keep your own copy. **New** starts an empty one, and the search
box filters by name. The **Filters** dropdown has two groups: **Origin** (built-in, custom, and one box for each installed plugin, which hides that plugin's components) and **View** (match view,
profile view and no view). Uncheck **no view** to hide the components that no view uses, or uncheck a view to hide the
components placed on it.

A component that a view uses wears a **match view** or **profile view** chip, in the list and in the editor's header.
The built-in components the app's views use by default wear theirs too, so a view that has not been changed shows its
chip from the start. A built-in wears a **built-in** chip, and an edited built-in wears an **edited** chip.

**Built-in components are edited in place.** Open one, change its source, and **Save** keeps the edit: it replaces the
shipped version wherever that component appears. **Restore to default** discards the edit and brings the shipped version
back. It sits beside **Use as my...**. A built-in's name stays as it is, and it can't be deleted.

New content fades and rises in across the app, as set in **Settings → Appearance → Animate new content**. In a component's markup, add \`data-no-animate\` to an element to leave it, and everything inside it, out of that.

The **editor** has the **Name** and the **Source** of the component. The button at the top right of the editor expands it
to the full window, and Escape collapses it. Under the source, the check reads **Valid** when the source is sound, or names
the line that needs fixing. **Save** stays off until the check passes, and reads *Saved* while nothing has changed. A name is at most 60
characters, must not be empty, and can't be the name of a built-in component.

**Preview** sits in the bottom-right corner of the editor, and opens the component as it would run, full screen. The X or
Escape closes it. It is available once the source checks out, and it keeps the last version that checked out while you
type, so a half-finished edit never blanks it. **Preview with** (**Match** or **Player**) sits beside it and chooses what
the component runs against. Nothing is chosen for you, so a component that reads a match shows its prompt until you pick
one.

Checking runs quietly as you type. Saving and loading the preview show their progress in the background-work indicator at
the bottom right, and **Cancel** appears beside **Save** while a check, a save or a preview load runs. **Cancel** stops it:
nothing is saved, and the editor shows *Cancelled. Nothing was written.* There is no time limit, and the rest of the screen keeps working while it runs.

When a component fails while it runs, its own box shows the error and the rest of the screen keeps working. **Try again**
redraws a component whose display failed, and the box's ✕ dismisses the error.

**Delete** removes one of yours: the red button in the editor, or the trash button on the row. A component that a view
uses can't be deleted until that view stops using it; the message names the view.

**Use as my...** sets a view to one component. The menu lists **Match View** and **Profile View**, and marks the view the
open component already shows. Choosing a view writes it. Choosing the view the component already shows removes it, and the
view goes back to its default. **Match View** replaces the tabs below the match header, and **Profile View** replaces the
profile's panels. The header and the warnings stay where they are. A component you have not saved yet
can't be used as a view; a built-in can.

What a component can use, its \`spectra\` helpers and display pieces, is listed in [Component helpers](#component-helpers).`,
  },
  {
    id: 'component-helpers',
    title: 'Component helpers',
    blocks: `**Component helpers** are what a component can use. Most of what a component needs arrives on the **\`spectra\`** prop, which every component receives, and on its **\`context\`** prop: the match, player and round it is mounted on, frozen, so read it but do not change it. A component can also import named helpers, described under **Imports** below. Built-in components use these same helpers, so their source is a worked example.

**Reading stored values and the library**

| Helper | What it does |
|---|---|
| \`spectra.metric(name, binds?)\` | The stored value of one saved metric. Resolves to \`{ name, doc, state, value, valueKey, error, rows }\`. \`state\` is \`fresh\` (stored and current), \`no-data\`, \`processing\`, \`failed\`, \`behind\` or \`not-applicable\` (the bind's scope does not fit the metric, such as a match bind on a player metric). A read with no match and no player to bind to fails. \`value\` is the number for the subject, and is \`null\` unless the state is \`fresh\`. When it is fresh, \`rows\` lists each subject as \`{ subject, dim, value, valueKey }\`. A failed read also rejects, and its error shows in the component's box. |
| \`spectra.readMetrics(names)\` | \`spectra.metric\` for each name at once. Resolves to a Map from name to read, in the order given. A failed read is its own \`failed\` state, and the others still arrive. |
| \`spectra.metricsByMatch(steamId, names, matchIds)\` | One player's values for several metrics across many matches, in one read. Resolves to a Map from each match id to a Map from metric name to that metric's read, the same shape as \`spectra.metric\`. |
| \`spectra.query(sql, binds?)\` | A live, read-only statement over the library, with no freshness: it reads now. Resolves to \`{ columns, rows }\`. A failed read rejects, and its error shows in the component's box. |

**Stored data.** These read the library directly and resolve to its rows: \`spectra.getMatch(matchId)\`, \`getScoreboard(matchId, sortKey, desc)\`, \`getRounds(matchId)\`, \`getClutches(matchId)\`, \`getKillTags(matchId, kind)\`, \`getHeatmap(matchId, kind, filter)\`, \`getHeatmapKD(matchId, filter)\`, \`getPlayerRefs(matchId)\`, \`getMetricValuesForMatch(matchId, ids)\`, \`getMetricComputeState(scope, id)\`, \`getProfile(steamId)\`, \`getProfileClutches(steamId)\`, \`getCareerTrend(steamId, metric, scope?)\`, \`getCareerHeatmap(steamId, window, map, side, kind, filter)\`, \`listMetrics()\`, \`listPlayers(query)\`, \`listMapNames()\`, \`listReportTemplates()\` and \`renderReport(templateId, matchId, steamId)\`. \`spectra.stateful\` has the same reads as slots: \`spectra.stateful.getMatch(matchId)\` returns at once a slot \`{ name, state, value, error, done }\`, with \`state\` pending until it settles to \`value\`, \`nodata\` or \`failed\`.

Three untracked variants draw a panel that fills in piece by piece, without holding its frame behind a spinner: \`spectra.metricAsReady\` and \`spectra.queryAsReady\` for one read, and \`spectra.readMetricsAsReady(names, onRead)\`, which calls \`onRead(name, read)\` as each read settles.

**Binds.** The \`binds\` argument is an object with \`match_id\`, \`steam_id\` and \`round\`, or with \`matchId\`, \`steamId\` and \`round\`. Left out, it takes the context's set. Given, it replaces that set as a whole, so a read given a steam id does not also take the context's match. Giving one bind twice, as \`matchId\` and \`match_id\`, is refused.

**Players**

- **\`spectra.isHuman(row)\`**: true unless the roster row is a bot. The row carries \`steamId\` or \`steam_id\`.
- **\`spectra.listedPlayers(rows)\`**: the list with the bots taken out, in order. Use it for any list of players.

**Loading and progress**

- **\`spectra.track(promise)\`**: returns the promise unchanged. It no longer holds the component's body, and **\`spectra.busy\`** is always false: the reads (\`spectra.metric\`, \`spectra.query\`, \`spectra.metricsByMatch\`) draw each piece as it arrives, with pending markers.
- **\`spectra.whileCurrent(run)\`**: for a load started in an effect. \`run\` receives \`isCurrent()\`, and a late result is dropped once the inputs change or the component unmounts.
- **\`spectra.liveMetrics({ onDone })\`**: a panel's metric progress and reload wiring. \`progress\`, \`frac(id)\`, \`stage(id)\` and \`chip(def)\` show the sweep. \`reload\` goes up each time a metric finishes, so an effect or a derived value that reads it fetches again. \`onDone\` runs on each finish.

- **\`spectra.loadThen(isCurrent, promise, apply, failed?)\`**: a panel load. \`apply\` takes the result while \`isCurrent()\` still holds, and a failure goes to \`failed\` (the frame banner when it is left out).
- **\`spectra.latestOnly()\`**: a runner for one kind of load. Create it once, then call \`run(promise, apply, fail?)\` for each load: only the newest result applies, so a slow earlier load cannot overwrite a later one.

**Interaction**

- **\`spectra.openRow(open, { ignore, enterOnly })\`**: spread onto a clickable row (\`<tr {...spectra.openRow(open)}>\`). A click, or Enter (and Space unless \`enterOnly\`), runs \`open\`. \`ignore\` is a selector for controls inside the row that must keep their own clicks and keys.
- **\`spectra.followPlayer(steamId, back?)\`**: opens the replay of the component's match, following this player. \`back\` is the route the replay returns to; the match when it is left out.
- **\`spectra.navigate(route)\`**: opens a view. The route is a hash such as \`#/match/…\`, or \`{ path, query }\`.
- **\`spectra.guard(fn)\`**: wraps an event or async handler, so its error goes to the component's box instead of being lost.
- **\`spectra.report(error)\`**: shows a failed load in the component's box, which the reader can dismiss. Use it for a failed read the component has no retry for.
- **\`spectra.loadForMatch(getMatchId, load, apply, failed?)\`**: the effect body of a load for the component's match: \`$effect(spectra.loadForMatch(() => context.matchId, load, apply))\`. \`apply\` takes the value while the load is still current, and a failure goes to the frame banner, unless \`failed\` takes it.
- **\`spectra.activateOnKey(fn, { enterOnly })\`**: makes a clickable row work from the keyboard. \`onkeydown={spectra.activateOnKey(open)}\` runs \`open\` on Enter, and on Space unless \`enterOnly\` is set.
- **\`spectra.Child\`**: mounts another named component inside this one: \`<spectra.Child name="…" props={…} />\`. The child receives this component's context and has its own error box. Nesting has a fixed depth limit.

**Display**

- **\`spectra.fmtMetric(value, format)\`**: the text of a stored value, in the metric's format (\`int\`, \`float1\`, \`float2\`, \`percent\`, \`currency\`). A \`percent\` is a 0 to 1 fraction. The \`identity\` format names a player: \`fmtMetric(value, \'identity\', steamId, resolveName)\`.
- **\`spectra.metricPresentation(state, row, unitHasRows)\`**: maps a read onto what a cell shows, as a value or a dot: blue while a value is being calculated, yellow for no data, red when the calculation failed. \`ui.MetricCell\` takes its result.
- **\`spectra.dash\`**: the one dash a missing value shows.
- **\`spectra.ui\`**: the shared display pieces, used as \`<spectra.ui.StatCard …>\`.

| Piece | What it shows | Props |
|---|---|---|
| \`ui.ErrorBanner\` | An error line, with an optional Retry and an optional dismiss | \`onretry\`, \`retryLabel\`, \`ondismiss\`, \`dismissLabel\`, children |
| \`ui.EmptyNote\` | A muted note for an empty state | children |
| \`ui.EmptyTableRow\` | The one row a table shows when it has nothing to list (a red dot for a failed metric, or the text) | \`colspan\`, \`empty\`, \`text\` |
| \`ui.LoadBox\` | The loading shell: holds its height while a load runs, and shows a spinner over the content | \`busy\`, \`name\`, \`key\`, \`tag\`, \`class\`, children |
| \`ui.MetricCell\` | A metric's cell | \`pres\`, \`format\` |
| \`ui.MetricTd\` | A numeric table cell for one stored value | \`pres\`, \`format\`, \`title\`, \`cls\` |
| \`ui.PendingDot\` | The marker for a read with no value to show: a small dot, blue while the read is in flight | \`box\`, \`tone\` (\`pending\`, \`nodata\`, \`failed\` or \`na\`) |
| \`ui.Slot\` | One value from one read: the value when fresh, otherwise the matching dot | \`read\`, \`format\`, \`fallback\`, \`failed\`, \`box\` |
| \`ui.RetryButton\` | The button beside a failed read, to load it again | \`onretry\`, \`label\` |
| \`ui.SortTh\` | A sortable table header cell (the view keeps its sort state) | \`label\`, \`cls\`, \`title\`, \`active\`, \`desc\`, \`ariaSort\`, \`onclick\` |
| \`ui.WinnerCell\` | A round's winning team, as a chip | \`name\`, \`team\`, \`winner\`, \`title\` |
| \`ui.StatCard\` | A labelled figure, with an optional sub-line | \`label\`, \`labelTitle\`, \`value\`, \`sub\`, \`title\`, \`cls\`, \`subCls\`, \`badge\`, \`onclick\`, and the \`subSlot\` and \`valueSlot\` slots |
| \`ui.StatusChip\` | A status chip, with optional progress | \`status\`, \`progress\`, \`stage\`, \`block\`, \`detail\`, \`title\` |

Chips are lowercase: a chip's text shows in lowercase because the global \`chip\` class sets it. A chip whose text is a name or a code, such as a team, keeps its case when its markup adds the \`keep-case\` class. Plugin components get both through the same classes.

Other helpers: \`spectra.openMatch(matchId)\` and \`spectra.openPlayer(steamId)\` open a match or a player's profile; \`spectra.fmtDate(d)\` and \`spectra.fmtDuration(seconds)\` format a timestamp and a span. \`spectra.onMetricDone(callback)\` runs the callback each time a metric finishes and returns an unsubscribe. \`spectra.saveText(filename, mime, text)\` and \`spectra.saveCanvasPNG(canvas, filename)\` save through the native save dialog, and resolve to an empty string when the user cancels. \`spectra.freeDemoCopy(matchId)\` frees Spectra's own copy of a match's demo, the one write a component can make.

**Imports.** A component can import named helpers from \`'spectra/helpers'\`: the number formatters (\`fmt1\`, \`fmtInt\`, \`fmtMoney\`, \`fmtMs\`, …), the route and replay helpers (\`matchPath\`, \`openReplay\`, \`replayHash\`, …), the display pieces as components (\`ErrorBanner\`, \`EmptyNote\`, \`EmptyTableRow\`, \`StatCard\`, \`CardPile\`, \`RateRing\`, \`MetricStatCard\`, …), the progressive-read helpers (\`progressive\`, \`unitAsReady\`, \`readMetrics\`, \`readMetricsAsReady\`), \`listedPlayers\`, \`errText\`, \`fill\` and the strings catalog as \`S\`. Besides these, it can import the public Svelte modules (\`svelte\`, \`svelte/store\`, \`svelte/motion\`, \`svelte/transition\`, \`svelte/easing\`, \`svelte/animate\`, \`svelte/events\`, \`svelte/reactivity\`), and nothing else: the save gate refuses any other import, and refuses a name the helper list does not have.

The source editor completes these names as you type: type \`spectra.\` for the helpers, \`spectra.ui.\` for the pieces, \`context.\` for its fields, and \`import {\` for the names a helper import accepts.`,
  },
  {
    id: 'sql-console',
    title: 'SQL console',
    blocks: `**SQL console** (sidebar) is a read-only query window over your whole library, for when you want the data on your own
terms. It is read-only by construction: the statement runs on a separate read-only connection, one statement at a time,
and writes and multi-statement scripts are rejected before they run.

- **Schema** (left): every table with its note. Expand one to see its columns and types, and click a column name to insert it into your statement.
- **Statement**: the editor, with the name, description and **Save** fields for keeping the statement. **Save** stays off until the statement has text, and it needs a name and a description. **Run** (or **Ctrl/Cmd+Enter**) runs it. A statement that runs for more than a moment shows a *running* chip with a spinner in the header, and the seconds it has taken. The stated limits are *rows cap 5,000 · timeout 5 s · read-only*. A statement with parameters (\`?\` or \`:name\`) is refused with *this statement has parameters — replace them with values*: the console is never given values, so write them into the statement yourself.
- **Results**: **Run** opens them full screen. The view shows the query time, the row count, and a *truncated* chip when the row cap was hit. The grid pages through every returned row, with a footer that names the rows on screen and **Prev** and **Next** to step through them. **Export** saves every returned row as **JSON** or **CSV**, from this view. The X or Escape closes it. A failed run shows its error in the Statement card and opens no results.
- **Saved queries**: the queries you have saved, 50 at a time. Click one to load it, with its name and description, back into the statement. The ✕ beside a query deletes it, and **Load more** at the foot of the list adds the next page.
- **History (last 50)**: the statements you have run, newest first. Click a line to load it into the statement with the name and description cleared, so you can name it afresh. The ✕ beside a line drops that one line, and **Clear** drops them all.`,
  },
  {
    id: 'settings',
    title: 'Settings',
    blocks: `**Settings** (bottom of the sidebar), section by section:

- **About** — the Spectra icon, the version and a one-line description, and **Check for Updates…**, which checks GitHub Releases for a newer version and opens the **Software update** dialog with the result.
- **Appearance** — **Animate new content** comes first: **Match system** (the default) fades new pages, panels and rows in as they arrive unless the system asks for reduced motion, and **On** and **Off** override that. Below it, in order: the theme (**Match system** (the default), **Dark** or **Light**: Match system follows your system's dark or light setting and changes with it; Dark and Light also write their colour rule into **Custom CSS**, and Match system removes that rule), **Colorblind mode** (**On** / **Off**: it swaps the colours for ones easier to tell apart, adds shapes, patterns and labels across the app, the replay and heatmaps, and writes its colour rules into **Custom CSS**; **Off** removes them) and the **UI scale** (small / medium / large — the whole UI scales). Each of these also writes its rule into **Custom CSS**, and clicking it again replaces that rule. All apply immediately and are remembered.
- **Audio & voice** — a **Run audio self-test** that checks Spectra can open your audio device, and the same volume faders the replay uses (voice, guns, utility, C4, announcer and footsteps; they stay in sync). Each fader has a **mute** button beside it, and that sets how every replay starts: footsteps start muted, the others unmuted, unless you change them here. The **Volume** popover in a replay mutes that replay only and does not change these settings. Sound effects are extracted from your local CS2 install; voice is decoded as the replay plays.
- **Analysis rules** — the thresholds that decide Spectra's analysis: **Trade window (seconds)**, **Trade-opportunity distance (units)** and the **loadout** definitions — **T Force**, **CT Force**, **T Full** and **CT Full**. Each loadout card shows that definition's equipment, what it costs one player, and what five of them come to (the two figures are separate: a per-player value is not the team threshold), plus whether the definition is **Saved** or **Unsaved** — an edit you accepted but have not applied yet. **Edit** on a card opens the loadout editor: the gear grouped as primary weapons, secondary weapons, armor, grenades and utility, and Miscellaneous (the defuse kit and the zeus) — and only equipment the edited side can buy is offered, sorted by price from highest to lowest under each heading. Primary, secondary and armor are single choices: picking one replaces the one already there, and clicking the choice again clears it, so an empty slot stays legal. Grenades stay multi-select (a player carries at most four in total, at most two of them flashbangs — the flashbang has a stepper for its count — and one of every other kind): once four are picked the remaining grenades are shown but cannot be picked, with the reason on the tile. Equipment already saved stays in the selection even where the side filter would no longer offer it — it simply cannot be picked again. Live totals sit under the gear — one player's loadout and the team-of-five threshold — and **Cancel** closes the editor without a change. **Accept** keeps the definition on its card as **Unsaved** — nothing is applied yet, and a card you leave untouched stays **Saved**. A definition whose Full value would fall below its Force value — or whose Force value would rise above its Full — is refused, naming the side to fix. **Save rules** applies them all at once: it stores the trade window and distance together with every **Unsaved** loadout in one step and, when a rule actually changed, recomputes the matches behind the new rules in the background — their numbers refresh as each match finishes, so there is no manual re-run step. Saved metrics are worked out again where they read what the changed rule decides: a metric that reads the trade window, the trade-opportunity distance or the buy thresholds is recalculated, together with the metrics built on it, while a metric over facts the rule leaves alone keeps its value. If the dollar values are missing, Spectra has not read your Counter-Strike 2 data yet — **Read CS2 data** in the CS2 data section supplies the equipment prices.
- **Import dirs** — add folders (**Add folder…**), remove one with its **Remove** button, **Reset to defaults** (on once your list differs from the defaults), and the **Copy demos into Spectra's data folder** toggle (on by default — see **Importing demos**).
- **Data** — where your database, matches folder and demo copies live (with the copy count and total size), the parser version, and **Free all demo copies**. It stays off while an import runs or when there are no copies; while the copies are being removed, its button shows a spinner and *Freeing…*. Matches keep everything they saved; Re-parse then needs your original file.
- **Background work** — **Parallel work**: how many heavy background tasks (imports, rules re-runs, asset extraction) run at once. 1 = one at a time; the default and maximum are this machine's parallelism, and a change applies to work already queued. **Memory headroom**: how much system memory must stay free before those tasks are allowed to start — in MB, default one gigabyte, 0 = never wait. While memory is at or below it, work waits instead of starting (nothing is cancelled or failed) and starts on its own as soon as memory frees; the background-work indicator shows "System memory low" while work is held back. A rules re-run waits its turn in the same indicator: a match that is waiting shows as **queued**, and a long queue is one line, not one line per match. When the last match of a re-run is analyzed, the indicator shows **updating profiles** while the player profiles are rebuilt from every match.
- **CS2 data** — detects your Counter-Strike 2 install (its path, or *not found*) and shows one **Status** for all of the CS2 data: **Ready**, **Missing** (then read it again) or **Reading…** while it is being read. Import needs all of it. **Maps** is the map list: one line with the count selected, which expands to the Active Duty and other maps (with *data* on each map that has data). Active Duty maps are on by default, and so are maps already read; a map you turn off keeps its data, and the change applies at the next read. **Choose folder…** points Spectra at the install, and **Read CS2 data** reads all of it; it stays off until an install is found. Safe to re-run; worth re-running after a CS2 update.
- **Plugins** — **Build plugin…** opens a dialog where you name the plugin (its id derives from the name), pick your own metrics, report templates and components into it (type to search, click to add a chip — built-ins and installed plugin content stay with their source) and **Save plugin** writes the file — \`spectra-plugin.json\` by default — that you can hand to someone else. **Browse…** picks the plugin's \`spectra-plugin.json\` file (install takes that file — never a folder), and **Install from path** installs the file showing (its button shows a spinner and *Installing…* until the install finishes); enable, disable and remove them (**Remove** asks first, and deletes the plugin's bundle from disk). They contribute metrics, report templates and components on the next list — no restart. A plugin change marks the metric values it affects as behind, and they are worked out again when a view next reads them: a re-enabled plugin's numbers come back on that read, and a metric of yours that read a plugin metric you removed reports the missing reference instead of keeping its old numbers. The panel's own warning stands: install only bundles you built or got from someone you trust; there is no auto-update.
- **Custom CSS** — a stylesheet layered on the base theme and **UI scale**. Edits apply as you type; the presets in **Appearance** write their rules into it, and clicking a preset again replaces that rule. **Reset overrides** empties the editor. Your theme, **UI scale** and **Colorblind mode** choices stay as they are, and with colorblind mode **On** its rules are written back at once, so the editor still matches the setting. Everything is remembered.
`,
  },
];
