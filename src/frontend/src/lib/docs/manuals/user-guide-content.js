// The user guide's written sections — ONE export per guide TAB.
// user-guide.js registers them (the metric-language chapter composed into
// the metric-builder tab), and ITS registration order is the tab order the
// popup's strip renders; this file's layout is only where the prose lives.
//
// Copy is content: a claim here must match the code. Section ids are the
// lockstep contract and never move with a tab: they are pinned by
// docsregistry.test.js, docslockstep.test.js and the app's help links; a
// new section needs the pinned per-tab order and count updated in the same
// change.
export const overviewSections = [
  {
    id: 'introduction',
    title: 'Introduction',
    blocks: `Spectra is an **offline Counter-Strike 2 demo viewer and match analysis tool**. It runs on your
computer. There is no account, no sign-in, no upload and no subscription, and your demos and match data
stay on your machine.

Spectra is built around one loop: **import a demo, watch it, learn from it.**

The sidebar takes you around:

- **Library**: every match you have imported. Start here.
- **Match**: the match you have open. Opening any Library row takes you to it.
- **Profiles**: every player in your library, with a career page for each.
- **Maps**: every map in your library, with a page for each.
- **Help**: opens this guide. It sits just above Settings, and the \`?\` buttons in most view headers open the section for that view.
- **Settings**: at the bottom of the sidebar.
- **Power-user tabs**: the code button above Help opens a folder with the Reports builder, Component builder, Metric builder, Analysis primitives and SQL console. You can ignore these until you want to customize Spectra or query your data directly.

Reports is a tab on every match and every player profile, and it is also a page of its own.

The guide floats over the screen, so your work stays where it was behind it. The tabs across the top open one
part of the guide at a time, and the contents list on the left shows the sections of the tab you have open.
The search box marks matches in the text: press \`Enter\` for the next match and \`Shift+Enter\` for the
previous one. When the matches in one tab run out, the search carries on in the next tab that has them.

Spectra needs the network for two things only. When it starts, it checks GitHub for a newer version. After
an import, it fetches the profile picture of each new player from Steam's community site, at most once a day
per player. You can also check for an update yourself from **Settings → About**.`,
  },
  {
    id: 'getting-started',
    title: 'Getting started',
    blocks: `**1. Read your CS2 data once.** The first time Spectra opens, it asks to read your Counter-Strike 2
install. Import, the replay and the analysis all need this data. Click **Read CS2 data** and wait. The window is called CS2 data and has two tabs, **CS2 data** and **High-res radars** (the second appears once a map has been read). The first tab lists
each map and each step with its progress and the time left. It stays open and cannot be closed while the read runs. When the data is ready the window stays open with the finished list and two buttons: **Done** goes on to the app, and **Back** returns to the window to change the maps or to render high-res radars. Nothing closes the window by itself. Nothing is uploaded, and no Valve assets
ship with Spectra.

- If Spectra cannot find CS2, click **Choose folder…** and point it at your install.
- **High-res radars** is the second tab of the CS2 data window. Its **Render** buttons make the sharper pictures and its resolution choice applies to them; the read and folder buttons are on the **CS2 data** tab. While a render runs, the **CS2 data** tab is unavailable, and while a read runs, **High-res radars** is.
- **Retry** appears only when Spectra could not check your install. It runs the check again.
- Spectra reads defuse maps only. The Active Duty maps are on by default. Use the **Maps: N selected** button here or in the
  CS2 data window (**Settings → CS2 data → Open CS2 data**) to turn other maps on or off. A map you turn off keeps its data but stops being refreshed.
- **Read CS2 data** always draws each selected map with the game's own radar image, enlarged. It never draws the sharper pictures, so a read is quick.
- **High-res radars** lists every map you have read. **Render** makes a sharper picture of one map, drawn from the game's 3D data. It is sharper when you zoom in. It takes about one to three minutes per map at FHD, longer at higher resolutions, and needs about 4 GB of free memory. Maps render one after the other, and you can queue more while one renders. A waiting map can be taken out with **Cancel**. A size is offered only where it is finer than the map's game radar; otherwise the map says so. The **Resolution** choice (SD to 4K) applies to the next render, and you can pick it before you start.
- A rendered map keeps its game radar too. **Render again** makes the picture again, for example after a CS2 update. Spectra does not check whether a render is out of date, and nothing deletes a render.
- **Settings → Appearance → Use high-res radar when available** picks which picture Spectra shows. It is on by default, so a map with a render shows the render in replay, heatmaps, zones and exports. Turn it off to show the game's own radar everywhere. Nothing is deleted either way, and the change applies at once.
- Read the CS2 data again after each CS2 update. It is safe to repeat. The screen also opens
  by itself after a Spectra update, when some map data was read by an older version of Spectra; **Read CS2 data**
  brings it up to date; then **Done** closes the screen.
- A read waits for the demo imports that are already running. The window says **Waiting for running imports to finish**, and the time left starts when that wait ends. No new import starts while the read runs. A second read cannot start while one runs, and a read cannot start while a video export is open; the window says so and nothing changes.

- **Export data** in **Settings → CS2 data** saves all the extracted CS2 data as one zip file. It holds the maps you have read (their radars, high-res renders and map shapes, with the data that belongs to them), the icons, the sounds and the weapon data. It does not hold your matches, demos, player pictures or settings.
- **Import data** reads such a zip and replaces the maps it holds; the other maps stay. To set up another machine, export on one and import on the other, in **Settings → CS2 data** or on the first-start screen, where **Import data** sits beside **Read CS2 data**, so a new machine need not read the game files. Use a zip only on your own machines. While a zip is written or read, the CS2 data window and the Settings card list its steps and how far each has got: an export checks the files and writes the zip; an import checks the zip, unpacks it and then saves the new data.
- After a CS2 update, read the CS2 data again on each machine. A zip holds the data as it was read, so export again after that read.

**2. Import a demo.** See **Importing demos** below.

**3. Open a match and press Watch replay.** See **Understanding a match** and **The replay**.

**Updates.** Spectra checks for a new version when it starts. When one is available, a **Software update**
dialog shows its release notes:

- **Install** downloads the update and checks it. **Restart now** then finishes the update.
- **Later** keeps your version and asks again next time.
- **Skip this version** stops offering that release.
- **Cancel** stops a download and keeps the release on offer.

To check on demand, use **Settings → About → Check for Updates…**. It opens the same dialog, and it tells you
when you are up to date. Development builds do not check for updates.`,
  },
  {
    id: 'importing-demos',
    title: 'Importing demos',
    blocks: `Spectra reads \`.dem\` and \`.dem.zst\` demo files. Other file types are refused.

# Three ways to import

- **Import…** on the Library header. Pick one demo or several.
- **Drag and drop** files onto the Library.
- **Import dirs**: folders you choose in **Settings → Import dirs**. The Library's **Demos from your import dirs**
  panel lists the demos found there, each with its own **Import** button. Refresh rescans the folders. Spectra
  looks in subfolders up to four levels deep, skips hidden folders and empty files, reads at most 500 files, and
  leaves out demos already in your library. By default the folders are your Downloads folder and CS2's replay
  folder, where the game saves downloaded matches.

# What happens during an import

Each import is one row in the Library, from the moment you start it until it is ready. The row stays in place
while it moves through its steps. Imports run in the background, so you can keep working. The progress bar
covers the whole import and only moves forward.

- **Remove** takes a queued import out of line. **Cancel** stops one that is running.
- Only one Spectra can use a data folder at a time. If you start Spectra while another copy is open, a message says it is already running and the new copy closes without changing anything.
- **Settings → Background work → Parallel work** sets how many heavy tasks (imports, asset extraction) run at once. Rule re-runs are light work and run one at a time; only a re-run that rebuilds visibility uses these slots.

If an import fails, the file and the reason appear under **Recent import problems**, at the top of the Library.

# Duplicates

Spectra compares the contents of each file. A demo you already have is reported as *already imported*, even if
it has a different name or was downloaded again.

# Your files

Spectra never changes or deletes your original demo files. Its own copy is what it can remove.

- By default Spectra keeps a copy of every imported demo, so **Re-parse** still works if your original moves or
  is deleted. You can turn this off in **Settings → Import dirs** with **Copy demos into Spectra's data folder**.
  With it off, Re-parse needs your original file to still be there.
- **Free copy** on a Library row asks first, then deletes that match's copy. The match keeps its data and its replay.
- **Settings → Data → Free all demo copies** deletes every copy. It asks first and reports the space freed. It is
  unavailable while an import is running. Matches keep their data, and Re-parse then needs your originals.
- Each file in the **Demos from your import dirs** panel also has **Delete from disk**. It asks first and
  deletes that one file.`,
  },
];

export const librarySections = [
  {
    id: 'library',
    title: 'Summary',
    blocks: `The Library lists every match you have imported. It is the hub for the match views. Click a row
whose status is **ready** to open that match. Rows that are still importing, or that failed, do not open.

When the library is empty, the Library says *No matches yet* and points to **Import…** and drag and drop.`,
  },
  {
    id: 'library-table',
    title: 'The table',
    blocks: `- **Map**, with the map's icon once Spectra has extracted it.
- **Matchup**: the two team names. Until a row has finished importing once, this shows the demo's file name.
- **W Score** and **L Score**: the winner's and the loser's score, in the team colours.
- **Rounds**, **Duration**, **Size**, **Imported** (the date Spectra read the file) and **Status**.

Click a column header to sort by Map, W Score, L Score, Rounds, Duration, Size, Imported or Status.`,
  },
  {
    id: 'library-filtering',
    title: 'Filtering',
    blocks: `- **Map**: type a map name, such as \`de_mirage\`, or pick a suggestion.
- **Player**: any player in your library.

The two filters combine. **Clear filters** resets both. **Load more** adds the next page of rows.`,
  },
  {
    id: 'library-actions',
    title: 'Status and actions',
    blocks: `The **Status** column shows **ready**, **failed** (hover for the reason), or **queued** or **parsing** with a
progress bar and the current step. Each row offers the actions that fit its state:

- **Cancel** or **Remove**, while an import or re-parse is running.
- **Re-parse** reads the demo again, from Spectra's copy if it has one, or from your original file if not. Use it
  when a match has no replay data.
- **Free copy**, when Spectra has a copy of the demo, deletes that copy after you confirm.
- **Delete** removes the match's data after you confirm. The confirm also lists any pinned throws from the match, which
  are deleted with it. The confirm also says how many notes the match has: they are deleted with it, unless another copy of the same demo still holds them (then they stay with that copy). If Spectra has a copy of the demo, a second prompt offers to delete that copy as well. Your
  original file is never touched.`,
  },
  {
    id: 'library-problems',
    title: 'Recent import problems',
    blocks: `This panel lists imports and re-parses that failed or were cancelled, with the reason. Dismiss it and it stays
hidden until something new goes wrong. A problem also leaves the list once a later attempt succeeds.`,
  },
];

export const matchSections = [
  {
    id: 'understanding-a-match',
    title: 'Understanding a match',
    blocks: `A match opens from any Library row, or from the **Match** tab in the sidebar, which returns you to the last
match you had open.

# The header

The two team names and the final score, then **Watch replay**, which opens the replay. The header also shows
the map, the match length, the patch and the status. If the import produced warnings, an **Import warnings**
panel lists them and can be dismissed.

If the demo uses a map, firearm or grenade that Spectra cannot fully read, a red panel titled **This match has
content Spectra doesn't know** says what is missing.

# Team colours

Each team keeps its colour for the whole match: lime or magenta. The team that finished on the CT side is lime.
Player and team names in the match tabs use their team's colour. The CT and T colours appear only on the side
chips, side columns and bars, to show which side a team was on that round.

# Reading a value

A number that is not there shows a coloured dot instead:

- **Yellow**: no data for this player.
- **Grey**: the value is still being worked out. The dot pulses while it loads.
- **Red**: the calculation failed. Hover over the dot to read why. A match whose analysis failed reads red
with *analysis failed — reprocess this match*: only reprocessing that match works its values out again.

# The tabs

**Overview · Scoreboard · Rounds · Economy · Combat · Utility · Positioning · Aim · Communication · Reports.**

Some tabs have sub-tabs in a row under the tab bar. Each tab remembers its own sub-tab for the match while the app
is open. The tab you are on stays with you: open a round, the replay or a player's profile from a tab, go back,
and you return to that tab. Each tab is covered in **Match analysis**.

# Overview

Five player cards show the players whose stats stand out most across the match. Each card shows the two stats
where that player stands out most, with a bar comparing it to the best in the lobby. The player's name opens
their profile. Below the cards, the two rosters show each player's K/D/A and ADR.

# Scoreboard

One row per human player, grouped by team under a header with the team's name and score. Columns:

name, kills, deaths, assists, damage, utility damage, ADR, KAST %, HS %, K/D, KDA, plus-minus, multi-kill
counts (2K to 5K), Entry %, opening kills, opening deaths, opening plus-minus, trade kills and best streak.

- The **Side** filter shows both sides, T only, or CT only. Under a side, each figure is for that side alone.
- The table opens sorted by kills. Click a header to sort, and click it again to reverse the order.
- The best value in each column is marked.
- Click a row to open the replay following that player. Click the name to open their profile.

# Rounds

One row per round. Each row shows the winner, how the round ended, its duration, the bomb site, the MVP, the
first kill, the kill count and the score after the round. A round runs from its start to the tick before the next round starts, and the last round runs to the end of the demo. Its duration is measured the same way. The **▶** watches the round in the replay.

Click a row, or press Enter on it, to expand it. The expanded row shows the kill feed — each kill's killer and
victim zone — and the bomb timeline. Each event has its own **▶** to watch it. A dash means the demo does not
record that fact, such as a bomb site for a round that had none.

The **Events** sub-tab shows the damage each player dealt in each round, one row per round. Click a
cell to open that round in **Summary**.

# Changing a view

The Scoreboard and Rounds tables are components. To change their columns or layout, open them in the
**Component builder**. **Restore to default** brings back the shipped layout.`,
  },
  {
    id: 'match-analysis',
    title: 'Match analysis',
    blocks: `The analysis tabs of a match hold the detail. Each calculated figure explains its formula when you hover over
it, and a column header with a dotted underline has its definition on hover. A dashed **inferred** chip marks a
value Spectra worked out from the demo rather than read from it.

# Terms

- **Opening kill**: the first kill of a round. An **opening death** is the first death of a round.
- **Trade**: when your teammate dies, you kill the enemy who killed them, soon after. The rule is below.
- **Clutch**: a situation where you are the last player alive on your side against one or more enemies, such as
  a 1v2. A clutch is won if your side wins the round.
- **ADR**: average damage per round.
- **KAST**: the share of rounds in which a player got a kill, an assist, survived, or died in a way a teammate
  traded.
- **Buy types**: **Pistol** (the first round of each half), **Eco** (saving money), **Force** (a partial loadout),
  **Full buy** (a full loadout) and **Hero** (one player buys a full loadout while the team as a whole does not
  buy up). Each buy type's card shows its exact rule in its tooltip. The Force and Full thresholds are set in
  **Analysis primitives → Parameters**.
- **Favorite**, **underdog** and **even**: the team whose buy type is higher than its opponent's is the
  favorite that round. The lower one is the underdog. Two equal buy types make an even round.

# Economy

- **Curve** shows equipment value or team net worth per round, one line per team. Click a point, or a round in the strip beneath, to open that round in **Rounds**.
- **Summary** has one card per buy type. Each team's win rate is a bar. Beneath it, the same card shows each team's win rate as favorite, underdog and even.
- **Rounds** has one row per round: the winner, each team's buy type, its side (CT or T), its loss bonus, and its deaths, shown as skulls. Click a round to see every player's loadout, with each team's equipment value.

The **loss bonus** is the money a team gets after losing. Each loss raises it by $500, to a maximum of $3,400. Each
win lowers it by one step. Losing a pistol round pays $1,900.

# Utility

- **Summary** counts each kind of grenade thrown, and how well each kind worked: flash success, enemies blinded, blind time per flash, HE damage and the other effect measures. **Waste at death** shows the value of the utility each player still held when they died.
- **Charts** show the utility damage, blind time and smokes thrown in each round, one bar per team. Each round links to the throws behind it — click a bar or a round in the ribbon beneath.
- **Thrown** lists every throw. It has **Kind** and **Thrower** filters and a count of the grenades that match them.

Each round in the throw log is one summary row showing the score, the number of throws and the mix of kinds.
Click it, or press Enter, to expand it. Each throw shows:

- **Throw strength**: **left** (a full-power throw), **middle** (in between) or **right** (a lob).
- **Stance**: **standing** or **crouching**.
- **jumping**, when the thrower was in the air.
- **Movement**: **still**, **walking** or **running**.
- **Direction**, shown as an arrow, when the thrower was moving. Up is forward, down is back, and the diagonals fall between them.

A chip appears only when the demo recorded that part of the throw. Each throw also shows its time in the round,
its damage, its blind time and the players it affected.

- **Throw position** is the named zone the thrower threw from. **Detonation position** is the zone where the grenade went off.
- The copy button next to the throw position copies console commands that put you at the same spot and facing the same way. CS2 accepts them only with cheats enabled.
- Each **▶** jumps the replay to that throw, five seconds either side, following the thrower.

# Combat

- **Kill tags** lists every detected kill. The **Kind** dropdown filters by **opening**, **trade**, **traded** and **untraded**. A kill matching any checked kind is listed. The **Round** dropdown filters by round. The list opens with only the opening kills checked. Each row's **▶** follows the killer. Each row also shows the zone the killer was in and the zone the victim was in. When the match's stored kill tags are out of date, a grey pulsing dot with **Out of date** on hover sits beside the filters.
- **Openings** has one row per player: how often they took an opening duel, won it, died in it, and were traded after dying in it.
- **Trades** has one row per player: trade opportunities, trade kills, trade success, traded deaths and how often they traded.
- **Duels** is a matrix. Rows are killers and columns are victims. Each cell is the number of kills for that pair. Row totals are each player's kills, and column totals are each player's deaths.
- **Clutches** lists the clutch situations. The **won** and **lost** toggles choose which outcomes are listed; **won** is on when the tab opens. Each **▶** follows the lone player through the clutch. The section opens with the team figures: clutches won, and each team's clutch win %.

# Trades

A death is **traded** when a living teammate of the victim kills the killer within **5 seconds** of the death,
and that teammate was within **1000 game units** of where the victim died. That teammate's kill is a
**trade kill**. Both values are set in **Analysis primitives → Parameters**. Changing them recalculates
the numbers that depend on them.

# Positioning

The Positioning tab has two sub-tabs: **Heatmaps** and **Zones**.

**Heatmaps** shows heatmaps of where players were, what they did, and where they threw grenades.

- Pick a **Kind**, **Floor** (on multi-floor maps), **Team**, **Player**, **Side at round** and a round range.
- Press **Generate**. Changing a control marks the heatmap as out of date; press **Regenerate** to update it.
- **Save image** writes the radar and heatmap to a file. **Clear** removes the heatmap.
- **Zones** shows or hides the outlines and names of the map's named places.
- Drag a box on the radar (or click a cell) to list the events inside it in a table. Each row leads with a **Replay**
  button that opens the replay at that event, and shows the match as the two teams and their score, the map and the
  import date, the round, the players as killer and victim, the weapon or grenade with its throw details, and each of
  their places and zones. Presence has no events, so it cannot be listed. The table pages through the selection and
  says how many rows it holds in all.

**Zones** draws the map's zones on a radar, like the heatmap does, each zone coloured by its figure for the chosen
**Kind** — the same kinds the heatmap offers, below — and labelled with its name and that figure. It takes the same
controls as the heatmap: **Side at round**, **Team**, **Player** and a round range (**Rounds from**, **Rounds to**).
Pick a **Player** for that player's own figure, or leave it on **All players** for the match's total across every
player. A zone with no figure is outlined only and labelled with a dash. On a multi-floor map a **Floor** selector
picks the floor the figures are counted on. Press **Generate**. Changing a control, or a change to the zone set,
marks the figures as out of date; press **Regenerate** to update them. **Save image** writes the radar and the zones
to a file. **Clear** removes the figures. Clicking a zone lists the events inside it, in the same table as a heatmap box: the events the zone's own figure counts, for the kind and filters you chose.

Scroll the mouse wheel over a radar to zoom in and out, and hold the middle mouse button and drag to move it around —
both the heatmap radar and the zones radar pan and zoom this way.

The kinds are grouped as:

- **Overview**: Presence, Kills, Deaths, Damage and K/D.
- **Grenade thrown**: one for each grenade type, such as *Flash Thrown*.
- **Grenade detonation**: one for each grenade type, such as *Flash Detonation*.

The grenade types are HE, Flash, Smoke, Fire (Molotov and Incendiary together) and Decoy.

On a kind with events, drag a box over the map, or click a cell, to list the events inside that area. Presence has no
events, so clicking it does nothing.

# Aim

The **Encounters** sub-tab has one row per player, grouped by team: engagements, time to damage, time to kill,
time to first shot, crosshair placement, accuracy, head accuracy, spray accuracy, spotted accuracy, spotted head
accuracy, and counter-strafe rate (how often the player stopped moving before taking a shot). The best value in each column is marked.

The **Weapons** sub-tab groups each player's weapons by weapon type, sorted by kills. Each row shows damage,
kills, headshots, shots, hits, accuracy and the time to damage and time to kill. Grenades are left out. Click a
player's row to open its weapon list.

# Communication

The **Communication** tab shows the voice talk of each player, one row per player, grouped by team. Talk time is
the seconds a player spoke, and talk time per round divides it by the rounds the player was in, with the CT and T
rounds apart. Share of team talk is the player's talk as a share of their own team's talk. Call-outs are the separate
stretches of speech, and call-out length is their average length. Talking over teammates is the share of call-outs that
started while a teammate was already talking in the same round. Freeze-time talk is the seconds a player spoke in
segments that start before the round's freeze time ends; after-death talk is the seconds spoken once the player was
dead in the round, to the end of the round. Neither is shown on the Positioning heatmaps or zones. No measure here is
better or worse when it is higher.

A demo with no voice, or with encrypted voice and no key, shows one sentence in place of the table. A demo with no
voice does not prove that nobody spoke, so no talk is shown for it.`,
  },
  {
    id: 'replay',
    title: 'The replay',
    blocks: `The replay plays a demo back on a radar map in real time. It needs no CS2 install.

# Opening it

- **Watch replay** in a match header.
- A **▶** or watch button in an analysis view. An event opens five seconds either side of it and often follows a player. A round opens at the round's start and loops the whole round, from its start to the tick before the next round starts. The last round loops to the end of the demo.
- Clicking a row in a roster or scoreboard opens the replay following that player.

Leaving the replay does not stop it. If you go to another view with **Minimize**, it shrinks into a dock in the
bottom-right corner and stays there over every view, where it keeps its place. If you leave through a top-level
tab instead, the replay stays loaded and paused, and coming back restores the same playhead.
The dock's **✕** closes the replay, and it reloads when you open it again.

The dock has its own play button, the time in the same **R | MM:SS / MM:SS** form, a scrubber, and **−** and **+**
buttons that change its size in three steps: the default size, a middle size, and twice the default size. The size lasts
only for this session. Hover over the video in the dock to see a full-screen icon, and click the video to expand the replay.

# Top bar

**Close** leaves the replay and unloads it. **Minimize** goes back to where you came from and keeps the replay in
the dock. **Theater** hides the top bar and the transport for a clean view. The round ribbon sits in the middle,
with the current round outlined. **?** and the event-feed toggle are on the right.

In theater mode the picture spans the full width of the screen. The player cards float over it, vertically
centred, and the smart camera keeps players clear of them. The exit button stays on top, so you can always leave.

# Transport

- A scrubber with event markers and the playhead time, shown as **R<round> | MM:SS / MM:SS**. While a loop is on, tick marks below the scrubber show its start and end.
- Play and pause, frame step, back and forward five seconds, previous and next round.
- Speed from 0.25× to 8×.
- **Skip freeze time** jumps over the pre-round freeze during playback. Your choice is remembered.
- **Loop range**: set a start and an end, or loop five seconds either side of the playhead. With skip freeze time on, freeze time does not count toward those five seconds, so a loop started on a round's first live tick covers that round's first 10 seconds.
- Clicking **Loop** while a loop is on turns it off. While it is off, the same button opens the loop range.
- Camera mode, follow player, overlays, markers, volume, snapshot and a keyboard shortcut list.

# Camera

- **Smart** keeps every player and the bomb on screen. Panning or scrolling switches to Free.
- **Free** is fully manual.
- **Follow** locks onto one player. Pick the player from the list. Panning releases the camera.
- The camera button shows a video-camera icon. Its tooltip names the current mode.

# On stage

Two columns of player cards show each player's health, armor, whether they are dead or followed, and a dot while
they are speaking. Click a card to follow that player. Click the followed player's card again to release the camera.

- **Mute** on each player and on each team. The team's mute sits in its column header.
- **Overlays**: the eye button opens one popover with two sections.
  - **UI** shows or hides **Score/timer**, **Kill feed**, **Chat**, **Stage indicators** and **Player trails**. The score/timer
    also shows each team's alive count in a box beside it, one on each side. Stage indicators shows the replay's controls that are not at their default.
    By default only Score/timer and Kill feed are on. Chat, Stage indicators and Player trails start off.
    The eye button shows a closed, highlighted eye only when every UI row is off.
  - **Drops** shows dropped **Guns**, **Utility** and **Kits**. All are off by default.
  - The overlay, trail and skip-freeze choices are remembered.
- The eye button on each team hides that team on the radar except when an enemy can see its players. The camera still frames everyone.

Mutes and team hiding last only for this replay. They are not saved.

# Sound

The volume button in the transport opens faders for **voice**, **guns**, **utility**, **C4**, **announcer**,
**footsteps** and **drops**. Footsteps and drops start muted. The same faders are in **Settings → Audio & voice**, and they are saved.
Drops are the sounds of items landing on the floor (weapons, utility and kits); they are positioned in the world, so they fade with distance when off-screen sound is on.
Sound effects come from your CS2 install. Voice is decoded as the replay plays. Some demos have no voice.

After a bomb is planted, the bomb countdown plays CS2's default bomb music, timed so it ends on the explosion. Seeking
into the countdown starts the music partway through. Pausing, seeking away, a defuse or the end of the round stops it.
The music follows the **announcer** fader and its mute.

# Smoke, fire and doors

Smoke and fire show as active until the demo says they ended. When the demo has no end time, Spectra estimates it
from the usual length of that effect. Doors are drawn at the angle the demo recorded.

# Floors

On maps where two floors overlap, the radar marks which floor a player is on. Spectra learns these markers from
the matches you import. After you upgrade Spectra, read your CS2 data once to show them.

# Capturing

- **Snapshot** (\`S\`) saves a PNG of the current frame.

# Export video

**Export video** sits beside **Snapshot** in the transport. It renders the chosen part of the replay to an MP4 file (H.264 video, AAC audio). Spectra draws each frame itself, so the file does not depend on what your screen shows while it plays. The popup asks for its own settings. They start from the loop range, or from the whole round when no loop is set, and they do not copy your live replay settings.

- **Resolution** is SD (720x480), HD (1280x720), FHD (1920x1080), QHD (2560x1440) or 4K UHD (3840x2160), and **Frame rate** is 30, 60 or 90 frames per second. The default is FHD at 60. Sizes and frame rates that this PC's video encoder cannot make are greyed out. At 1080p and larger, the same moment has the same framing with more detail. If the map's high-res radar is less detailed than the chosen resolution, a note says it may look soft when zoomed in; render the map at a higher resolution in the CS2 data window (**Settings → CS2 data → Open CS2 data**).
- **Bitrate** is Low (half), Standard or High (double), with the resulting video rate shown beside each. It sets the target size of the video stream: more bits mean more detail and a larger file. Standard is the default, and it does not change how the encoder works.
- **Encoder quality** is Best or Faster. Best takes longer to make the file and keeps more detail; Faster finishes sooner with less detail, at the same bitrate. Best is the default.
- **Interval** is a start and an end tick. The loop range fills them when one is set; otherwise the round does.
- **Speed** is 0.25× to 8×. **Skip freeze time** and **Player cards** are on by default. The cards are drawn in the same style as theater mode.
- **Camera** is Smart, Free or Follow. Follow asks for a player slot from 0 to 9.
- **Overlays** are **Score and timer**, **Kill feed**, **Chat** and **Player trails**. Score and kill feed are on by default; chat and trails are off.
- **Audio** has a spatial setting, **Off** or **Attenuated**, and a volume and mute for voice, guns, utility, C4, announcer, footsteps and drops. Footsteps and drops start muted.
- **Notes** is **Leave out** or **Show as callouts**. With callouts, the replay stops on each of your notes' moments (notes from other people are not in the video) and holds for the duration you choose (3, 5, 8 or 12 seconds; the same for every note). The held frame shows the note's text, its marks and its pictures, in a panel on the right; a long note or many pictures are drawn smaller to fit, not cut off. During a hold the video has no game sound, and the game then carries on from the moment. The length line shows how much of the video the holds take.

**Start** asks where to save the file. The export then runs in the background as a heavy job. It takes one of the app's heavy-work slots, so it waits while another heavy job holds them. A progress line appears on every view, with its frame count while it renders. **Cancel** stops the export and removes the partial file. The output is MP4 only.

# Notes

Notes are short written remarks on a moment of a match, with optional marks drawn on the radar. Open the notes panel with the **Notes** button at the top right of the replay. It lists the match's notes in order. Each row shows the moment as the round and its clock, or as **Warmup**, **Freeze time, round N** or **After round N** when the moment falls there. The row shows the first line of the note, cut short with an ellipsis when it runs past the panel's width. Its counts of marks, pictures and voice notes sit on a line under the text, when it has any. A note with marks and no text shows **Marks only**. **Edit note** and **Delete note** are at the top right of each of your rows, side by side, with the delete in red, and they stay in the same place when the row is selected.

Select a row to jump the replay to that moment. The replay pauses there and shows the whole note, with its pictures and then its voice notes below them. Its marks are drawn on the radar while the replay rests on the moment. Playing the replay, or moving away from the moment, clears them. Each note also shows as a diamond on the timeline, and clicking the diamond does what selecting its row does.

**Add note** pauses the replay at the current moment and opens the editor. The editor stacks its parts: the text; the **Draw on the map** button, full width; **Add image** and **Voice note** side by side; then **Cancel** and **Save** side by side. If that moment already has a note, the panel asks first: **Edit note** opens the one there, and **Add another note here** writes a second. Type the text and press **Save**, or Ctrl+Enter. **Cancel**, or Escape, drops the text. A draft you have not saved stays put while you visit other views.

**Draw on the map** is in the editor. It works once the replay is paused on the note's moment: press it to turn on draw mode, then pick a tool and one of the six colours. The tools are square buttons in two rows of four, each showing the mark it makes: **Line**, **Arrow**, **Number** and **Letter**, then **Cross**, **Triangle**, **Square** and **Circle**. The icons take the colour you pick. Drag on the radar to draw a line or a shape; a number or a letter is one click, and takes the next unused one. **Delete mark**, under the grid, removes the mark under the pointer. Below the colours, three icon buttons are **Undo**, **Redo** and **Clear marks**, and they work on the note's marks for this editing session; Ctrl+Z, Ctrl+Shift+Z and Ctrl+Y do the same. Middle-drag pans the radar, and the mouse wheel still zooms; a left drag always draws, Shift included. Escape leaves draw mode and keeps the editor. Playing the replay, or moving off the note's moment, also leaves draw mode. The marks belong to the note: **Save** writes them with the text, and **Cancel** discards them. A note can hold marks and no text. The marks stay where you drew them when you zoom or pan, and the high-visibility setting changes only how they look.

The first note you save asks for a nickname, once. The nickname signs the notes you write, and the panel shows it as **Signed as**. Press **Change** beside it to use another. **Delete note** asks you to confirm, then removes the note and its marks.

A note can carry any number of images. Choose **Add image** in the editor, or paste one from the clipboard into the text. PNG, JPEG and WebP images are accepted, up to 20 MB and 25 megapixels; an animated image or an SVG is refused, and the panel says why. The image is saved as a copy with its metadata removed, scaled so its longest side is at most 2560 pixels. A resting note shows its images, and clicking one opens it full screen, on its own, with an X in the top right corner. The editor's pictures open the same way. The X or Escape closes it and leaves the replay as it was.

**Voice note** in the editor records from your input device. Press it, speak, and press **Stop recording**. While it records, the editor shows the elapsed time and a level meter, and **Discard recording** drops it. A note can hold any number of voice notes, and each one shows a row with a play button, its progress as 00:01 / 00:07 (where it is, and its length), and the nickname of who recorded it. The button turns into pause while the note plays, and the progress moves on while it plays. Your notes show these rows in the editor, and a resting note and another person's note show them under the pictures, so you can hear them. Playback starts only when you press a play button. Playing the replay stops a note that is playing, and so does closing the editor, switching match or quitting. Starting the replay also ends a recording. Voice notes are kept with the note: they go into an exported notes file and come back on import, and a video export does not include them.

**Pause at notes** is the button beside skip freeze time in the bottom control group. It is on by default and remembered. While the replay plays forward, it stops on each note's moment and shows the note: the note's marks are drawn on the radar, and if the notes panel is closed it opens for that stop. Press play to carry on to the next note. Another person's notes stop the replay too. A note that falls inside a skipped freeze time still stops. Turn it off and playback passes notes without stopping. If a stop opened a closed panel, that panel closes again when you resume from the stop, unless you showed or hid the panel yourself in the meantime, or a note is being edited or drawn. Selecting a row or a diamond still jumps to the note and shows it either way. The replay does not stop at notes while it is docked in the mini player, and a video export never pauses at notes. In theater mode the panel is hidden, so a stop there shows only the marks.

Notes are kept with the match's demo, so every copy of the same demo shows the same notes. A match that cannot hold notes says so. Re-parse it in the Library to make it able to hold them.

Notes from another person, imported from their file (see **Import** below), show in the same list as yours, in tick order. Each of their rows carries **From** and their nickname. Their notes are read only: you cannot edit them, draw on them or add to their set. Above the list, each set has its heading **Notes from** their nickname **(read only)** and a **Delete these notes** button, which removes that person's notes on this match after a confirmation. Two files from people with the same nickname are two separate sets, each with its own heading and button.

**Export notes** at the foot of the panel writes your own notes on the match to one file you choose, with the extension .spectra-annot. Notes from other people are not included. The file holds each note's moment, text, marks and pictures, and it stays usable after the demo is deleted. It is disabled while the match has no notes.

**Import** beside **Add note** in the notes panel reads a file made by **Export notes**, for the match loaded in the replay. Spectra checks the whole file first and changes nothing until you confirm. The preview says whose notes they are, how many notes and pictures they hold, and what the import will do. A file is imported only when it is newer than the notes of that annotator already stored for the same match; an older or equal file is refused and nothing changes. A file made from a different match is refused with a message, and nothing is kept. Each other person's set can be removed from the replay: its heading row's **Delete these notes** button removes that set (every note of that person on the demo) after a confirmation. Your own notes are removed one by one with each note's trash button. A note's pictures stay for a day after their note is removed, then go.

# Keyboard shortcuts

| Key | Action | Key | Action |
|---|---|---|---|
| \`Space\` | play / pause | \`L\` | toggle loop |
| \`,\` \`.\` | speed down / up | \`F\` | toggle follow |
| \`←\` \`→\` | step one frame | \`1\`–\`9\`, \`0\` | select a player to follow (\`0\` is the tenth player, in a ten-player match only) |
| \`Shift\`+\`←\` \`→\` | step about one second | \`X\` | skip freeze time |
| \`[\` \`]\` | previous / next round | \`S\` | snapshot |

If a match has no replay data, the stage says so and offers **Go to Library**. Run **Re-parse** on the match in the Library to fix it.`,
  },
  {
    id: 'reports',
    title: 'Reports',
    blocks: `**Reports** turns a match, a map or a player's career into a document. It is a tab on every match, a tab on a
map's page, and a tab on every player's profile.

- **Report template**: each tab offers the templates for what it shows. A match's Reports tab offers only match templates, a map page's Reports tab only map templates, and a player's profile only career templates. A plugin's template shows on the tab of its scope.
- **Subject**: a match report covers that match, a map report covers that map, and a career report covers that player.
- **Save report** asks where to save the document. It writes Markdown, with a suggested file name that ends in \`.md\`. The button stays off until there is a match, a map or a player to cover, and it reads *Generating…* while the report is made.
- **Out of date**: while the analysis behind the match, map or player is still catching up, the report — and the Reports builder's preview of it — refuses to render and says its data is out of date. Try again once it is ready.
- **Analysis failed**: a match report whose match failed analysis refuses too and says to reprocess that match; **Reprocess** it in the Library to clear it. A map or career report does not refuse when one match among many has failed — it renders the rest, and reads that match's figures only while they are current.

# Built-in reports

The **Match report**, **Map report** and **Career report** are Markdown copies of the view they come from. Each tab becomes a
heading, each sub-tab a subheading, and each panel a table. Charts, heatmaps and the Reports tab itself are left out.`,
  },
];

export const profilesSections = [
  {
    id: 'profiles',
    title: 'Summary',
    blocks: `**Profiles** in the sidebar lists every human player in your library. Use the search box to find someone.
Click a row to open that player's profile. Each row shows the player's profile picture beside the name. The columns are sortable **Player / Matches played / Last import**.

A profile opens with a back button, the player's name and Steam ID, and a search box to jump to someone else. A row
of tabs sits below the header: **Overview · Aim · Utility · Positioning · Combat · Economy · Others · Communication · Matches · Reports**.
**Communication** is a card pile of the player's talk across the matches with readable voice, all time: talk per round (in all rounds, and on CT and on T), freeze-time talk per round, after-death talk per round, share of team talk, call-outs per round, call-out length and talking over teammates. A line above it reads how many of the player's matches had readable voice.
Each tab shows its own panels, and the address records the tab you are on. Tabs with more than one panel have
sub-tabs in a row under the tab; each tab remembers its own sub-tab for the player while the app is open.

The scope controls above the panels pick the matches the Trend panel uses: the last 10, 30, 50 or 100 matches, or
all of them; a map; and a side (both, T or CT). **Clear all** resets them.`,
  },
  {
    id: 'profile-overview',
    title: 'Overview',
    blocks: `- **Headline cards** show the same figures for every player, in the same order: kills per round, deaths per round,
  K/D, ADR, win %, KAST, opening success % and clutch win %. The opening and clutch cards open the **Combat** tab.
  The kills, deaths, win and KAST cards scroll to the **Trend** panel.
- **Trend** plots any match-scope metric across the player's matches, such as ADR, KAST % or HS %. Click a point to open that match.
- **Sides** has one row for CT and one for T: rounds, round win %, ADR, APR, KAST %, K/D, KPR and DPR.`,
  },
  {
    id: 'profile-aim',
    title: 'Aim',
    blocks: `- **Speed** shows the speed cards — time to damage, time to kill and time to first shot — then
  time to damage and time to kill for each weapon in a table, with more rows loaded on request.
- **Accuracy** shows the accuracy cards — crosshair placement, accuracy, head accuracy, spotted accuracy,
  spotted head accuracy and counter-strafe rate — then the headshot and accuracy rates, and each weapon's share
  of hits by body location, for every weapon, with more rows loaded on request.`,
  },
  {
    id: 'profile-utility',
    title: 'Utility',
    blocks: `Two groups: **Effect**, with the rates and per-flash and per-round values, and **Mistakes**, with the unused utility
per round and per death.`,
  },
  {
    id: 'profile-positioning',
    title: 'Positioning',
    blocks: `This tab has two sub-tabs: **Heatmaps** and **Zones**.

**Heatmaps** is the player's career heatmap on one map. This panel has its own map control. A drag on the radar (or a click on a cell)
lists the events inside that region across the player's matches on the map, in a table of the same rows as the
heatmap's selection list: a **Replay** button per row, the match as the two teams and their score, the map and the
import date, the round, the event, the players as killer and victim, and each of their places and zones. The list pages
through the selection and says how many rows it holds in all.

**Zones** draws the map's zones on a radar, each zone coloured by the player's own career figure for the chosen
**Kind** — the same kinds the heatmap offers — and labelled with its name and that figure. It takes the same map
control, because a career zone figure belongs to the map it was recorded on, and it waits until a map is picked,
plus the same **Side at round** control the career heatmap carries. A zone with no figure is outlined only and
labelled with a dash. On a multi-floor map a **Floor** selector picks the floor the figures are counted on. Press
**Generate**. Changing a control, or a change to the zone set, marks the figures as out of date; press
**Regenerate** to update them. **Save image** writes the radar and the zones to a file. **Clear** removes the
figures.

Scroll the mouse wheel over a radar to zoom in and out, and hold the middle mouse button and drag to move it around —
both the heatmap radar and the zones radar pan and zoom this way.`,
  },
  {
    id: 'profile-combat',
    title: 'Combat',
    blocks: `- **Openings**: the career opening rates as cards, and the opening rates match by match.
- **Trades**: the career trade figures, including the trade rate.
- **Clutches**: one card per size, from 1v1 to 1v5, with the win rate and the number of situations. Below them, a list of the clutch situations with **won** and **lost** toggles.`,
  },
  {
    id: 'profile-economy',
    title: 'Economy',
    blocks: `One card per buy type, in the order pistol, eco, hero, force, full: the round win rate, shown as a ring, with
the number of rounds under it. Below them, three cards for the rounds the player was the **favorite**, the
**underdog** or in an **even** round.`,
  },
  {
    id: 'profile-others',
    title: 'Others',
    blocks: `- **Teammates**: the players the profile's player shared a team with, and the round win rate with and without each one.
- **Opponents**: the players faced, with the matchup K/D and the round win rate with and without each one.`,
  },
  {
    id: 'profile-matches',
    title: 'Matches',
    blocks: `- **History**: matches, most recent first, with the match as the two teams and their score, the map, the import date, K/D, ADR and KAST %. Click a row to open the match, and the map cell to open that map's page. CS2 demos do not record when a match was played, so the date is when Spectra read the file.
- **Maps**: matches, win rate, ADR, KPR, DPR, APR and K/D on each map. Click a row to open the Library filtered to that player and map.
- **Records**: the player's all-time records, each with the score line of the match that set it, that map's page link and the import date.`,
  },
  {
    id: 'profile-reports',
    title: 'Reports',
    blocks: `The **Reports** tab makes the **Career report** for this player. See **Reports**.`,
  },
];

export const mapsSections = [
  {
    id: 'maps',
    title: 'Summary',
    blocks: `**Maps** in the sidebar lists every map in your library. Click a map to open its page. The list shows each
map as a square tile, four to a row, with the last row centred: its logo when Spectra has extracted it from your CS2
install (the name alone when it has not), its name, and its match and round counts. Each tile carries that map's own
loading-screen art from your CS2 install, blurred and dimmed behind the logo and name; a map without that art shows the
plain tile. The list has every map you have extracted from your CS2 install and every map you have a match on. A map
with no match is a disabled tile, marked "No matches on this map", until you import a match on it.

A map page opens with a back button to the list, then the map's logo and name, and the tabs **Overview**, **Economy**,
**Player Advantage**, **Positioning**, **Communication** and **Reports**. Every statistic on the page pools the ready matches on that map across your library, and each
card shows the rounds (or plants) it is drawn from beside its value. A percent ring draws its share on the 0 to 100
scale, and the CT and T rings are coloured in the CT and T colours.

**Communication** is a card pile of the map's talk across its ready matches with readable voice: talk per round (in all rounds, on CT and on T), freeze-time talk per round, after-death talk per round, call-outs per round, call-out length and talking over teammates. A map has no single player or team to take a share of, so it has no share-of-team-talk card. A line above it reads how many of the map's matches had readable voice.

The page remembers the tab you are on while the app is open.`,
  },
  {
    id: 'map-overview',
    title: 'Overview',
    blocks: `**Overview** and **Economy** are tabs of cards, each row of cards under its own centred heading.

**Overview** holds:

- the matches, the rounds and the average round time;
- the CT and T round win rates;
- how rounds ended, one card per reason;
- the bomb: **A Plant** and **B Plant** are each site's share of the planted bombs, and **A Defuse** and **B Defuse** are
  the share of the rounds planted at that site whose bomb was defused.`,
  },
  {
    id: 'map-economy',
    title: 'Economy',
    blocks: `**Economy** holds:

- the win rate of each buy class, for CT and for T, pistol rounds included;
- the favourite and the underdog win rates, judged by the buy classes of both sides of a round (a side whose buy class
  ties the other side's is in neither card).

A round with no known winner is not counted.`,
  },
  {
    id: 'map-xvy',
    title: 'XvY',
    blocks: `**XvY** is one grid: the T alive players down the rows and the CT alive players across the columns. Each cell's share is
the rounds CT won from that state, with the rounds that reached it, and the cell's fill runs from the T colour (0%) to
the CT colour (100%). A round reaches a state at the freeze end and after each kill. The grid has no 0 CT column, since
the last CT death always ends the round as a T win.`,
  },
  {
    id: 'map-positioning',
    title: 'Positioning',
    blocks: `**Positioning** has two sub-tabs: **Heatmaps** and **Zones**.

**Heatmaps** draws the map's raster over those matches. Pick the side and the kind of event. A drag on the radar (or a
click on a cell) lists the events inside that region across the matches, with the same table the **Positioning** tab of a
match shows: a **Replay** button per row, the match as the two teams and their score, the map and the import date, the
round, the players as killer and victim, the
weapon or grenade, and each of their places and zones. The list pages through the selection and says how many rows it
holds in all.

**Zones** draws the map's zones on a radar, each zone coloured by its figure pooled over the map's matches and every
player for the chosen **Kind** — the same kinds the heatmap offers — and labelled with its name and that figure. It
takes the same **Side at round** control the map heatmap carries. A zone with no figure is outlined only and
labelled with a dash. On a multi-floor map a **Floor** selector picks the floor the figures are counted on. Press
**Generate**. Changing a control, or a change to the zone set, marks the figures as out of date; press
**Regenerate** to update them. **Save image** writes the radar and the zones to a file. **Clear** removes the
figures.

Scroll the mouse wheel over a radar to zoom in and out, and hold the middle mouse button and drag to move it around —
both the heatmap radar and the zones radar pan and zoom this way.`,
  },
  {
    id: 'map-reports',
    title: 'Reports',
    blocks: `**Reports** makes a **Map report** for this map: a document of the page's own statistics, with one heading per tab.
See **Reports**.

The map name in a match's header also opens that map's page.

`,
  },
];

export const utilityLibrarySections = [
  {
    id: 'utility-library',
    title: 'Summary',
    blocks: `**Utility library** in the sidebar keeps the grenades you pinned. Pin a throw from a match's **Utility** throw log, or
from the heatmap popup: the pin button sits beside the copy button in the throw's position cell (\`UtilLogRow.svelte\`). A throw with
no recorded tick cannot be pinned, so its button is disabled.

Each pin keeps a snapshot of the throw: its kind, thrower, map, round, throw tick, throw zone, and the throw's origin and facing.
Deleting a match deletes its pinned throws too, and the delete confirm lists them. Damage, blind time and players affected are
read from the match.

A pin reads **Changed since pinned** when a reprocess changed the throw it was made from. Its live values are not joined, so
they never show a detonation that belongs to a different throw. Unpin a throw with the pin button in the library.

Click a row to open its pinned throw full screen: the row's snapshot and live values sit at the top, and **Close** (the X in
the top right) returns to the library. The **Replay** tab opens first and loops the throw from 5 seconds before it was thrown to
5 seconds after it detonated, with the rest of the match hidden. The **Render** tab is for a still of the throw, which is being
prepared. A stale pin has no replay.

The library is one table of every pinned throw, with a map column. Above it, the **Maps** buttons show or hide the throws of
each map, and the **Kind** buttons (each with its grenade's icon; **Fire** is molotov and incendiary together) show or hide each
kind. Click a column header to sort by it, and click it again to reverse the order; a value the throw does not have sorts last.`,
  },
];

export const settingsSections = [
  {
    id: 'settings',
    title: 'General',
    blocks: `**Settings** sits at the bottom of the sidebar. Each panel is covered below.

- **About** — the version, a one-line description, and **Check for Updates…**, which opens the **Software update** dialog with the result.
- **Appearance** — **Use high-res radar when available** (on by default) shows a map's high-res render where one exists. Off shows the game's own radar everywhere. **Animate new content** fades new pages, panels and rows in. It follows your system's reduced-motion setting by default, and **On** or **Off** overrides it. The **Theme** is **Match system**, **Dark** or **Light**. **Colorblind mode** adds shapes and labels and changes the colors across the app, the replay and the heatmaps. **UI scale** sets small, medium or large, and each choice applies at once. Small and large are saved and each writes its rule into **Custom CSS**; medium is the default, which clears that rule and stores no size.
- **Audio & voice** — **Run audio self-test** checks that Spectra can open your audio device. The faders are the same ones the replay uses. Each fader's mute button sets whether that sound starts muted in every replay. The **Volume** popover in a replay only mutes that replay. **Attenuation** is on by default: gunfire, grenades and C4 sounds from outside the replay view are quieter and more muffled. Set it to **Off** to turn that off. **Input device** chooses the microphone that voice notes are recorded from; **System default** follows the system. If the chosen microphone is not connected, Spectra records from the default and the page says so. **Test microphone** records about five seconds with a level meter, plays them back, and keeps nothing.`,
  },
  {
    id: 'settings-data',
    title: 'Data and imports',
    blocks: `- **Import dirs** — **Add folder…**, **Remove** for each folder, and **Reset to defaults**. The **Copy demos into Spectra's data folder** switch is on by default. See **Importing demos**.
- **Data** — where Spectra keeps your database, matches and demo copies, with the number and size of the copies, the parser version, and **Free all demo copies**. See **Importing demos**.
- **Background work** — **Parallel work** sets how many heavy tasks run at once. **Memory headroom** holds new tasks back while the memory left free, after what the running tasks still need, is below the amount you set, and the background-work indicator says so. **First-job reserve** is the extra free memory a map drawing needs on top of the headroom before it starts beside another one, and the amount the low-memory warning checks before a run. Until a drawing has been measured since Spectra started, this figure is used; after that, its real growth is. 0 means no extra reserve. With Memory headroom at 0 the whole memory check is off, this reserve included. Rule re-runs run one at a time in the background; only a re-run that rebuilds visibility shows in the indicator and uses these slots.
- **CS2 data** — shows the status of the CS2 data: **Ready**, **Missing**, or **Reading…**, and your CS2 install. **Open CS2 data** opens the CS2 data window, which has the tabs **CS2 data** (the maps Spectra reads, **Maps: N selected**, **Choose folder…** for your install, **Read CS2 data** and the list of each map and step with its progress) and **High-res radars** (the renders). You can close the window when no read runs. Re-run the read after a CS2 update.`,
  },
  {
    id: 'settings-plugins',
    title: 'Plugins and custom CSS',
    blocks: `- **Plugins** — **Build plugin…** packs your own metrics, report templates and components into a plugin file you can share. The save dialog suggests a file name such as my-plugin-1.0.0.json, from the plugin's id and version. Bundling runs the same checks as saving, so a metric that saves can be bundled, including copies of built-in metrics and metrics that use macros. A bundled metric may read built-in metrics and other metrics in the same plugin. A reference to any other metric of yours is refused, with a message to include that metric in the plugin. **Browse…** picks a plugin file, and **Install from path** installs it. Each plugin row shows how many metrics, report templates and components it adds. Enable, disable or remove plugins here. Install only plugins you built or got from someone you trust. Plugins do not update themselves. A plugin file names its format in \`formatVersion\` (1), and each component in it names the read API it uses in \`apiVersion\` (1). Spectra refuses a file with another number and names the component, so such a plugin does not install.
- **Custom CSS** — a stylesheet applied on top of the theme and **UI scale**. Changes apply as you type. **Reset overrides** empties it.`,
  },
];

export const metricBuilderSections = [
  {
    id: 'metric-builder',
    title: 'The metric Builder',
    blocks: `**Metric builder** (Power-user tabs) is where numbers are defined. A **metric** is one number for one subject: a
player, a match or a team. Every metric has a written description, and a missing value shows as a yellow dot, never as zero.

The **left column** lists every metric, grouped **Builtins**, **Custom** and **Plugins**. The search box and the **Filters**
dropdown narrow the list by origin and type. Each row has an on/off switch. A switched-off metric keeps its values but is
not computed. You can switch a metric off only when no enabled metric reads it and no component uses it. **New** starts a
metric, and **Running metrics** lists the metrics being computed now. Switching to another metric while your
edits are unsaved asks you to confirm first.

# The editor

The **editor** on the right has:

- **Name**: the identifier other formulas use. It is lowercase letters, digits, \`_\` or \`-\`, starts with a letter or digit, and is at most 64 characters; saving enforces this. **Title**: the label shown. **Short name** (optional): up to thirty characters, for narrow columns.
- **Scope** is set by the statement, not by you. A statement that reads \`:steam_id\` is a career (profile) metric, with one value per player. Any other metric is a match metric.
- **Format**: auto, int, float1, float2, percent or currency.
- **Direction**: which side a larger value favours — neutral, higher or lower. The tables that mark a column's best value read it, and it saves with the metric; a built-in keeps the direction it ships with.
- **Doc**: the plain-language formula shown beside the metric's title. It is required.
- **Expression**: the statement itself. The live check reads *checking…*, then *Valid*, or the error and where it is in your text.

The actions line holds **Copy**, the validity check, then **Preview**, then **Save metric**. **Copy** stores the metric shown as a new
one of your own — its name carries a \`-copy\` suffix — and opens it; a built-in metric has no Copy, because it is edited in place. A
metric you created has a trash button. Deleting a metric asks you to confirm first.

# Scopes and binds

A saved metric's scope comes from the reserved binds its statement uses. The engine runs the statement once for each unit the binds name, and stores one value per subject for each unit.

| Statement binds | Scope | The engine runs it |
|---|---|---|
| none, or \`:match_id\` alone | match | once for each ready match; one row per player or one row for the match |
| \`:steam_id\` alone | career (profile) | once for each human player, across every match they played |
| \`:match_id\` and \`:round\` | round | once for each round of each ready match |

Only \`:match_id\`, \`:steam_id\` and \`:round\` are accepted in a saved metric. A career statement cannot also bind \`:match_id\` or \`:round\`, and \`:round\` needs \`:match_id\`. The metric language chapter below has the full rules.

# Expressions and checks

**Raw SQL.** Every expression is one read-only SQL statement, checked when you save. A write, a second statement, a table
a metric may not read, or a \`metric()\` reference to a metric that does not exist is refused, and nothing is saved.
A \`metric()\` reference to a saved metric makes it a dependency, so a change to that metric marks this one behind.
The statement must return the columns \`subject_key\`, \`dim\` and \`value\`. Any other column is kept as extra detail.
A NULL \`value\` shows as a yellow dot. The binds decide the scope: \`:match_id\` runs once per ready match,
\`:steam_id\` once per human player, and \`:match_id\` with \`:round\` once per round. A statement can also use macros,
short names for larger pieces of SQL, which are expanded when the statement is checked. The metric language chapter below
lists the tables, the checks and the macros.

# Preview

**Preview** opens a full-screen view with the rows sorted highest first. The preview's toolbar also shows the metric's state:
while its stored values are out of date, a grey pulsing dot there reads **Out of date** on hover. The list rows and the editor
stay unmarked by that state. For a saved metric you have not changed, it shows
the stored values. A statement you have not saved, or have changed since saving, is refused with the message *previewing raw
SQL isn't available yet; save the metric and its values appear once it has run*. The live check is what you have until you save it.
Saving a changed statement marks its values behind, and they are worked out again when a view next reads them.

When you open or save a metric, its expression is laid out in the canonical form: keywords in capitals, one clause per
line. Macros are left exactly as you wrote them.

# Built-in and plugin metrics

**Built-in metrics are edited in place.** A built-in loads with a \`built-in\` chip. Change its **Expression** and **Save**
keeps the edit, and the metric's numbers are recomputed with it. Its name, title, format and direction stay as shipped, and an edited
built-in shows an *edited* chip. **Restore to default** in the editor discards the edit, brings the shipped expression back and recomputes the numbers.
You can still preview and reference built-ins. Plugin metrics carry a *read-only source* chip. Saving one stores a copy as your own metric.

A view shows what its component shows. To change a view, edit its component in the **Component builder**. The **?** in the
Builder header opens the metric language chapter, which follows this section.`,
  },
  {
    id: 'metric-cancel',
    title: 'Cancelling a running metric',
    blocks: `A metric is **running** while Spectra works it out for a read — a view asks for a value that is missing or behind. The Builder's
**Running metrics** list shows each running metric with its own **Cancel**. A metric drops off the list when it finishes.

Cancelling stops that metric at once and writes no new values for it. Its state then reads *failed* with the reason *cancelled*,
in the list and in the editor. Metrics that depend on it cannot be worked out until it runs again. Other metrics keep running.

A cancelled metric runs again only when you **save** it. Until then its values stay absent: the cells that would show it read as failed.`,
  },
];

export const reportsBuilderSections = [
  {
    id: 'reports-builder',
    title: 'Summary',
    blocks: `**Reports builder** (Power-user tabs) is where report templates are written. The **Reports** page picks a template; this view writes them.

The **left panel** lists every template with its title and a **scope** chip, *match*, *profile* or *map*. A built-in or plugin template
shows a marker naming its origin. **New** starts a fresh template. The search box matches titles, and the **Filters** dropdown groups
**Origin** and **Scope**. Click a row to load it into the editor. A template you created has a trash button. Deleting a template asks you to confirm first.
Switching to another template while your edits are unsaved asks you to confirm first.

**Built-in templates are edited in place.** Change a built-in's **Template body** and **Save** keeps the edit. **Restore to default** undoes it and brings the shipped text back.`,
  },
  {
    id: 'reports-editor',
    title: 'Editor',
    blocks: `The **editor** has **Title**, **Scope** (**match**, one match, **profile**, one player across all their matches, or **map**, one map across matches) and the **Template body**. The body is the document itself, written with \`{{ … }}\` placeholders that fill in from the match, the map or the player the report is for.`,
  },
  {
    id: 'reports-preview',
    title: 'Preview and saving',
    blocks: `The bottom-right corner holds the preview controls, in order: **Preview target**, **Preview**, **Save template**. The target follows the template's scope: a match for a **match** template, a player for a **profile** template, and a map for a **map** template. **Preview** renders the body you are editing, unsaved, in a full-screen view. If the target's analysis is out of date or has failed, the preview refuses and says so — the same refusal the report itself gives (see **Reports**). Nothing is chosen for you, so Preview stays off until you pick a target, and the target is never a newest-match fallback.

The bottom-left corner holds **Copy**, and **Delete** on your own templates. **Copy** stores the template shown as a new one of
your own — its title carries a \`-copy\` suffix — and opens it; a built-in template has no Copy, because it is edited in place.`,
  },
  {
    id: 'reports-builtins',
    title: 'Built-in and plugin templates',
    blocks: `**Built-in templates are edited in place.** A built-in loads with a \`built-in\` chip. Change its **Template body** and **Save** keeps the edit, and every report that uses the template shows it. Its title and scope stay as shipped. An edited built-in shows an *edited* chip. **Restore to default** discards the edit. Plugin templates carry a *read-only source* chip, and saving one stores a copy as your own. Only your own templates can be deleted.`,
  },
  {
    id: 'reports-placeholders',
    title: 'Placeholders',
    blocks: `Every \`{{ … }}\` names one value by its path from the top of the data. \`{{.Match.Map}}\` is the match's map, and \`{{.Rounds}}\` is the match's rounds. What sits at the top depends on the template's scope.

- **match**: \`{{.Match}}\` (the match: map, file, score, round count, duration, tick rate, import details), \`{{.CTName}}\` and \`{{.TName}}\` (the team names), \`{{.Scoreboard}}\` (a row per player), \`{{.Rounds}}\` (a row per round), \`{{.Economy}}\` (each round's buys: equipment, money, loss bonus and buy class per side), \`{{.Clutches}}\` (round, player, size, outcome), \`{{.Utility}}\` (each throw: tick, thrower, kind, damage, flash, site), \`{{.Metrics}}\`, and \`{{.GeneratedAt}}\` (when the report was made).
- **profile**: \`{{.Name}}\`, \`{{.SteamID}}\`, \`{{.Matches}}\` (the match history: imported time, map, win, score, start side, kills, deaths, ADR, KAST), \`{{.Metrics}}\` (the career values by name, such as \`{{index .Metrics "career_adr"}}\`, a dash where a value is not current) and \`{{.GeneratedAt}}\`. A profile report covers every match the player played, so it needs no match.
- **map**: \`{{.MapName}}\` (the map the report is for), \`{{.Sections}}\` (the dump: one entry per heading, subheading and table) and \`{{.GeneratedAt}}\`. A map report covers one map, so it needs no match.

To loop over a list, use \`{{range .Scoreboard}} … {{end}}\`. Inside the loop, \`.\` is the row being printed (\`{{.Name}}\`, \`{{.Kills}}\`), and \`$\` still means the top of the data. \`{{.Metrics}}\` (match scope) is looked up rather than looped. It holds the stat values the built-ins print (ADR, HS%, KD, KDA, assists, openings, trades, best streak, enemies flashed) under each player's \`SteamID\`, with a dash where a value is not current. Read one with \`{{index $.Metrics .SteamID}}\`. Number formatting (\`{{printf "%.1f" .DurationS}}\`) and value tests (\`{{if eq .Channel "all"}}\`) are used in the built-ins too. Each built-in's body loads in the editor, so the built-in templates are worked examples.`,
  },
];

export const componentBuilderSections = [
  {
    id: 'component-builder',
    title: 'Summary',
    blocks: `**Component builder** (Power-user tabs) is where components are written. A component is a small piece of a view that shows figures from
your matches. It reads the stored stats it asks for and shows them the way it is written. **Preview** shows it running on a match, a player or a map you choose.

The **left panel** lists the components. **Built-in** comes first: the components the app's views are made of, and the examples to copy.
**Yours** lists the components you saved. **Plugins** lists the components that installed plugins supply. A plugin's component is read-only, so
change its name and save to keep your own copy. **New** starts an empty component, and the search box filters by name. The **Filters** dropdown
groups **Origin** (built-in, yours and plugin, as the metric and template lists do) and **View** (match view, profile view and no view).
Switching to another component while your edits are unsaved asks you to confirm first.

A component that a view uses wears a **match view** or **profile view** chip, in the list and in the editor. A built-in wears a **built-in** chip,
and an edited built-in wears an **edited** chip.

**Built-in components are edited in place.** Change a built-in's source and **Save** keeps the edit. **Restore to default** undoes it and brings the shipped version back. It sits beside **Use as my…**.`,
  },
  {
    id: 'component-builtins',
    title: 'Built-in components',
    blocks: `**Built-in components are edited in place.** Open one, change its source, and **Save** keeps the edit: it replaces the shipped version wherever that component appears. **Restore to default** discards the edit and brings the shipped version back. It sits beside **Use as my…**. A built-in keeps its name and cannot be deleted.

The Match view's tabs are built from content groups. Each one is a built-in you can open, read and copy:

- **Economy.** \`match-economy-overview\` (the Overview subtab: \`match-economy-curve\`, the economy curve, and \`match-economy-cards\`, the overview cards) and \`match-economy-rounds-view\` (the Rounds subtab: \`match-economy-rounds\`, one expandable row per round).
- **Utility.** \`match-utility-summary\`, \`match-utility-charts-view\` (the damage, blind and smokes charts: \`match-utility-damage\`, \`match-utility-blind\`, \`match-utility-smokes\`) and \`match-utility-log-view\` (the grenade log, \`match-utility-log\`, with its filters).
- **Combat.** \`match-duels-matrix\`, the Duels subtab: the kill matrix, killers against victims, with the stored kill and death totals.
- **Aim.** \`match-aim-encounters\` (the Encounters subtab) and \`match-aim-weapons\` (the Weapons subtab), one row per player, with the stored aim metrics.

Each reads its own data through the helpers it imports and holds no subtab state: the match's own tab group keeps the pick.`,
  },
  {
    id: 'component-kinds',
    title: 'Kinds of component',
    blocks: `Every built-in component is one of three kinds, and it is never two at once. The kind decides what the component holds and how its panes warm.

**Tab group.** A view's own tab strip. It draws the strip, one pane per tab, and a subtab strip inside a tab that has more than one subtab. The Match, Map and Profile views are tab groups. A tab group holds no record of its pick: the view keeps the selected tab and subtab where it stores them today, in the address or in its saved view state, and passes them in.

**Subtab group.** The same strip one level down, drawn inside one tab's pane. A tab with a single panel draws no strip for it.

**Content group.** Draws panels or rows and holds no tab and no subtab state. A subtab that shows one panel, such as the Economy tab's Rounds subtab or the Utility tab's Charts subtab, is a content group, and so is a row table such as the match's rounds.

**Warming.** A tab group mounts every tab and subtab it does not show yet, one after another, each after an adaptive gap that follows the frame rate and the cost of the last mount. The walk starts again only when the view changes its match, map or player. A content group with rows queues each row's read on the walk of its enclosing tab group, behind the tabs, so an opened row is already there and no read runs twice. A content group with no tab group above it walks its own queue.

A component builder draws a tab group with \`TabGroup\` from \`spectra/helpers\`. Its \`items\` are \`{ id, label, disabled?, subs? }\`, where \`subs\` are the item's own subtabs of the same shape. The caller passes \`selected\` and \`onselect\` for the tab, \`subOf\` and \`onsubselect\` for the subtab, and a \`pane\` snippet that draws each pane as \`pane(id, sub)\`, with \`sub\` null for a tab that has none. \`walkKey\` restarts the walk when it changes. \`premount={false}\` turns the walk off.`,
  },
  {
    id: 'component-editor',
    title: 'Editor and preview',
    blocks: `The **editor** has the **Name** and the **Source** of the component. The button at the top right expands it to the full window, and Escape collapses it. Under the source, the check reads **Valid** or names the line to fix. **Save** stays off until the check passes. A name is at most 60 characters, cannot be empty, and cannot match a built-in component's name.

**Preview** sits in the bottom-right corner of the editor and opens the component full screen. It is available once the source checks out, and it keeps the last version that checked out while you type. **Preview with** (**Match**, **Player** or **Map**) chooses what the component runs against. Nothing is chosen for you, so a component that reads a match waits for you to pick one. A **Map** preview gives the component the map alone, with no match and no player: its map-scope reads show the map's aggregates, and its match reads have no match to read.

Checking runs as you type. Saving and loading the preview show progress in the background-work indicator at the bottom right. **Cancel** stops a check, a save or a preview load, and nothing is saved. When a component fails while it runs, its own box shows the error and the rest of the screen keeps working. **Try again** redraws a component whose display failed, and the box's ✕ dismisses the error.

**Delete** removes one of yours, from the red button in the editor or the trash button on the row. A component that a view uses cannot be deleted until that view stops using it, and the message names the view. Deleting asks you to confirm first.

**Copy** sits at the bottom left of the editor, with **Delete**. It saves the component shown as a new one of your own — its name
carries a \`-copy\` suffix — and opens it; a built-in component has no Copy, because it is edited in place.`,
  },
  {
    id: 'component-views',
    title: 'Views',
    blocks: `**Use as my…** sets a view to one component. The menu lists **Match View** and **Profile View**, and marks the view this component already shows. Choosing a view sets it. Choosing the view the component already shows removes the setting, and the view goes back to its default. **Match View** replaces the tabs below the match header, and **Profile View** replaces the profile's panels. A component you have not saved cannot be used as a view.

In a component's markup, \`data-no-animate\` on an element keeps it, and everything inside it, from animating in. The **Animate new content** setting controls the rest.`,
  },
  {
    id: 'component-read-api',
    title: 'Read API',
    blocks: `A component reads data through the **\`spectra\`** prop. Its read API is the same one the built-in components use, so anything a built-in can read, your component can read too. A plugin's component declares \`apiVersion\` 1, the version of this read API, and Spectra refuses another number at install. The reads come in three kinds: stored statistics (**metric**), live SQL (**query**), and whole records (**getMatch**, **getRounds** and the other stored-data reads). Every read is checked against the owner of the component: once its panel is gone, a read starts nothing and reaches no backend.

**\`spectra.metric(name, binds?)\`** reads one saved metric. It resolves to \`{ name, doc, state, value, valueKey, error, rows }\`:

- **Binds.** Left out, the binds come from the context the component is mounted on: its match, player, round or map. Given, they replace that set as a whole. So \`spectra.metric('career_adr', { steamId })\` reads that player's career value even on a match view, and it does not also pick up the match. The keys take either spelling: \`match_id\` or \`matchId\`, \`steam_id\` or \`steamId\`, \`round\`, and \`map_name\` or \`mapName\`. Giving the same bind twice, as \`matchId\` and \`match_id\`, is refused.
- **Scope.** A metric is read at its own scope. A match metric takes a match (with a \`round\` bind too, for a round); a career metric takes a player alone; a map metric takes a map. A bind of another scope is not applicable: the read resolves with \`state\` \`not-applicable\` and no value. So a career metric read with a match bound is not applicable, not a career value. Saved metrics are match or career metrics; map metrics are the built-in ones.
- **No unit.** A read with no match, player or map to bind to fails. A \`round\` bind without a match fails too.
- **State.** \`fresh\` (stored and current), \`no-data\`, \`processing\`, \`behind\` (out of date), \`failed\` or \`not-applicable\`. \`value\` is the number for the bound subject and is \`null\` unless the state is \`fresh\`. \`rows\` is empty unless the state is \`fresh\`. With a player bound it holds that player's row; otherwise it holds every fresh row of the unit, each as \`{ subject, dim, value, valueKey }\`.

\`spectra.readMetrics(names)\` reads several metrics at once, and \`spectra.metricsByMatch(steamId, names, matchIds)\` reads one player's values for several metrics across many matches, in one read.

**\`spectra.query(sql, binds?)\`** runs a read-only SQL statement live, with no freshness check, so it returns what the library holds now. It resolves to \`{ columns, rows }\`. Only the three reserved names are filled in: \`:match_id\`, \`:steam_id\` and \`:round\`. Each is replaced by a literal from the binds (or from the context when none are given), so a named bind that is unset fails. Any other parameter, a \`?\` or a \`:name\` the reads do not fill, is refused. The statement may not read the stored-value tables (\`metric_values\`, \`metric_runs\`, \`metric_deps\`, \`metric_mark_seq\`) or raw database pages; use \`metric()\` for stored values, which leaves out stale rows. A query returns every row it matches, so filter in the SQL itself.

**Stored-data reads.** \`spectra.getMatch(matchId)\`, \`spectra.getRounds(matchId)\`, \`spectra.getScoreboard(matchId, sortKey, desc)\`, \`spectra.getProfile(steamId)\` and the other reads listed under [Component helpers](#component-helpers) take their ids directly, and do not use the context. Each one resolves to the library's rows for that record, and rejects when the library cannot answer.

**Slots.** \`spectra.stateful\` has the same reads as slots. Each call returns at once a slot \`{ name, state, value, error, done }\`, where \`state\` is \`pending\` until it settles to \`value\`, \`nodata\`, \`failed\` or \`not-applicable\`. \`done\` is a promise of the settled slot. A query with no rows is \`nodata\`, and so is a metric read with no data. Use slots when a panel should show each read as it arrives.

**Errors.** A failed \`metric()\` or \`query()\` shows its message in the component's box and rejects, so code after a failed read does not run on bad data. \`spectra.guard(fn)\` wraps an event or async handler: whatever it throws goes to the box, and the error is swallowed. A failure is reported once, however many of these layers it passes through.

\`\`\`js
// A saved metric read at the context's scope, then a live query over the library.
const adr = await spectra.metric('adr');
const total = await spectra.query('SELECT COUNT(*) AS n FROM matches');
\`\`\`

What a component can use is listed in [Component helpers](#component-helpers).`,
  },
  {
    id: 'component-helpers',
    title: 'Component helpers',
    blocks: `**Component helpers** are what a component can use. Most of what a component needs arrives on the **\`spectra\`** prop, which every component receives, and on its **\`context\`** prop: the match, player and round the component is mounted on. The context is frozen, so read it but do not change it. A component imports named helpers as described under **Imports**. Built-in components use these same helpers, so their source is a worked example.

# Reading stored values and the library

| Helper | What it does |
|---|---|
| \`spectra.metric(name, binds?)\` | The stored value of one saved metric. Resolves to \`{ name, doc, state, value, valueKey, error, rows }\`. \`state\` is \`fresh\` (stored and current), \`no-data\`, \`processing\`, \`failed\`, \`behind\` or \`not-applicable\` (the bind's scope does not fit the metric, such as a match bind on a player metric). A read with no match and no player to bind to fails. \`value\` is the number for the subject, and is \`null\` unless the state is \`fresh\`. When it is fresh, \`rows\` lists each subject as \`{ subject, dim, value, valueKey }\`. A failed read also rejects, and its error shows in the component's box. |
| \`spectra.readMetrics(names)\` | \`spectra.metric\` for each name at once. Resolves to a Map from name to read, in the order given. A failed read is its own \`failed\` state, and the others still arrive. |
| \`spectra.metricsByMatch(steamId, names, matchIds)\` | One player's values for several metrics across many matches, in one read. Resolves to a Map from each match id to a Map from metric name to that metric's read, the same shape as \`spectra.metric\`. |
| \`spectra.query(sql, binds?)\` | A live, read-only statement over the library, with no freshness: it reads now. Resolves to \`{ columns, rows }\`. A failed read rejects, and its error shows in the component's box. |

# Stored data

These read the library directly and resolve to its rows: \`spectra.getMatch(matchId)\`, \`getScoreboard(matchId, sortKey, desc)\`, \`getRounds(matchId)\`, \`getClutches(matchId)\`, \`getKillTags(matchId, kind)\`, \`getHeatmap(matchId, kind, filter)\`, \`getHeatmapKD(matchId, filter)\`, \`getPlayerRefs(matchId)\`, \`getMetricValuesForMatch(matchId, ids)\`, \`getMetricComputeState(scope, id)\`, \`getProfile(steamId)\`, \`getProfileClutches(steamId)\`, \`getCareerTrend(steamId, metric, scope?)\`, \`getCareerHeatmap(steamId, window, map, side, kind, filter)\`, \`getMapHeatmap(mapName, side, kind, filter)\`, \`getZoneValues(matchId, kind, filter)\`, \`getCareerZoneValues(steamId, map, kind, filter)\`, \`getMapZoneValues(mapName, kind, filter)\`, \`listMetrics()\`, \`listPlayers(query)\`, \`listMapNames()\`, \`listReportTemplates()\` and \`renderReport(templateId, matchId, steamId, mapName)\`. \`getKillTags\` carries a staleness flag: it resolves to \`[rows, behind]\` instead of rows alone — \`behind\` marks the match's stored kill-tag analysis out of date, a marker that never refuses. \`spectra.stateful.getKillTags\` judges an empty list on its rows, so an out-of-date empty list is still nodata. \`spectra.stateful\` has the same reads as slots: \`spectra.stateful.getMatch(matchId)\` returns at once a slot \`{ name, state, value, error, done }\`, with \`state\` pending until it settles to \`value\`, \`nodata\` or \`failed\`.

Three variants draw a panel that fills in piece by piece, without a spinner holding the frame: \`spectra.metricAsReady\` and \`spectra.queryAsReady\` for one read, and \`spectra.readMetricsAsReady(names, onRead)\`, which calls \`onRead(name, read)\` as each read settles.

**Binds.** The \`binds\` argument is an object with \`match_id\`, \`steam_id\` and \`round\`, or with \`matchId\`, \`steamId\` and \`round\`. Left out, it takes the context's set. Given, it replaces that set as a whole, so a read given a steam id does not also take the context's match. Giving one bind twice, as \`matchId\` and \`match_id\`, is refused.

# Your heatmap and zone kinds

A view can take kinds of your own beside the built-in ones. You declare each kind once, as one configuration object, and the same object drives the selector and the data: \`HeatmapCard\` and \`HeatControls\` take it as \`kinds\` (listed under the group named by \`kindsLabel\`), and the read takes it through \`sideloadDef(config, params)\` from \`spectra/helpers\`. A heatmap and a zones kind have the same shape, with \`kind\` set to \`'heatmap'\` or \`'zones'\`.

- **A heatmap kind** is \`{ id, label, kind: 'heatmap', sql }\`. The \`sql\` is one read-only \`SELECT\` (or \`WITH\`) over the fact tables that returns the positions shape: \`match_id\`, \`round\`, \`x\`, \`y\` and \`subject_key\` (the subject may be NULL), with \`z\` and \`weight\` optional. A weight is finite and not negative, and defaults to 1. A row with no \`x\` or \`y\` is not plotted.
- **A polar heatmap kind** adds \`negativeSql\`, \`positiveLabel\` and \`negativeLabel\`, as the config's own fields. The grid is the positive statement minus the negative one, the way K/D is drawn.
- **A zones kind** is \`{ id, label, kind: 'zones', sql }\` with a \`sql\` that returns \`subject_key\`, \`dim\` (written \`<map>|<zone_key>\`) and \`value\`, the rows a metric returns. It may add an \`events\` statement, which lists the events of a zone when its region is clicked (see Zone lists below).
- **A heatmap kind may require current derivations.** Its config may add \`requiresCurrent: 'grenade'\`, which drops every match of the scope whose grenade derivations (grenade links and utility rows) are stale, so a stale match adds nothing, as it does for the built-in grenade kinds. The gate only removes matches; it gives the statement no table access.

**The built-in kinds are sideloaded too.** Kills, deaths, damage, K/D and the ten grenade kinds draw their rasters from statements written in \`HEAT_BUILTIN_SQL\` in \`lib/heatkinds.js\`, the same kind of \`SELECT\` a kind of your own takes (K/D is the kills statement minus the deaths one, and the grenade statements gate on \`requiresCurrent\`). The statements are not yet shown in the view itself. Their region drill still lists rows through the built-in event list, which is unchanged. Comms draws from sidecar files and is not a statement. The zone values have their own statements in \`HEAT_BUILTIN_ZONE_SQL\` (presence, kills, deaths, damage, K/D and the ten grenade kinds): each is the zones statement a kind of your own takes, over the zone-event linkages, and each returns the same rows as the built-in zone read under every filter the zone views send, including the default floor's unknown-Z flag (the \`:include_unknown_z\` bind). The zone views' values run these statements. The zone list a zone click opens still reads the built-in event list.

Your SQL is passed in each time it runs, and it is never stored. It runs when you generate the kind, so the values are read from the library at that moment. A kind runs in the scope its read names: \`{ kind: 'match', matchId }\` (the match being viewed), \`{ kind: 'career', steamId, window, map, side }\` (the profile scope a career heatmap takes; a heatmap needs one map) or \`{ kind: 'map', map }\` (one official map). The statement may bind the scope's binds, by the metric machinery's names, and the params its view supplies, by the same name. Every scope binds \`:match_ids\`, the JSON array of the scope's match ids (the set the built-in read of the scope pools): select them with \`match_id IN (SELECT value FROM json_each(:match_ids))\`. Per scope, besides that: a match binds \`:match_id\`; a career binds \`:steam_id\`, \`:window\`, \`:map\` and \`:side\`; a map binds \`:map_name\`. A heatmap kind may also bind \`:match_id\` in a career or map scope, and then it runs once per match of the scope. A zones kind runs once for its whole scope, so it selects the scope's matches with \`:match_ids\` rather than \`:match_id\`. A bind the scope does not offer is refused with a message that names the binds it does offer, and a param may not take a scope bind's name. The same gates as a metric apply: it may read only the fact tables, it may not write, and it may not name a table that holds stored values (use \`metric()\` for those).

Filters. A heatmap kind takes every heatmap filter the card has (the round range, the player, the side and the team, the floor): the app applies them to the rows the statement returns, and the card shows the fields. A zones kind's statement reads the view's filter itself, through optional binds that are NULL when the view does not set that filter: \`:round_from\` and \`:round_to\` (the round range), \`:steam_id\` (the player), \`:steam_ids\` (a JSON array of the steam ids of the team's final side), \`:side_rounds\` (a JSON array of \`[match_id, round, steam_id]\` for the player-rounds on the chosen side at the round) and \`:z_min\` and \`:z_max\` (the floor's band, \`:z_max\` exclusive). Write each as \`(:round_from IS NULL OR e.round >= :round_from)\`. The statement does the summing and the averaging: a zones view shows the rows it returns. The Side, Team, Player, Round and Floor fields show only for the filters the statement reads, so a zones kind that reads none shows none of them.

Your own selectors. A view can add its own controls with the \`extraControls\` snippet, and pass their values as \`kindParams\`. Each value reaches the kind's SQL as a named bind of the same name, so \`:kind\` reads \`kindParams.kind\`. Changing a value marks the raster stale, as every control does, and Regenerate reruns the kind with the new value. Give \`kindGroups={[]}\` to show only the view's own kinds.

Region drill. Click or drag a region of a heatmap kind, on a card with a list scope (\`listScope\`, a Profile, Map or Match card), and the popup lists the rows behind it: the rows the raster plots inside the region, admitted by the same filter. A polar kind lists the rows of both statements, whatever the cell holds, as the built-in K/D list lists kills and deaths. Each row names its end (positive or negative), and it is listed with its match, round, subject and position. A row that names its event opens the replay at that event, and a row that does not is listed with no link. The optional columns are \`tick\` (the demo tick the event happened at) and \`seq\` (the event's seq in its match, which orders the rows of one tick); name them in the statement with the other columns. A kind of your own has no other list, so a row with no \`tick\` gives you no replay.

Zone lists. A zones kind with an \`events\` statement lists the events of a zone when the zone is clicked. The statement returns \`match_id\`, \`round\`, \`subject_key\` and \`dim\` (the zone's \`<map>|<zone_key>\`, as its zones statement spells it), with \`tick\`, \`seq\`, \`x\` and \`y\` optional as for a region. It reads the view's filter binds, and the list shows the rows of the clicked zone. The events of a zone are the rows the zone-event linkage names: \`event_zones\` with \`src = 'event'\`, joined to \`events\` on \`match_id\`, \`seq\` and the role, as the zones statement does. The zone's \`dim\` is \`map || '|' || zone_key\`, the same spelling the zones statement uses, so the radar and the list agree.

Events-only zones kinds. A zones kind may declare only its \`events\` statement: \`zonesKindFromEvents({ id, label, events })\` (from \`spectra/helpers\`) makes the config, with no \`sql\`. Its values are counted from that statement's rows, per player (the \`subject_key\`) and per zone (the \`dim\`), with the all-players fold (subject empty) counting every row of the zone. The same rows, the same filter binds and the same scope feed both, so a zone's value is exactly the length of its list. It counts kinds only: a zones kind is one statement, never polar. A row with no \`subject_key\` counts only in the fold. The worked example is a kill count per zone, as the built-in kills zone counts it (the \`kill_credit\` gate, the attacker's zone link, a position, a bot never counts):

\`\`\`sql
SELECT p.match_id, p.round, p.subject_key, p.dim, p.tick, p.seq, p.x, p.y, p.z FROM (
  SELECT ez.match_id AS match_id, e.round AS round, e.attacker AS subject_key,
    m.map || '|' || CAST(ez.zone_key AS TEXT) AS dim, e.tick AS tick, e.seq AS seq,
    CASE WHEN e.apos_x IS NOT NULL AND e.apos_y IS NOT NULL THEN e.apos_x ELSE e.pos_x END AS x,
    CASE WHEN e.apos_x IS NOT NULL AND e.apos_y IS NOT NULL THEN e.apos_y ELSE e.pos_y END AS y,
    CASE WHEN e.apos_x IS NOT NULL AND e.apos_y IS NOT NULL THEN e.apos_z ELSE e.pos_z END AS z
  FROM event_zones AS ez
  JOIN events AS e ON e.match_id = ez.match_id AND e.seq = ez.seq
  JOIN matches AS m ON m.id = ez.match_id
  JOIN kill_credit AS kcr ON kcr.match_id = e.match_id AND kcr.seq = e.seq AND kcr.counts_as_kill = 1
  WHERE ez.match_id IN (SELECT value FROM json_each(:match_ids))
    AND ez.src = 'event' AND ez.role = 'attacker' AND ez.zone_key IS NOT NULL
    AND e.kind = 'kill' AND e.attacker <> '' AND NOT is_bot_key(e.attacker)
) AS p
WHERE p.x IS NOT NULL AND p.y IS NOT NULL
  AND (:round_from IS NULL OR p.round >= :round_from)
  AND (:round_to IS NULL OR p.round <= :round_to)
  AND (:steam_id IS NULL OR p.subject_key = :steam_id)
  AND (:steam_ids IS NULL OR p.subject_key IN (SELECT value FROM json_each(:steam_ids)))
  AND (:side_rounds IS NULL OR EXISTS (SELECT 1 FROM json_each(:side_rounds) AS sr
    WHERE json_extract(sr.value, '$[0]') = p.match_id AND json_extract(sr.value, '$[1]') = p.round
    AND json_extract(sr.value, '$[2]') = p.subject_key))
  AND ((:z_min IS NULL AND :z_max IS NULL)
    OR (p.z IS NULL AND :include_unknown_z = 1)
    OR (p.z IS NOT NULL AND (:z_min IS NULL OR p.z >= :z_min) AND (:z_max IS NULL OR p.z < :z_max)))
\`\`\`

Its values equal the built-in kills zone figures under every filter the zone views send (the worked example is pinned to them by \`TestZoneEventsOnlyCounts\`, \`src/userevents_test.go\`).

Rich rows. A row of a region drill or a zone list that names its event (its \`match_id\` and \`seq\` are a kill, damage or grenade event of the match) is listed with the same details a built-in list shows: the match and its score, the killer and the victim with their sides, the weapon and flags, the stored zones, and for a grenade its pairing. A list whose every row names its event is shown in the built-in list's table. A row that names no event is listed with its own columns only. A grenade event counts only in a match whose grenade derivations are current.

\`\`\`svelte
<script>
  import { HeatmapCard } from 'spectra/helpers';
  let { spectra, context } = $props();
  let chosen = $state('kill');
</script>

{#snippet mySelector()}
  <div class="heat-field">
    <select id="my-sel" class="input" bind:value={chosen}>
      <option value="kill">Kills</option>
      <option value="death">Deaths</option>
    </select>
  </div>
{/snippet}

<HeatmapCard {spectra} kindGroups={[]} kindsLabel="Mine" defaultKind="user:events"
  kinds={[{ id: 'events', label: 'Events', kind: 'heatmap', sql: \`SELECT match_id, round, pos_x AS x, pos_y AS y, victim AS subject_key
    FROM events WHERE match_id = :match_id AND kind = :kind\` }]}
  kindParams={{ kind: chosen }} extraControls={mySelector} registryKey="my-events"
  generate={(kind, filter, def) => def ? spectra.getUserHeatmap({ kind: 'match', matchId: context.matchId }, def, filter) : spectra.getHeatmap(context.matchId, kind, filter)} />
\`\`\`

Composing by hand. A view that needs its own layout uses \`HeatControls\` (the kind, side, team, player and round fields) with \`HeatmapLayer\` or \`ZonesRadar\`. Both take the same \`kinds\` config, and \`sideloadDef\`, \`sideloadId\` and \`sideloadControls\` from \`spectra/helpers\` derive the read definition, the selector id and the selector groups from it. A zones kind is read with \`spectra.getUserZoneValues({ kind: 'match', matchId }, sideloadDef(config, params))\`; its rows are the zones radar's unit. The same reads take a career or a map scope: \`{ kind: 'career', steamId, window, map, side }\` and \`{ kind: 'map', map }\`.

A scope view. The built-in heatmap and zones views are one composition: a view declares its scope and nothing else. \`HeatmapScope\` (or \`ZonesScope\` for zones) takes a scope of \`{ kind: 'match', matchId, map }\`, \`{ kind: 'map', map }\` or \`{ kind: 'career', steamId, map }\`, and supplies the controls, the raster, the drill and the viewstate record for that scope. A pooled scope (map, career) shows no team, player or round controls. A view that needs a map control uses \`HeatMapPicker\` and passes it as \`extraControls\`. The Positioning heatmap of a player's career on one map is the whole view:

\`\`\`svelte
<script>
  import { HeatmapScope, HeatMapPicker } from 'spectra/helpers';
  let { spectra, context } = $props();
  let mapPick = $state('all');
  let maps = $state([]); // filled once from spectra.stateful.listMapNames()
  const map = $derived(mapPick === 'all' ? '' : mapPick);
</script>

{#snippet mapSelect()}
  <HeatMapPicker id="my-map" bind:value={mapPick} {maps} />
{/snippet}

<HeatmapScope {spectra} scope={{ kind: 'career', steamId: context.steamId, map }} extraControls={mapSelect} />
\`\`\`

What a custom view cannot do yet. A user kind cannot use \`metric()\`, and a zones statement cannot bind \`:match_id\` (it runs once for its whole scope; select the scope's matches with \`:match_ids\`). The side at the round is the app's list in \`:side_rounds\`, so a statement cannot join the round sides itself. A list pages the rows it returns, but a read loads all of its rows first, as the raster does. Generate is on demand: a selector change makes the raster stale rather than rerunning it by itself. The zones view has no whole-card component of its own, so a zones view is composed from \`HeatControls\`, \`ZonesRadar\` and, for its lists, \`ZoneEvents\`.

A heatmap of a player's kills in a career. The scope is the profile scope, so the card's generate sends the kind through the read with the career scope. The statement selects the scope's matches with \`:match_ids\`, and the subject is the scope's player, as in the built-in career heatmap:

\`\`\`svelte
<HeatmapCard {spectra} map={mapName} registryKey="my-career-kills" {players} {roster} {rounds} {roundScores} {teamLabels} loaded
  kindsLabel="Mine"
  kinds={[{ id: 'kills', label: 'Kills', kind: 'heatmap', sql: \`SELECT match_id, round, pos_x AS x, pos_y AS y, attacker AS subject_key
    FROM events WHERE kind = 'kill' AND match_id IN (SELECT value FROM json_each(:match_ids))\` }]}
  generate={(kind, filter, def) => def ? spectra.getUserHeatmap({ kind: 'career', steamId, window: 'all', map: mapName, side: 'all' }, def, filter) : spectra.getCareerHeatmap(steamId, 'all', mapName, 'all', kind, filter)} />
\`\`\`

A heatmap of the deaths on a map. The card takes the config as \`kinds\`, and its generate sends a sideloaded kind through the read with the definition \`sideloadDef\` builds. The scope is the map, so the statement's binds are \`:map_name\` and \`:match_id\` (run once per match of the map):

\`\`\`svelte
<HeatmapCard {spectra} map={mapName} registryKey="my-deaths" {players} {roster} {rounds} {roundScores} {teamLabels} loaded
  kindsLabel="Mine"
  kinds={[{ id: 'deaths', label: 'Deaths', kind: 'heatmap', sql: \`SELECT match_id, round, pos_x AS x, pos_y AS y, victim AS subject_key
    FROM events WHERE match_id = :match_id AND kind = 'kill'\` }]}
  generate={(kind, filter, def) => def ? spectra.getUserHeatmap({ kind: 'map', map: mapName }, def, filter) : spectra.getMapHeatmap(mapName, filter.team || 'all', kind, filter)} />
\`\`\`

The \`def\` is \`sideloadDef\` of the config and the view's params, so \`generate\` gets it only for your own kinds. A zones kind is read the same way: \`spectra.getUserZoneValues({ kind: 'map', map: mapName }, sideloadDef(config, params))\`, which resolves to the rows a zones panel reads. A zones view of your own is a \`ZonesRadar\` with a \`HeatControls\`. Declare the zones configs once, then give the controls \`kinds\` (with \`kindGroups={ZONE_KIND_GROUPS}\`) and pass the same \`kinds\` to the radar for its labels, and feed it the rows from \`getUserZoneValues\` as its unit.

A worked zones view on the Profile. The statement counts a player's kills per attacker zone, reads the view's filter through its binds, and lists the kills of the zone that is clicked. Its radar draws the rows, and a click opens the zone's list:

\`\`\`svelte
<script>
  import { HeatControls, ZonesRadar, ZoneEvents, sideloadDef, zoneUnit, zoneRegion } from 'spectra/helpers';
  let { spectra, context } = $props();
  const kinds = [{ id: 'zkills', label: 'Kills by zone', kind: 'zones',
    sql: \`SELECT e.attacker AS subject_key, m.map || '|' || ez.zone_key AS dim, COUNT(*) AS value
      FROM events e JOIN matches m ON m.id = e.match_id
      JOIN event_zones ez ON ez.match_id = e.match_id AND ez.src = 'event' AND ez.seq = e.seq AND ez.role = 'attacker'
      WHERE e.kind = 'kill' AND e.attacker <> '' AND ez.zone_key IS NOT NULL
        AND (:round_from IS NULL OR e.round >= :round_from) AND (:round_to IS NULL OR e.round <= :round_to)
        AND (:steam_id IS NULL OR e.attacker = :steam_id)
        AND (:side_rounds IS NULL OR EXISTS (SELECT 1 FROM json_each(:side_rounds) sr
          WHERE json_extract(sr.value, '$[0]') = e.match_id AND json_extract(sr.value, '$[1]') = e.round
            AND json_extract(sr.value, '$[2]') = e.attacker))
      GROUP BY e.attacker, dim\`,
    events: \`SELECT e.match_id AS match_id, e.round AS round, e.attacker AS subject_key,
      m.map || '|' || ez.zone_key AS dim, e.tick AS tick, e.seq AS seq, e.pos_x AS x, e.pos_y AS y
      FROM events e JOIN matches m ON m.id = e.match_id
      JOIN event_zones ez ON ez.match_id = e.match_id AND ez.src = 'event' AND ez.seq = e.seq AND ez.role = 'attacker'
      WHERE e.kind = 'kill' AND e.attacker <> '' AND ez.zone_key IS NOT NULL
        AND (:round_from IS NULL OR e.round >= :round_from) AND (:round_to IS NULL OR e.round <= :round_to)
        AND (:steam_id IS NULL OR e.attacker = :steam_id)\` }];
  const scope = $derived({ kind: 'career', steamId: context.steamId, window: 'all', map: context.map, side: 'all' });
  let zoneMeta = $state(null);
  let unit = $state(zoneUnit([]));
  let zoneRequest = $state(null);
  let kind = $state('user:zkills');
  let filter = $state({ roundFrom: -1, roundTo: -1, steamId: '', team: '', steamIds: null });
  function generate() {
    const def = sideloadDef(kinds[0], {});
    spectra.getUserZoneValues(scope, def, filter).then((rows) => { unit = zoneUnit(rows); });
  }
  function onRegion(zone, kindNow) {
    const box = zoneRegion(zone);
    if (!box) return;
    zoneRequest = { kind: 'Kills by zone', box, filter: { ...filter }, def: sideloadDef(kinds[0], {}), zone: \`\${context.map}|\${zone.key}\` };
  }
</script>

<HeatControls bind:kind {kinds} kindsLabel="Mine" kindGroups={[]} showMap={true} />
<button class="btn" onclick={generate}>Generate</button>
<ZonesRadar map={context.map} {zoneMeta} {unit} subject={context.steamId} kind={kind} format="count" {onRegion} />
<ZoneEvents {spectra} {scope} request={zoneRequest} />
\`\`\`

The statement's \`:round_from\`, \`:steam_id\` and \`:side_rounds\` are filled from the view's filter: the card's round range, player and side at the round. The radar's \`onRegion\` hands the clicked zone to \`ZoneEvents\`, which lists the events of that zone through the statement's \`events\` read. Set \`zoneMeta\` from the map's active zone set: \`subscribeActiveZones(map, meta => ...)\` from \`spectra/helpers\` delivers it, and the set changes with the map's zone writes.

A polar heatmap on the Map with its drill. The positive statement is the kills' positions and the negative one the deaths' positions, so a click lists both the kills and the deaths in the region. The \`tick\` and \`seq\` columns make each listed row a replay link:

\`\`\`svelte
<HeatmapCard {spectra} map={mapName} registryKey="my-kd" {players} {roster} {rounds} {roundScores} {teamLabels} loaded
  kindsLabel="Mine" kindGroups={[]} listScope={{ kind: 'map', map: mapName }}
  kinds={[{ id: 'kd', label: 'Kills minus deaths', kind: 'heatmap',
    sql: \`SELECT match_id, round, COALESCE(apos_x, pos_x) AS x, COALESCE(apos_y, pos_y) AS y, attacker AS subject_key, tick, seq
      FROM events WHERE match_id = :match_id AND kind = 'kill'\`,
    negativeSql: \`SELECT match_id, round, pos_x AS x, pos_y AS y, victim AS subject_key, tick, seq
      FROM events WHERE match_id = :match_id AND kind = 'kill'\`,
    positiveLabel: 'Kills', negativeLabel: 'Deaths' }]}
  defaultKind="user:kd"
  generate={(kind, filter, def) => def ? spectra.getUserHeatmap({ kind: 'map', map: mapName }, def, filter) : spectra.getMapHeatmap(mapName, filter.team || 'all', kind, filter)} />
\`\`\`

A click on any region lists its kills and its deaths, each row naming its end.

# Players

- **\`spectra.isHuman(row)\`**: true unless the roster row is a bot. The row carries \`steamId\` or \`steam_id\`.
- **\`spectra.listedPlayers(rows)\`**: the list with the bots taken out, in order. Use it for any list of players.

# Loading and progress

- **\`spectra.track(promise)\`**: returns the promise unchanged. Reads draw each piece as it arrives, with pending markers, so the component's body is never held behind a spinner. **\`spectra.busy\`** is always false.
- **\`spectra.whileCurrent(run)\`**: for a load started in an effect. \`run\` receives \`isCurrent()\`, and a late result is dropped once the inputs change or the component unmounts.
- **\`spectra.liveMetrics({ onDone })\`**: a panel's metric progress and reload wiring. \`progress\`, \`frac(id)\`, \`stage(id)\` and \`chip(def)\` read a metric's progress while it is worked out; \`reload\` goes up each time a metric finishes, so an effect or derived value that reads it fetches again; \`onDone\` runs on each finish. A value is worked out when a view reads it: while the read computes a metric's units, \`progress\` and \`stage\` show it, and the read's end is what brings the new numbers, so \`reload\` goes up then and these stay at rest when nothing needed computing.
- **\`spectra.loadThen(isCurrent, promise, apply, failed?)\`**: a panel load. \`apply\` takes the result while \`isCurrent()\` still holds. A failure goes to \`failed\`, or to the frame banner when it is left out.
- **\`spectra.latestOnly()\`**: a runner for one kind of load. Create it once, then call \`run(promise, apply, fail?)\` for each load. Only the newest result applies, so a slow earlier load cannot overwrite a later one.

# Remembering choices

- **\`spectra.state(name, initial)\`**: a persistence cell for the component: \`{ get, set }\`. \`set(value)\` remembers the value and \`get()\` reads it back, so a choice the reader makes — a filter, a sort order — survives the component unmounting and coming back. Anything reading \`get()\` (the display, an effect) re-runs when \`set\` writes. The cell belongs to this component and the match, player or round it is mounted on: another component never shares it, and the same component on another match starts from \`initial\` again. The value lasts for the session only — nothing is written to disk, and closing Spectra forgets it. \`name\` must be a non-empty string, and \`set\` keeps the kind of \`initial\`; anything else is refused.

# Interaction

- **\`spectra.openRow(open, { ignore, enterOnly })\`**: spread onto a clickable row (\`<tr {...spectra.openRow(open)}>\`). A click, or Enter (and Space unless \`enterOnly\`), runs \`open\`. \`ignore\` is a selector for controls inside the row that keep their own clicks and keys.
- **\`spectra.followPlayer(steamId, back?)\`**: opens the replay of the component's match, following this player. \`back\` is the route the replay returns to. It defaults to the match.
- **\`spectra.navigate(route)\`**: opens a view. The route is a hash such as \`#/match/…\`, or \`{ path, query }\`.
- **\`spectra.guard(fn)\`**: wraps an event or async handler, so its error goes to the component's box.
- **\`spectra.report(error)\`**: shows a failed load in the component's box, which the reader can dismiss. Use it for a failed read the component has no retry for.
- **\`spectra.loadForMatch(getMatchId, load, apply, failed?)\`**: the effect body of a load for the component's match: \`$effect(spectra.loadForMatch(() => context.matchId, load, apply))\`. A failure goes to the frame banner, unless \`failed\` takes it.
- **\`spectra.activateOnKey(fn, { enterOnly })\`**: makes a clickable row work from the keyboard. \`onkeydown={spectra.activateOnKey(open)}\` runs \`open\` on Enter, and on Space unless \`enterOnly\` is set.
- **\`spectra.Child\`**: mounts another named component inside this one: \`<spectra.Child name="…" props={…} />\`. The child receives this component's context and has its own error box. Nesting has a fixed depth limit.

# Display

- **\`spectra.fmtMetric(value, format)\`**: the text of a stored value, in the metric's format (\`int\`, \`float1\`, \`float2\`, \`percent\`, \`currency\`). A \`percent\` is a 0 to 1 fraction. The \`identity\` format names a player: \`fmtMetric(value, \'identity\', steamId, resolveName)\`.
- **\`spectra.metricPresentation(state, row, unitHasRows)\`**: maps a read onto what a cell shows, as a value or a dot: grey while a value is being calculated, yellow for no data, red when the calculation failed. \`ui.MetricCell\` takes its result.
- **\`spectra.dash\`**: the dash a missing value shows.
- **\`spectra.ui\`**: the shared display pieces, used as \`<spectra.ui.StatCard …>\`.

| Piece | What it shows | Props |
|---|---|---|
| \`ui.ErrorBanner\` | An error line, with an optional Retry and an optional dismiss | \`onretry\`, \`retryLabel\`, \`ondismiss\`, \`dismissLabel\`, children |
| \`ui.EmptyNote\` | A muted note for an empty state | children |
| \`ui.EmptyTableRow\` | The one row a table shows when it has nothing to list (a red dot for a failed metric, or the text) | \`colspan\`, \`empty\`, \`text\` |
| \`ui.LoadBox\` | The loading shell: holds its height while a load runs, and shows a spinner over the content | \`busy\`, \`name\`, \`key\`, \`tag\`, \`class\`, children |
| \`ui.MetricCell\` | A metric's cell | \`pres\`, \`format\` |
| \`ui.MetricTd\` | A numeric table cell for one stored value | \`pres\`, \`format\`, \`title\`, \`cls\` |
| \`ui.PendingDot\` | The marker for a read with no value to show: a small dot, grey while the read is in flight | \`box\`, \`tone\` (\`pending\`, \`nodata\`, \`failed\` or \`na\`) |
| \`ui.Slot\` | One value from one read: the value when fresh, otherwise the matching dot | \`read\`, \`format\`, \`fallback\`, \`failed\`, \`box\` |
| \`ui.RetryButton\` | The button beside a failed read, to load it again | \`onretry\`, \`label\` |
| \`ui.SortTh\` | A sortable table header cell (the view keeps its sort state) | \`label\`, \`cls\`, \`title\`, \`active\`, \`desc\`, \`ariaSort\`, \`onclick\` |
| \`ui.WinnerCell\` | A round's winning team, as a chip | \`name\`, \`team\`, \`winner\`, \`title\` |
| \`ui.StatCard\` | A labelled figure, with an optional sub-line | \`label\`, \`labelTitle\`, \`value\`, \`sub\`, \`title\`, \`cls\`, \`subCls\`, \`badge\`, \`onclick\`, and the \`subSlot\` and \`valueSlot\` slots |
| \`ui.StatusChip\` | A status chip, with optional progress | \`status\`, \`progress\`, \`stage\`, \`block\`, \`stacked\`, \`detail\`, \`title\` |

Chips are lowercase, because the global \`chip\` class sets it. Two things keep their capitals: T and CT (the side chips), and player and team names, which match their source. Those chips add the \`keep-case\` class. Plugin components get both through the same classes.

Other helpers: \`spectra.openMatch(matchId)\` and \`spectra.openPlayer(steamId)\` open a match or a player's profile. \`spectra.fmtDate(d)\` and \`spectra.fmtDuration(seconds)\` format a timestamp and a span. \`spectra.onMetricDone(callback)\` runs the callback each time a metric finishes, and returns an unsubscribe function. \`spectra.saveText(filename, mime, text)\` and \`spectra.saveCanvasPNG(canvas, filename)\` save through the native save dialog, and resolve to an empty string when the user cancels. \`spectra.freeDemoCopy(matchId)\` frees Spectra's own copy of a match's demo after asking for confirmation, the one write a component can make; it resolves false if you cancel.

# Imports

A component imports named helpers from \`'spectra/helpers'\`. The helpers are grouped below. Add a name to the group that fits it.

- **Formatters**: \`fmt1\`, \`fmtInt\`, \`fmtMoney\`, \`fmtMs\`, and the rest of the number formatters. \`signedFmt1\` puts a plus or minus sign on a number to one decimal. \`fmtDisplayValue\` formats a value already at display scale, where a percent is 0 to 100, and \`displayScale\` brings a stored value to that scale. \`diffTone\` gives a signed value its colour class: favourable above zero, unfavourable below. \`escapeHtml\` escapes text for HTML.
- **Routes and replay**: \`matchPath\`, \`openReplay\`, \`replayHash\`, and the other route and replay helpers. \`withSubHash\` builds a match sub-tab's route, keeping or dropping the query. \`replayAround\` opens the replay at a tick, looped around it and following a player. \`roundPlayRange\` gives a round's replay range, from its start to the tick before the next round starts; the last round runs to the demo's last tick. \`entryLoopSpan\` and \`entryLoopAround\` give a loop between two ticks, or around one.
- **Display pieces as components**: \`ErrorBanner\`, \`EmptyNote\`, \`EmptyTableRow\`, \`StatCard\`, \`CardPile\`, \`RateRing\`, \`MetricStatCard\`, and the rest. \`TeamBlock\` draws one team's block of a player table: a head row in the team colour, then its rows.
- **Progressive reads**: \`progressive\`, \`unitAsReady\`, \`readMetrics\`, \`readMetricsAsReady\`. \`readDimUnitAsReady\` reads one metric's dimensions as a piece that fills in. \`readAsReady\` reads one metric for a match as a piece that fills in when it settles. \`valueRead\` and \`unitRead\` turn a stored value, or one cell of a metric, into its read: pending, failed, the value, or no data. \`NODATA_READ\`, \`PENDING_READ\` and \`PENDING_PRES\` are the reads of a cell with no data, one still in flight, and its marker. \`settledValue\` gives a stateful read's settled value, and rejects with the cause when it failed. \`reportSlot\` reports a failure to the frame, and \`onceReporter\` reports only a panel's first failure while it is current. \`valueOrNull\` gives a presentation's value, or null.
- **Charts**: \`linePath\` draws a series as an SVG path on a chart box, and \`xOf\` and \`yOf\` give the position of a slot and of a value on that box. \`ringSlices\` gives the arcs of a ring, one per share. \`sqrtShade\` gives a cell's shade from 0 to 1 on a square-root scale. \`positiveMax\` gives an axis top: the largest value, or 1 when none is above zero. \`rollingMean\` gives the mean of each value and the ones before it, or null for a window with a missing value. \`zipLongest\` pairs two lists by position, to the longer one's length. \`runsBy\` splits a list into runs of the same key.
- **Tables and metric cells**: \`sortRows\` sorts rows by a stack of columns, and \`toggleSortStack\` is a header click: the main column flips direction, and any other column becomes the main one. \`dimKey\` gives the key of a (subject, dimension) cell. \`sortedRoster\` gives a roster as player rows: CT, then T, then no side. \`metricTitle\` gives a cell's tooltip: its formula or name, and any error. \`cellFormat\` and \`cellValue\` give a cell's format and value. \`bestMarks\` marks the best value in each column, lowest where lower is better, and \`isBestMark\` tests one value. \`markBestFn\` and \`isBestDim\` do the same for a player list and for one (metric, dim) cell. \`bestDimMarks\` finds those best values. \`dimNumber\` and \`scalarOf\` give a stored number, and \`unitMax\` gives the largest value in a unit. \`pairDiff\` gives the difference of two values, or null. \`percentOfMax\` gives a value as a percent of a maximum.
- **Match data and lists**: \`tickRateOf\` gives a match's stored tick rate, or null when none is stored (a dash, never a guessed 64). \`resultLetter\` gives W or L for a match result. \`roundEndTick\` gives the tick a round was won, and \`roundIndexLabel\` gives a round's number label. \`verdictOutcome\` gives a round's buy verdict: favorite, upset, even, unknown or noWinner. \`matchWinnerKey\` gives the team that won the most counted rounds. \`cutClassesOf\` gives a round's ribbon classes: the winning team and the side it played. \`throwsByKey\` and \`kindMix\` count a throw read by grenade kind. \`playerNames(() => spectra)\` gives the library's player list as names. \`matchReads(() => spectra)\` gives a match's roster and team names: call its \`add\` with your progressive set, and \`nameRead(side, fallback)\` is a team name's state for a \`Slot\`. \`teamBlocks\` splits a roster into its team blocks. \`toList\` and \`parseJsonArray\` make a list from a value or a JSON array. \`toggleIn\` adds or removes an item in a list. \`filterSummary\` gives a checkbox filter's closed wording.
- **Tab groups and warm walks**: \`TabGroup\` draws a tab strip (\`level\` top) or a subtab strip (\`level\` sub) and the panes of its items, as described under Kinds of component. \`createWarmQueue\` makes a pushable warm queue that one walk drains (\`push(step)\`, \`drop()\`), and \`enclosingWarmQueue()\` returns the queue of the nearest enclosing tab group, or undefined outside one: a content group calls it during its setup and pushes its row reads into it. \`staggerWarm\`, \`warmGap\`, \`runWhenInputIdle\` and \`flushRender\` are the walk's parts.
- **Other**: \`listedPlayers\`, \`errText\`, \`fill\`, and the strings catalog as \`S\`.

A component can also import the public Svelte modules: \`svelte\`, \`svelte/store\`, \`svelte/motion\`, \`svelte/transition\`, \`svelte/easing\`, \`svelte/animate\`, \`svelte/events\` and \`svelte/reactivity\`. Nothing else can be imported. The save gate refuses any other import, and any name the helper list does not have.

The source editor completes these names as you type: \`spectra.\` for the helpers, \`spectra.ui.\` for the pieces, \`context.\` for its fields, and \`import {\` for the names a helper import accepts.`,
  },
];

export const analysisPrimitivesSections = [
  {
    id: 'analysis-summary',
    title: 'Summary',
    blocks: `**Analysis primitives** (Power-user tabs) holds a map's zones and the parameters. The **Zones** sub-tab keeps
and edits zone sets; the **Parameters** sub-tab sets the trade window, the trade-opportunity distance and the buy
thresholds the analysis uses.`,
  },
  {
    id: 'zone-sets',
    title: 'Zones',
    blocks: `A zone set is a named collection of zones for
one official map. Each zone is an outline on the radar with a label and an optional height range. The radar draws the zones of the
set the map uses. A map uses exactly one set.

The **left panel** lists the sets of every map. The **Map** and **Origin** boxes filter the list. **Extracted** is the set the game's
own zones give the map; it is named for its map. **Custom** are the sets you made. **Plugin** are the sets an installed plugin supplies,
and they are read-only. The row with the **in use** chip is the set the map uses. A chip marked **edited** is an extracted set you
have changed.

**New** opens an unsaved set of your own in the right panel, with the map picked in its header. Pick the map before you draw.
A saved set keeps that map for good — even after you delete all of its zones — so to draw zones on another map, make a new set.

**The right panel** has the set's name and map at its top, and the button at the top right expands it to the full window, with Escape
collapsing it. The radar fills the left of the panel. On multi-floor maps, buttons above the radar pick the layer, and the radar and
the zones list show only the zones on that layer. At the right are the zones list, the label of the selected zone, its **Bottom**
and **Top** heights, and the **Zone** and **Corner** buttons (each deletes what is selected). The footer holds the delete icon for your
own sets, **Use** (the map then uses this set; the set in use is marked with a check), **Restore default**, **Copy** and **Save**.
**Copy** stores the set shown as a new one of your own — its name carries a \`-copy\` suffix — and opens it; it is how you get an
editable copy of a read-only plugin set. **Restore default** is always offered and is dimmed when it cannot act: on an extracted set
it needs your saved edit and no unsaved changes waiting, and on your own set it needs unsaved changes to drop. It drops the edits of
an extracted set and shows its shipped zones again; on your own set it drops your unsaved changes. **Save** keeps the name, the map
and the zones. Switching to another set asks first while you have unsaved changes, and drops them only when you confirm; with nothing
unsaved it switches at once. **New** starts a fresh set either way, and moving to the other sub-tab keeps the set you have open. A set's name must be unique across all sets, and a set can be renamed by
changing its name and saving.

**Editing an extracted set.** You edit an extracted set in place, as you edit a builtin: **Save** keeps your zones over the game's
zones, and the set keeps its name. Re-reading the game's zones (an extraction) replaces the shipped zones and keeps your edits, which
still win and are not marked as changed. It also refreshes the shipped zone names: a set you have edited keeps the names its zones
already have.`,
  },
  {
    id: 'zone-editing',
    title: 'Editing zones',
    blocks: `**Editing a set.** **Add zone** starts a new outline. Click the radar to place each corner. Right-click, or press Enter, closes the
outline once it has at least three corners. Escape cancels it. Scroll the mouse wheel over the radar to zoom in and out, and hold
the middle mouse button and drag to move the radar around — both stay available while an outline is being drawn. To change an
outline, drag a corner, select a corner and press
**Corner** to remove it. Each zone is named by its **label**, the text the radar and the list show. Two zones you draw may share a
label; the zones read from the game do not — when the game repeats a name, the zone closest to the middle of the map keeps it and the
others take a direction prefix from that zone, with a number when the direction repeats too.

**Height.** A zone's **Bottom** and **Top** are heights in world units (z). An empty box is no limit on that side. The note under them
gives the step heights: a jump is 56 units, a stationary crouch jump 65. A zone from the game has the height of
its own shape, so its Bottom and Top show that span. Typing either end turns the zone into an outline with those heights. A new drawn
zone starts with its bottom at its floor and its top one crouch jump up.`,
  },
  {
    id: 'analysis-parameters',
    title: 'Combat',
    blocks: `The **Trade window (seconds)** is how long after a teammate's death a living teammate's kill of the killer still counts as a
trade. The **Trade-opportunity distance (units)** is how close to the killer a living teammate of the victim had to be at the
death tick for the death to count as a missed trade opportunity. Both values are set here; changing them recalculates the
numbers that depend on them.

The other settings in this section are read by the analysis when a match is imported or re-analysed:

- **Flash blind floor (ms)** is the shortest flash blind that counts as blinded. The default is 300.
- **Aim** sets the **Aim engagement window** (ms, default 2000), the **Aim shot cone** (degrees, default 10), the **Aim kill grace** (ms, default 250), the **Burst gap** (ms, default 1000) and the **Burst minimum shots** (default 4).
Saving checks the ranges first: trade window 1 to 30 seconds, blind floor 0 to 5000 ms, aim window 0 to 5000 ms, cone 0 to 90 degrees, and the grace and burst gap 0 to 2000 ms.
`,
  },
  {
    id: 'visibility-sampling',
    title: 'Visibility sampling',
    blocks: `The settings in this section are read by the analysis when a match is imported or re-analysed. **Visibility** sets the **Visibility grid** (points per edge, 2 to 5, default 2), **Points required** (default 1) and **Maximum distance** (units, default 0, which means unlimited). A finer grid takes longer to build, and saving recomputes the analysed matches.
`,
  },
  {
    id: 'buy-thresholds',
    title: 'Buy thresholds',
    blocks: `The buy thresholds **T Force**, **CT Force**, **T Full** and **CT Full** are the loadouts the Force and Full buy types are
derived from. Each threshold card shows the gear it covers — the guns and armour first, then the kit, Zeus and grenades — and
the cost of one player's kit and of five. **Edit** opens a loadout editor. **Accept** keeps your change as **unsaved**, and
**Save parameters** applies every change at once and recalculates the numbers that depend on them — when nothing actually
changed, it says so and recalculates nothing. Equipment prices come from your
CS2 data, so read it first if they are missing.`,
  },
];

export const sqlConsoleSections = [
  {
    id: 'sql-console',
    title: 'Summary',
    blocks: `**SQL console** (Power-user tabs) is a read-only query window over your whole library. It runs each statement on a
separate read-only connection, one at a time. Writes and multi-statement scripts are rejected before they run.`,
  },
  {
    id: 'sql-schema',
    title: 'Schema',
    blocks: `The **Schema** list on the left shows every table with a note. Expand one to see its columns, and click a column name to insert it into your statement. The console's completions use the same tables and columns. The stored metric-value tables are not listed: read a metric's values with \`metric('name')\` in a statement.`,
  },
  {
    id: 'sql-statement',
    title: 'Statement',
    blocks: `The **Statement** tab is the editor, with the name, description and **Save** fields for keeping the statement. **Run** (or **Ctrl/Cmd+Enter**) runs it. Every run is read-only: the console opens its own read-only connection and runs one statement at a time, and a write or a second statement is rejected before it runs. A statement with parameters (\`?\` or \`:name\`) is refused, so write the values into the statement yourself. While a statement runs, **Cancel** appears beside **Run** and stops it; the run then comes back as a canceled error.`,
  },
  {
    id: 'sql-results',
    title: 'Results',
    blocks: `A run that returns rows opens its results full screen, with the query time and the row count. The grid shows one page of 100 rows at a time, and the footer moves through every returned row. **Export** saves every returned row as **JSON** or **CSV**, not only the page on screen. Close the results with the X or Escape; the statement stays in the editor.`,
  },
  {
    id: 'sql-saved',
    title: 'Saved queries',
    blocks: `The **Saved queries** tab lists the statements you saved, with a search box that narrows the list by name, description or statement text. Click one to load it into the Statement tab. The ✕ beside a query deletes it, after asking you to confirm. **Load more** fetches the next window of the list.`,
  },
  {
    id: 'sql-history',
    title: 'History (last 50)',
    blocks: `The **History (last 50)** tab shows the statements you have run. The search box keeps only the lines that match your text. Click one to load it, with its name and description cleared. Each line's ✕ removes it, and **Clear** removes them all; both ask you to confirm first.`,
  },
];
