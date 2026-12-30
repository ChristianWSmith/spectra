<script>
  import LoadBox from '../components/LoadBox.svelte';
  import * as S from '../strings/index.js';
  // Replay — the tactical replay AND the app's ONE canonical raw-event
  // browser per match: event discovery, filtering, inspection and
  // navigation all happen here, in the side
  // panel's landmark feed. The feed composes the backend's three
  // source-specific reads (typed events / chat / generic events) through
  // lib/replay/landmarks.js — there is no separate event query, no
  // second categorization, and no competing event browser.
  //
  // State model: the durable event-navigation context (category set,
  // round-range/player/weapon/distance/bbox scope, generic name, initial
  // tick, selected landmark, origin path) lives in the ROUTE QUERY
  // (#/replay/:id?cat=…&roundFrom=…&back=…) — deep links, refresh and
  // back/forward preserve it by construction. Playback state (engine
  // tick, selection after entry) is local.
  import { onMount, tick as svelteTick, untrack } from 'svelte';
  import {
    getVoicePresence,
    getVoiceIndex,
    getPref,
    setPref,
    errText,
    saveFile,
    onLibraryChanged,
    onAnalysisDone,
    onSpatialPrefChanged,
    exportWindowIO,
    getGameSettings,
  } from '../services.js';
  import { whenCurrent } from '../current.js';
  import { SPEEDS } from '../replay/engine.js';
  import { createReplayScene } from '../replay/scene.js';
  import { detailOf, loadDetailsStream, loadRowsStream } from '../replay/eventstream.js';
  import { REPLAY_PREF, replaySavedFilters } from '../replay/prefs.js';
  import { decodeRememberedExportSettings } from '../replay/exportSettings.js';
  import { parseUiLayers, UI_LAYER_TOKENS } from '../replay/uilayers.js';
  import { startProbeReport } from '../replay/probereport.js';
  import { closeReopenProbe } from '../replay/closereopenprobe.js';
  import { soundBank } from '../replay/soundbank.js';
  import { rangesForPlayer } from '../replay/encounterwindows.js';
  import { loadAnalysisStream, refreshAnalysisStream, windowRows, teamRows, forgetAnalysisStream, CURRENT } from '../replay/analysisstream.js';
  import { loadSoundStream, soundPresenceOf, forgetEventStreams, missingEventStreams } from '../replay/eventstream.js';
  import { opponentsAllDead, toggledTeamHidden } from '../replay/teamhide.js';
  import { composeRendererInputs, radarGateFor, columnOfSlot as columnOf, teamOfSlot } from '../replay/composer.js';
  import { contentNoticeText } from '../content.js';
  import { loadMapNotice } from '../components/mapxform.js';
  import {
    sideFromFlags,
    hudTeamNames,
    hudTeamSlots,
  } from '../replay/renderer.js';
  import { sideIndex } from '../replay/sides.js';
  import {
    CATEGORIES,
    categoryById,
    categoryOfKind,
    roundsByNumber,
    parseLandmarkFilter,
    serializeLandmarkFilter,
    shouldRevealFeed,
    defaultFilter,
    scrubberMarkerClass,
  } from '../replay/landmarks.js';
  // THE feed runtime — lib/replay/feed.js owns the one filter → query
  // composer (buildFeedQuery: the list read AND the marker answer share
  // it), the source descriptors (jobs / fetch / normalize / rank /
  // paging), the merge and the ?sel= + export shaping. This view only
  // wires them: it holds the page state (Svelte needs $state) and the
  // chrome around the list.
  import {
    buildFeedQuery,
    feedJobs,
    runFeedJob,
    composeFeedRows,
    feedDisplayRows,
    entrySelection,
    fetchEntryRow,
    landmarkExportRows,
    markerRows,
  } from '../replay/feed.js';
  import { attachReplayInput, snapshot } from '../replay/input.js';
  import { createVoiceEngine, fetchVoicePCM } from '../replay/audio.js';
  import { startVideoExportJob, runInExportWindow, cancelJobAtFrame } from '../replay/exportjob.js';
  import { createAnalysisGate } from '../replay/analysisGate.js';
  import { readExportWindowRequest } from '../replay/exportwindow.js';
  import { isExportDestination } from '../replay/exportSettings.js';
  import {
    parseExportProbe,
    probeExportSettings,
    probeExportSpan,
  } from '../replay/exportprobe.js';
  import { createExportTransport } from '../replay/exportTransport.js';
  import { voiceLevel } from '../replay/voicelevel.js';
  // The early-context prime at load() entry (first-load audio timing).
  import { primeAudioContext } from '../replay/audioresume.js';
  import { voiceWindowTicks } from '../replay/voicewindows.js';
  import { deriveBullets } from '../replay/bullets.js';
  import { buildDecoyPlan } from '../replay/decoy.js';
  // THE world dataset (lib/replay/world.js): this view only wires the
  // pushes — loadWorld itself runs in replay/preload.js (the bundle),
  // once the state stream and data.ticks exist.
  import { loadWorld, pushWorldToRenderer, pushWorldToSfx } from '../replay/world.js';
  // The pre-emptive bundle (the loading ladder — PRODUCT.md "###
  // Defaults"): load() starts the SAME memo Match's tier-1 effect warms
  // and awaits it (start-if-missing — a deep link to #/replay/:id
  // works), and the stage ledger below drives the tier-2 progress chip.
  import { replayStages, replayElevation, onReplayPreloadProgress, dropRejectedReplayPreload, readEventDocs } from '../replay/preload.js';
  import { progressive } from '../progressive.js';
  import { loadIconManifest, preloadIcons } from '../replay/icons.js';
  import { frameProbe, probeTimed } from '../replay/frameprobe.js';
  import {
    canDecodeAudio,
    ensureDecoded,
    getBuffer,
    manifestSoundUrls,
    ENSURE_DECODED_TIMEOUT_MS,
  } from '../replay/soundbank.js';
  import { reuseIfEqual, mapsShallowEqual } from '../replay/reuse.js';
  import {
    AUDIO_VOL_DEFAULT,
    FOOTSTEPS_VOL_DEFAULT,
    MUTE_DEFAULTS,
    MUTE_PREFS,
    createSfxEngine,
    loadSoundManifest,
    prefMute,
    prefVolume,
    prefSpatial,
    SPATIAL_PREF,
    // (the victimHelmet stamp's state read lives in world.js, beside
    // the cue predicate it feeds — sfx.js slotAliveHelmetAt)
  } from '../replay/sfx.js';
  import {
    buildSpeakingIndex,
    speakingAt,
  } from '../replay/voiceindex.js';
  // Player colors (the card ring + the renderer's dot rim) are the raw
  // m_iCompTeammateColor the sidecar carries, mapped once here; the live
  // K/D/A + ADR fold feeds the cards' stats row.
  import { colorSlotsOf } from '../replay/playercolor.js';
  import { createLiveStatsCursor, liveStatsIncremental, statsFromStream } from '../replay/livestats.js';
  // Card presence (player_connect / player_disconnect): which roster
  // slots are IN the match at the playhead — the ONE rule that decides
  // which player cards exist (the card columns' filter below) — plus the
  // reload ring's fill (the ONE reload-progress formula).
  import { presentAt, indexConnections } from '../replay/playercard.js';
  import { aliveAtFrame as aliveAtModel, firstPayloadFrames, cardListFor, CARD_GROUP_BACKDROP } from '../replay/cardmodel.js';
  import { downloadText } from '../download.js';
  import { toCSV } from '../csv.js';
  import { chatClock, chatTag, prettyJson, fmtClock, fmtRoundReadout, parseClock, tickSeconds, normTickRate, fmtBytes } from '../fmt.js';
  import { playerSideAt, teamNames as neutralTeamNames } from '../teams.js';
  import { isCounted, roundAtTick, roundStartTick, roundIndexLabel, scoreThrough, loopAroundSkippingFreeze } from '../rounds.js';
  import { isSteam, entrySeed, entrySeedPlan, LOOP_SECS } from '../nav.js';
  // Keep-alive resume rule (the mini-player dock): THE one predicate for
  // "leaving should remember this as a play-on-return" — see keepalive.js.
  import { shouldResumeOnReturn, MINI_STEPS } from '../keepalive.js';
  import { buildHash } from '../router.js';
  import FilterBar from '../components/FilterBar.svelte';
  import LandmarkRow from '../components/LandmarkRow.svelte';
  import EventFlags from '../components/EventFlags.svelte';
  import ProfileLink from '../components/ProfileLink.svelte';
  import PayloadTree from '../components/PayloadTree.svelte';
  import Popover from '../components/Popover.svelte';
  import RoundStrip from '../components/RoundStrip.svelte';
  import TeamColumn from '../components/TeamColumn.svelte';
  import { expOn } from '../replay/expflags.js';
  // Dev-only experiment switches (expflags.js; inert without &exp=).
  const EXP_NOCARDS = expOn('nocards');
  const EXP_NODOMFX = expOn('nodomfx');
  import HelpButton from '../components/HelpButton.svelte';
  import ConfirmDialog from '../components/ConfirmDialog.svelte';
  import ExportVideoDialog from '../components/ExportVideoDialog.svelte';
  import SoundBucketControl from '../components/SoundBucketControl.svelte';
import { copyText as copyClipboard } from '../clipboard.js';

  // active — App's keep-alive activation flag: false while this instance
  // is collapsed into the mini-player dock (the route sits on a same-id
  // match view), true on the replay route. It gates autoplay, the window
  // input handlers, the chrome (top bar / transport / rail / cards) and
  // the dock bar below; view-mode state (theater, speed, loop, layer
  // toggles, mutes) deliberately IGNORES it and survives the round trip.
  // App only ever mounts this component active (the alive record is
  // created on the replay route), and the DOM harness mounts it with the
  // default — fresh-entry behavior is unchanged.
  // onClose — App's TEARDOWN path (closeReplay: stopPropagation +
  // alive = null — the collapsed dock X's exact handler) handed down so
  // the topbar Close cell shares ONE path instead of forking it. Only
  // Close calls it (Minimize keeps the instance); App always passes it,
  // the DOM drivers opt in to pin the wiring.
  // onMinimize — App's dock hook: Minimize calls it before navigating back
  // (the instance docks instead of hiding). miniStep / onMiniResize — the
  // dock's −/+ size step (App owns it, session-only); the caption only shows
  // the buttons, the CSS variables live on App's wrapper.
  let {
    id = 0,
    query = {},
    nav = () => {},
    active = true,
    openDocs = () => {},
    onClose = null,
    onMinimize = null,
    miniStep = 0,
    onMiniResize = null,
  } = $props();

  let meta = $state(null);
  let matchMap = $state('');
  // Round ribbon inputs (spec 13): the match's team names (final sides —
  // RoundStrip colors them by first-half side) and the halftime switch
  // count, both read once in load() alongside the rounds rows.
  let teamNames = $state(null);
  let sideSwitches = $state(0);
  // The per-round player sides (meta.roundSides: round_player_sides) and the analysis
  // stream's teams rows (analysisstream.js teamRows; [] while pending).
  let roundSides = $state([]);
  let analysisTeams = $state([]);
  let pack = $state(null); // map pack meta.json or null
  let packTf = null; // makeTransform(meta) — off the preload bundle (the
  //                    pack loader lives in replay/preload.js), passed to
  //                    the renderer instead of re-deriving pack fields
  let data = $state(null); // parsed position store
  let rounds = $state([]);
  // Round → the round_start row's stored timeLimit payload (the round
  // clock's budget). Plain (not $state): hudFor reads it on every tick's
  // paint, and a late arrival lands before playback starts.
  let timeLimits = new Map();
  // The stored round sides (meta.roundSides) and the analysis teams rows, as the one
  // lookup module (lib/replay/sides.js) the renderer, the columns and the decoy plan read.
  const sideIdx = $derived(sideIndex({ rounds, roundSides, teams: analysisTeams }));
  // The meta rounds with each round's stored winning team merged in from the analysis
  // stream's teams rows (scoreThrough reads winnerTeam; a round with no row has none).
  const roundsWithTeams = $derived.by(() => {
    const byRound = new Map(analysisTeams.map((t) => [t.round, t]));
    return rounds.map((r) => (byRound.has(r.number) ? { ...r, winnerTeam: byRound.get(r.number).winner } : r));
  });
  // Match-wide enemy-visibility ranges (the analysis stream's windows, all rounds): the
  // hidden-team radar gate reads them per player (see radarPresence).
  let enemyVis = $state([]);
  let loading = $state(true);
  let loadError = $state('');
  let noSidecar = $state(false);
  // The replay event documents (chat, sounds, generic) are absent for this match:
  // the view says so instead of showing empty chat, sound and buy-time data.
  let eventDataMissing = $state(false);
  // The analysis stream is not current (SIDECAR-PLAN S5): kill credit, drops and
  // encounter windows are not shown, and the note says so.
  let analysisPending = $state(false);
  // The enemy-visibility read has SETTLED for this load (applied, or failed soft).
  // The export waits on it (analysisGate.js) so frame 0 has the team rows and the
  // HUD score line. Set in the enemyVis apply (a soft failure resolves there too);
  // reset at load().
  let analysisSettled = $state(false);
  const analysisGate = createAnalysisGate();
  // The live K/D/A/ADR contributions (replay/livestats.js statsFromStream of the
  // analysis stream; null while pending). Set beside enemyVis at both reads.
  let analysisStats = $state(null);

  // The landmark rail's visibility chain is the SAME as the stage's
  // ({#if loadError} → loading → noSidecar → data), so the collapsed
  // toggle (first line of the main column's top bar) appears exactly
  // when the canvas does; the EXPANDED panel stands beside the main
  // column, full height.
  const railVisible = $derived(!loadError && !loading && !noSidecar && !!data);

  // M4 voice: presence gates the voice controls; the engine mirrors live
  // in ui* state via its onStateChange callback. KEPT IN PLACE FOR THE
  // PLAYER-CARD PHASE (the next one mounts per-player mute chips on the
  // cards): voicePresence / voicePlayers (loaded in load()), voiceEngine
  // (built in startEngine), uiVoiceOn, uiVoiceErr, the per-player mute
  // map uiVoiceMute + toggleVoiceMute, and uiVoiceMutedAll (the Voice
  // row's mute in the volume popover under the scrubber — the player
  // cards' `muted` formula consumes it). What is GONE with spec 10
  // (voice lanes + the old voice bar): lanesOpen/laneSeek, uiVoiceCtx,
  // solo, and the WAV export link. Voice starts BY ITSELF (audio.js
  // silent-retry contract — no gesture-pending hint anymore).
  let voicePresence = $state(null);
  let voicePlayers = $state([]);
  // The server-exact sparse-window map (GetVoiceIndex → windows) the
  // engine skips chunk-less windows against; null = no map, which the
  // engine fail-opens to fetching every window.
  let voiceWindows = $state(null);
  let voiceEngine = null;
  let uiVoiceOn = $state(false);
  let uiVoiceErr = $state('');
  let uiVoiceMutedAll = $state(false);
  const uiVoiceMute = $state({}); // steamId → bool (per-player mute — card phase)
  // Voice LEVEL sliders (the card / team mute popovers): per-player and
  // per-team 0..100, session-only like the mute maps. The engine gets the
  // product of the two (voicelevel.js voiceLevel) — never a stored value.
  const uiVoiceVolPlayer = $state({}); // steamId → 0..100 (default 100)
  const uiTeamVol = $state({ left: 100, right: 100 }); // column → 0..100

  // --- Replay audio (voice + guns + utility + C4 + announcer + footsteps + drops) ---
  // The volume popover under the scrubber drives SIX independent
  // faders: voice (the voice engine's master), guns, utility, C4 (the
  // sfx engine's four gain buckets — C4 carries the planted bomb's
  // beeps and its explosion), announcer (the round/bomb voice lines) and
  // FOOTSTEPS (the player-sound bus — footsteps/lands/jumps/fall
  // damage, muted by default) and DROPS (item landings, muted by default).
  // The levels persist in the kvstore
  // (voice_volume / guns_volume / utility_volume / c4_volume /
  // announcer_volume / footsteps_volume — prefs.go;
  // frontend-only keys), read in load() and applied on every input; the
  // VOICE mute is uiVoiceMutedAll (engine-owned, cards consume it) while
  // the mutes start from the saved Settings values (startMutes) and the popover
  // changes them for this replay only. sfx is null until startEngine proves the
  // sounds manifest is non-empty.
  let uiVoiceVol = $state(AUDIO_VOL_DEFAULT);
  let uiGunsVol = $state(AUDIO_VOL_DEFAULT);
  let uiUtilVol = $state(AUDIO_VOL_DEFAULT);
  let uiC4Vol = $state(AUDIO_VOL_DEFAULT);
  let uiAnnouncerVol = $state(AUDIO_VOL_DEFAULT);
  // The footsteps fader's default is FOOTSTEPS_VOL_DEFAULT (0.8 = 80 %, the same
  // default its pref read uses). The bus starts muted (startMutes.footsteps), and
  // the mute, never the fader, silences it.
  let uiStepsVol = $state(FOOTSTEPS_VOL_DEFAULT);
  // The drops fader (item landings — sfx.js itemLandCues, the diegetic drops bus).
  // Its default is the shared AUDIO_VOL_DEFAULT; the bus starts muted (startMutes.drops).
  let uiDropsVol = $state(AUDIO_VOL_DEFAULT);
  // The bottom-bar mutes (guns, utility, C4, announcer, footsteps, voice mute-all) persist: each
  // toggle writes its MUTE_PREFS key, the same key Settings > Audio & voice reads, and load() reads
  // them back as the starting mutes (startMutes). Per-player and team voice mutes stay session-only.
  // Footsteps start muted by default, as before.
  let startMutes = { ...MUTE_DEFAULTS };
  // Spatial audio mode (Settings > Audio & voice): 'attenuated' (the default, prefSpatial of an unset key) or
  // 'off' (today's audio). Read with the other audio prefs in load(); applied to the sfx engine when it is
  // constructed, and re-applied live when Settings changes it (onSpatialPrefChanged, subscribed in onMount).
  let uiSpatialMode = prefSpatial(null);
  let uiGunsMuted = $state(false);
  let uiUtilMuted = $state(false);
  let uiC4Muted = $state(false);
  let uiAnnouncerMuted = $state(false);
  let uiStepsMuted = $state(true);
  let uiDropsMuted = $state(true);
  let sfx = null;
  // Once-only flag: a failing spatial refresh logs on the first camera move
  // only (a drag fires many moves; the log must not flood).
  let spatialRefreshWarned = false;
  // The EARLY sfx AudioContext primed at load() entry (see load()'s
  // sound-manifest prime): created within the opening click's user
  // activation window so the first resume attempt is not born outside
  // it, then handed to the first createSfxEngine call — never re-used;
  // closed by closePrimeContext() when no engine ever adopts it.
  let primeCtx = null;
  // The voice TWIN of the sfx prime (also load() entry): the voice
  // context must be born inside the same opening-click activation
  // window — born later (setEnabled at engine construction, after the
  // async load) its device start is a synchronous resume() in the FIRST
  // replay interaction's frame (the measured first-click hitch that
  // read as "popovers hitching"). Adopted by the first createVoiceEngine
  // through audioContext; closePrimeVoiceContext() closes it when no
  // engine ever adopts it.
  let primeVoiceCtx = null;
  let sfxErr = $state('');
  // The volume popover: one Popover anchored to the volume-codicon
  // button (codicon-unmute, codicon-mute while audioAllMuted),
  // exactly like the loop control below.
  let volOpen = $state(false);
  let volAnchor = $state(null);

  // --- Player-card phase (spec 19–22, 26) -----------------------------------
  // State stream (handoff B): null until load() proves the match carries
  // one. An absent stream keeps it null — the cards render their "no
  // state" placeholders silently, exactly like a match that never had a
  // stream (no note, no nag).
  let stateIndex = $state(null);
  // Icons (handoff C): the manifest URL map the cards render <img> from
  // directly, plus the preloaded images (cards' `icons` Map and the
  // renderer's setIcons object). iconNote only when extraction failed —
  // cards then fall back to text labels automatically.
  let iconUrls = $state(null);
  let iconMap = $state(null);
  let iconNote = $state('');
  // The renderer wants { name: image } (iconFor does property lookups);
  // the preload gives a Map — one conversion at the push site, derived so
  // a late extraction re-pushes through the same expression.
  const iconObj = $derived(iconMap ? Object.fromEntries(iconMap) : null);
  // Voice metadata (handoff D): colors are a pure map over roster +
  // voice players; the speaking index arrives from getVoiceIndex's lanes
  // (~1 bucket per second) and fails soft to null (no rings, no crash).
  let speakIdx = $state(null);
  // Per-column voice mute (spec 22) — view-owned like uiVoiceMute: it
  // survives engine rebuilds and is re-applied in startEngine.
  const teamMuted = $state({ left: false, right: false });
  // Per-column radar show/hide (session-only, not persisted). false = shown,
  // the default; a hidden team's players are drawn only while an enemy can see them.
  // At most one team hidden: never both (toggleTeamHidden keeps it exclusive).
  const teamHidden = $state({ left: false, right: false });

  // Transport-bar mirror of the engine state (updated via onChange).
  let uiFrame = $state(0);
  let uiTick = $state(0);
  let uiPlaying = $state(false);
  let uiSpeed = $state(1);
  let uiFollow = $state(null);
  let uiLoopFrom = $state(-1);
  let uiLoopTo = $state(-1);
  let uiLoopOn = $state(false);
  // Skip-freeze mirror (the same transport-bar mirror as uiLoopOn): the
  // ENGINE owns the jump (skipFreeze + the rounds pushed in startEngine),
  // this drives the toolbar button and is persisted in the frontend-owned
  // `skip_freeze` pref (a kvstore key the view owns — such keys are not in
  // prefs.go). Default OFF; load() reads the pref before startEngine.
  let uiSkipFreeze = $state(false);
  let eventsOpen = $state(false); // a fresh replay opens with the feed collapsed
  // Theater mode (session-only, like eventsOpen — no pref, no route
  // query): hides the top bar, the transport AND the feed aside so the
  // stage fills the column; the stage's own exit button is the only
  // control left (it is never gated by any overlay gate — master or
  // per-element — or by the control group, so there is no softlock path
  // out).
  let theater = $state(false);
  // UI-overlay visibility: ONE object, FOUR independent elements —
  // score/timer + kill feed + chat (canvas layers, pushed to
  // renderer.setOverlayLayers as {score→hud, feed, chat}) and ctrl (the
  // stage's .rp-ctrl-list status rows — view-side only, gated in the
  // template). Persisted in the frontend-owned `ui_layers` pref together
  // with the player-trails flag (see restoreUiLayers / persistUiLayers); no
  // route query, no viewstate registry entry. The master renderer gate
  // (setOverlaysVisible) is NOT this: it is boolean `active` (the
  // keep-alive dock rule), and each element hides independently beneath
  // it. The button's armed look (eye-closed + warn) is a SUMMARY of the
  // five UI rows: it wears it only when ALL of them are off (uiAllOff).
  //
  // The decode (defaults, '' = all off, non-string = unset) lives in
  // lib/replay/uilayers.js; parseUiLayers builds both the initial state and
  // the restore path.
  const uiLayersInit = parseUiLayers(null);
  let uiHud = $state(uiLayersInit.hud);
  // The popover itself: same session-only flag + anchor pair as the
  // loop/speed/camera/overlays popovers above (reset in enterTheater AND
  // the keep-alive deactivation — a panel open at unmount time would
  // remount open over the stage).
  let uiOpen = $state(false);
  let uiAnchor = $state(null);
  // Player trails (renderer.setTrails): a UI row of the overlays popover,
  // OFF by default. Persisted with the other UI rows in the `ui_layers`
  // pref. The renderer owns the drawing; this flag is the view-side mirror
  // pushed on change and on renderer init.
  let uiTrails = $state(uiLayersInit.trails);
  // The trigger's SUMMARY state (documented on the button too): armed
  // (eye-closed + .warn) only when EVERY UI row of the popover is off
  // (score, feed, chat, stage, trails). Any row on → the plain open eye.
  // The Drops rows never count.
  const uiAllOff = $derived(!uiHud.score && !uiHud.feed && !uiHud.chat && !uiHud.ctrl && !uiTrails);
  // ONE toggle governs every filter surface in the panel (the Filters
  // button): the category dropdown, the game-events name picker, the
  // FilterBar scope, the saved-preset controls and Reset all show/hide
  // TOGETHER — none of it is piled in the open. Export is not a filter
  // and stays in the toolbar row above the panel.
  let filtersOpen = $state(false);
  let exportEl = $state(null); // the export <details> — menu close target
  // Category multi-select: the ONE dropdown in the filter panel (its
  // trigger is the Popover anchor, like the loop control below).
  let catsOpen = $state(false);
  let catsAnchor = $state(null);
  // Loop popover (spec 12): the from/to inputs + the loop toggle live in
  // one Popover anchored to the loop-codicon button.
  let loopOpen = $state(false);
  let loopAnchor = $state(null);
  // Speed + camera popovers: the SAME floating-popover pattern as the
  // loop control — the native <select>s read as foreign objects among
  // the icon buttons, so both became a trigger button + Popover with the
  // option buttons inside (they call the very same onSpeed / onCamMode
  // handlers the selects did).
  let speedOpen = $state(false);
  let speedAnchor = $state(null);
  let camOpen = $state(false);
  let camAnchor = $state(null);
  // Follow-player popover: the SAME .rp-pop-host / trigger / Popover /
  // .rp-pop pattern as the camera control above — it replaces the old
  // native <select> (a foreign object among the icon buttons, like the
  // speed/camera selects before it) and keeps its slot: only rendered
  // while camMode is 'follow'.
  let followOpen = $state(false);
  let followAnchor = $state(null);
  // The drop layers live in the overlays popover (the eye button, between
  // the camera selector and the volume): the SAME .rp-pop-host / Popover /
  // .rp-pop pattern as the camera pop,
  // but MULTI-select — checkboxes over exactly Guns / Utility / Kits (the
  // Categories .lm-cat-item checkbox rows are the row reference).
  // dropGuns/dropUtil/dropKits gate renderer.setDropLayers; ALL are OFF
  // by default (an unset pref = the feature is invisible), persisted in
  // one kvstore pref (drop_layers — a comma list, the frontend-owned
  // kvstore pref pattern).
  let dropGuns = $state(false);
  let dropUtil = $state(false);
  let dropKits = $state(false);
  const DROP_LAYERS = [
    { key: 'guns', label: 'Guns' },
    { key: 'util', label: 'Utility' },
    { key: 'kits', label: 'Kits' },
  ];
  // The three flags as ONE lookup, keyed like DROP_LAYERS — the popover
  // checkbox reads it by key (a guns/util ternary could not carry the
  // third layer), and the count is derived from the same object so the
  // two can never disagree.
  const dropLayerOn = $derived({ guns: dropGuns, util: dropUtil, kits: dropKits });

  let stageEl = $state(null);
  let canvasEl = $state(null);
  let bodyEl = $state(null); // .replay-body: the stage + its two team-card columns
  let ready = $state(false); // engine+renderer live (template gate)
  let live = true; // false after unmount — drops late async results
  // isCurrent — THIS instance's lib/current.js currency flag: `live` is the
  // one bit (cleanup() clears it), so an async response that lands after the
  // view went away is dropped by whenCurrent(isCurrent, …) exactly like the
  // load path's progressive reads drop theirs.
  const isCurrent = () => live;
  // Keep-alive resume flag (mini-player dock): recorded on DEACTIVATION —
  // the engine was playing, or the initial load is still in flight (a
  // fresh entry autoplays, so returning must play: shouldResumeOnReturn
  // is the one rule). Cleared when activation applies it. A deliberate
  // pause before leaving leaves it false → returning never resumes a
  // user's pause. While collapsed the caption's play/pause control OWNS
  // it directly (onMiniToggle writes it), so expand continues from
  // exactly the state the dock was left in — the old ▶-means-will-resume
  // marker display is superseded by that real control.
  let wasPlaying = $state(false);
  let scene = null; // the shared engine+renderer (lib/replay/scene.js)
  let engine = null;
  // The probe's file reporter for the current engine (probereport.js):
  // null = no reporter. teardown() stops it with reason 'close'.
  let probeStop = null;
  let renderer = null;
  // The extracted HE blast reach in world units (getGameSettings); null while unknown.
  let heBlastReachU = null;
  let input = null;
  let ro = null;
  let offChange = null;
  // The per-layer tile sets (radartiles.js) parallel to meta.layers, null where a layer
  // has none (no picture: the renderer's plain backdrop). Set by the pack stage;
  // the renderer and the no-picture note read it.
  let layerTiles = $state.raw(null);
  // The map's door geometry (pack stage — GET /api/doorgeom/<map>,
  // fail-soft null): pushed to the renderer beside the pack in
  // startEngine. Plain let.
  let doorGeom = null;
  // The map's learned elevation index (READ FRESH PER OPEN — its own
  // preload stage, never the pack's: the background floor scan announces
  // nothing, so a document held by the memoized bundle would serve
  // pre-scan floors across replay opens; see preload.js startElevation,
  // which reads the analysis stream's floors block — the same bytes GET
  // /api/elevation/<map> serves, built by replay/elevation.js, fail-soft
  // null): pushed to the renderer beside the pack in startEngine. Plain
  // let, like doorGeom.
  let elevation = null;

  const frames = $derived(data ? data.frames : (meta?.frames || 0));

  // Scrubber timer (spec 15): OVERALL GAME TIME — elapsed / total,
  // computed from the position stream (data.ticks[0] →
  // data.ticks[frames-1]) at the match tick rate and rendered m:ss /
  // m:ss by the canonical fmt.js fmtClock (MM:SS via fmtRoundReadout).
  // The round at the playhead leads: "R1 | 02:05 / 31:40" (the mini bar
  // renders this same string). The frame/tick detail rides the readout's
  // title tooltip only.
  const scrubTime = $derived.by(() => {
    if (!data || !data.frames || !data.ticks) return '—';
    const tr = normTickRate(meta?.tickRate);
    const t0 = data.ticks[0];
    const t1 = data.ticks[data.frames - 1];
    const cur = data.ticks[Math.min(Math.max(0, uiFrame), data.frames - 1)];
    return fmtRoundReadout(roundAtTick(rounds, cur)?.number, tickSeconds(cur - t0, tr), tickSeconds(t1 - t0, tr));
  });

  // Loop bounds are typed as TIME, not frames: the popover's inputs and
  // the control group's `loop:` row both speak OVERALL MATCH TIME — fmt.js
  // fmtClock over tickSeconds measured from the stream's first tick, the
  // SAME basis as scrubTime above (a "1:00" here is the minute the
  // scrubber shows "1:00"). The engine keeps FRAMES (uiLoopFrom/uiLoopTo
  // stay the mirror of engine.state.loopFrom/loopTo — the wrap logic
  // consumes those); these two derive the DISPLAYED
  // strings from that mirror, so any engine-side change (toggleLoop's
  // default interval, a setLoop from elsewhere) re-renders them.
  const loopClockOf = (frame) => {
    if (!data || !data.frames || !data.ticks || frame < 0) return '';
    const t0 = data.ticks[0];
    const i = Math.min(Math.max(0, frame), data.frames - 1);
    return fmtClock(tickSeconds(data.ticks[i] - t0, normTickRate(meta?.tickRate)));
  };
  const loopFromText = $derived(loopClockOf(uiLoopFrom));
  const loopToText = $derived(loopClockOf(uiLoopTo));

  // The map's content notice (a map Spectra does not support has no picture): the
  // note says why and what clears it, in place of the generic no-picture line.
  let mapContentLine = $state('');
  const packNote = $derived.by(() => {
    if (mapContentLine) return mapContentLine;
    if (!matchMap) return 'Map name unknown — showing a plain grid';
    if (!pack || !layerTiles) return S.common.noPicture;
    return '';
  });

  // --- Landmark feed ---------------------------------------------------------
  // The route query IS the filter state (single source of truth — the
  // controls navigate, they never keep a second copy).
  const filter = $derived(parseLandmarkFilter(query));
  const filterKey = $derived(JSON.stringify(serializeLandmarkFilter(filter)));
  const backPath = $derived(query.back || '');

  // THE world dataset (lib/replay/world.js): the drawable-kind anchors
  // with their side channels, the canonical world normalization and the
  // kit evidence — fetched ONCE per match in load(), pushed ONCE in
  // startEngine, identity stable for the session. null until the load
  // lands (drawNorm/kitEv below read through it: no world → no rows, no
  // card claims a kit — tri-state `kit`: null = unknown).
  let world = $state(null);
  // The SCRUBBER-MARKER answer: the event ids matching the CURRENT feed
  // filter (markerRows — the typed rows, unpaged; null until the first
  // answer lands, an empty Set when the answer is empty/unreadable).
  // The marker derived intersects the world rows with it, so markers can
  // only ever be a SUBSET of the list.
  let markerKeys = $state(null);
  // The match's sound_events rows (footsteps/lands/jumps/fall damage) —
  // fetched ONCE in load(), ONLY after GetSoundEventPresence proved the
  // match has any (presence-zero matches keep this [] and their footsteps
  // stay silent), and pushed to the sfx engine beside rounds/landmarks.
  let soundRows = [];
  // Connection rows (player_connect / player_disconnect / bot_takeover —
  // presence AND control re-assumption), fetched once
  // per match beside the world dataset: the roster keeps a slot for a player who
  // disconnects mid-demo AND for a bot that joins late, so without them
  // the columns grow a phantom card (the nuke demo's sixth CT) — and for
  // a BOT these rows are the only evidence that it is covering a
  // disconnected human (playercard.js presentAt; the coverage window's
  // end is the bot_takeover row, owner report 2026-11-18). Fail-soft like
  // the world load: any failure lands [] and every HUMAN card stays visible;
  // a bot card then stays hidden, because the replay exception needs
  // positive evidence (bots fail toward NOT listed).
  let connRows = $state([]);
  const connIndex = $derived(indexConnections(connRows));
  // Flash-white overlay rows {slot, tick, ms} — the blind events joined
  // with their narrow flash-duration read in load() (plain let: only
  // startEngine reads it, no rendering depends on it). Empty = no
  // overlay; any fetch failure lands here as [].
  let blindRows = [];
  // In-game chat lines for the canvas chat (fetch: round -1 = ALL
  // rounds; the renderer scopes them per round at the playhead). Plain
  // let like blindRows: only startEngine reads it — empty = no chat,
  // any fetch failure lands here as [] (fail-soft, never a load error).
  let chatLines = [];
  // THE feed's raw pages — one slot per feed job (feedJobs' `key`):
  // { job, rows, hasMore }. Fed by pullFeed (the initial load AND load
  // more — feed.js owns the paging rule), read by composeFeedRows (the
  // list derivation). The view holds it only because Svelte needs $state
  // for reactivity; the SHAPE and the rules live in feed.js.
  let feedPages = $state({});
  let feedLoading = $state(false);
  let feedSettled = $state(false);
  let feedError = $state('');
  // A failed read of the filter's weapon list (FilterBar): its own line, cleared by its ✕.
  let filterError = $state('');
  let gen = 0; // feed generation — drops stale async results
  // Bumped when a live analysis rewrite drops the stream memos (the
  // spectra:analysis-done refresh): the fetch effect below reads it, so the
  // pages and the marker answer re-pull through the SAME path a filter change
  // takes — one fetch site, no second pull in the view.
  let feedRefresh = $state(0);

  let feedF = null; // the filter the loaded feed belongs to (load-more)

  const rbn = $derived(roundsByNumber(rounds));

  // Fetch effect: re-runs only when the SERIALIZED filter changes (the
  // query object identity changes on every route write — the string key
  // keeps unrelated query churn, e.g. sel dropping, from refetching).
  // THE job list (feedJobs — feed.js) is both the enabled check and the
  // work: one gate per source, one page slot per job, one promise per
  // job. Nothing here composes query params — runFeedJob does, through
  // buildFeedQuery.
  $effect(() => {
    const key = filterKey;
    void feedRefresh; // analysis-done epoch: read for reactivity only — a live
    // rewrite dropped the stream memos behind these pages, so this effect IS
    // the re-pull (the same body a filter change runs).
    const f = parseLandmarkFilter(JSON.parse(key));
    const my = ++gen;
    feedF = f;
    feedPages = {};
    feedError = '';
    feedSettled = false;
    markerKeys = null; // the marker answer for THIS filter (below)
    const jobs = feedJobs(f);
    const reads = jobs.map((job) => pullFeed(f, job, 0, false, my));
    // The marker answer rides the SAME composed query (see fetchMarkerKeys)
    // — the feed and the scrubber can no longer disagree about which rows
    // match. No event job → the list holds no event rows, so the marker
    // set is EMPTY (never an unfiltered answer: an empty kinds list would
    // mean "every kind" in the store's contract).
    if (jobs.some((j) => j.source.id === 'event')) reads.push(fetchMarkerKeys(f, my));
    else markerKeys = new Set();
    feedLoading = reads.length > 0;
    Promise.allSettled(reads).then(() => {
      if (my === gen) {
        feedLoading = false;
        feedSettled = true;
      }
    });
  });

  // pullFeed — one source job's page into its slot (the initial load and
  // load-more both go through runFeedJob, so the paging rule lives in
  // feed.js). `append` grows the slot's rows; the generation guard drops
  // a stale answer that lands after the filter changed.
  function pullFeed(f, job, offset, append, my) {
    return runFeedJob(id, f, job, offset)
      .then((page) => probeTimed('feed.commit', () => {
        if (my !== gen) return;
        const prev = feedPages[job.key];
        feedPages = {
          ...feedPages,
          [job.key]: {
            job,
            rows: append && prev ? [...prev.rows, ...page.rows] : page.rows,
            hasMore: page.hasMore,
          },
        };
      }))
      .catch((e) => {
        if (my === gen) feedError = errText(e);
      });
  }

  // fetchMarkerKeys — THE scrubber-marker answer: the event ids matching
  // the CURRENT filter, keys-only and UNPAGED (store.GetEventKeys
  // ignores Limit/Offset — the list's page cap must never truncate the
  // markers). It composes through buildFeedQuery — THE one filter →
  // query composer — so the marker set IS the list's answer by
  // construction (the Go side shares one clause builder, store.
  // eventWhere). Recorded as a Set of event ids; the marker derived
  // intersects the world rows with it, so a marker can only ever be a
  // row the LIST also matches (the owner's ruling: the scrubber follows
  // the FULL filter — cats, rounds, player, side, team, killRole, bbox,
  // weapon, distance, headshot).
  function fetchMarkerKeys(f, my) {
    return markerRows(id, f)
      .then((rows) => {
        if (my !== gen) return;
        // Keyed by events.seq (the world rows carry seq, not a global id). The
        // death drops are already left out (markerRows): a drop shares its
        // kill's seq and never draws a marker.
        markerKeys = new Set(rows.map((r) => r.seq));
      })
      .catch(() => {
        // Fail-soft: an unreadable answer is an EMPTY marker set (no
        // markers), never an unfiltered one — markers are a subset of
        // the list by construction, and an error must not widen that.
        if (my !== gen) return;
        markerKeys = new Set();
      });
  }

  // "Load more" — one pull per page slot that still has more (each
  // source pages itself; the chat read is unpaged and never lands here).
  function loadMore() {
    const f = feedF;
    if (!f) return;
    const my = gen;
    const jobs = new Map(feedJobs(f).map((j) => [j.key, j]));
    for (const [key, slot] of Object.entries(feedPages)) {
      if (!slot.hasMore) continue;
      const job = jobs.get(key);
      if (job) pullFeed(f, job, slot.rows.length, true, my);
    }
  }

  const hasMore = $derived(Object.values(feedPages).some((p) => p.hasMore));

  // The merged, categorized, chronological feed — ONE derivation in
  // feed.js: each source's rows normalized under the CURRENT filter (the
  // enabled-claim stamp) and the merge with the SOURCES' own ranks/seq
  // keys, on top of the category opt-in rules and the round-range
  // scoping already in the query.
  const feedRows = $derived(
    composeFeedRows(feedPages, {
      roundsByNumber: rbn,
      cats: filter.cats,
    }),
  );

  // The LIST's rendered rows: composed rows minus the disconnect-self-kill
  // artifact (feed.js feedDisplayRows — THE rule, owner ruling 2026-11-18:
  // a disconnect shows JUST its disconnect line, human or bot). The list
  // renders listRows; the composed feedRows stay raw underneath for the
  // CSV/JSON exports and the ?sel= deep link (records stay records).
  const listRows = $derived(feedDisplayRows(feedRows));

  // The feed count as the rail toggle prints it ("185", "185+" while a
  // page is still loading) — the ONE spelling: the expanded header's
  // number and the collapsed handle's title/aria-label both use it.
  // Counts what the LIST shows (listRows), so the printed number never
  // includes a row the list suppresses.
  const feedCountLabel = $derived(String(listRows.length) + (hasMore ? '+' : ''));

  // WORLD dataset rows — world.rows alias (world.js owns the fetch AND
  // the normalization: normalizeWorld takes no filter, applies no claim
  // gate and stamps no category, so this derived has ONE dependency
  // (world) and its identity is stable across every filter edit — the
  // live-stats cursor keys off it, see livestats.js' reset key). The
  // claim gate is a FEED concept (rowCategory → feedRows above); the
  // world consumers (renderer, sfx, kit evidence, decoy plan, live
  // stats) take buckets/kinds only.
  const drawNorm = $derived(world ? world.rows : []);

  // The defuse-kit evidence — built ONCE inside world.js (both inputs
  // are match-static: the anchor rows and the buytime_ended boundary,
  // fetched together in loadWorld). Two consumers:
  //   renderer  setKitEvidence pushes it beside setLandmarks (the
  //             precomputed [from,to) windows the kit marker reads);
  //   cards     hasKitAt(steamId, tick) in cardColumns → PlayerCard's
  //             tri-state `kit` prop.
  // null until the world lands: an unknown answer, never a guessed one.
  const kitEv = $derived(world ? world.kitEv : null);

  // Scrubber markers — TWO passes over ONE transform (the owner's
  // ruling: "round-start ticks always draw regardless of filter, and are
  // the only tick marks (round-win tick removed)").
  //
  // Pass 1 — ROUND-START TICKS, UNCONDITIONAL: every round in the loaded
  // rounds list (the round ribbon's data; rounds[].startTick IS the
  // round_start event tick — store round rows) draws its 'tall' tick
  // here, from the match's OWN round rows and NEVER from the filtered
  // marker answer — so it is independent of the enabled feed categories
  // and of every other filter field (kills-only, footsteps-only, no
  // categories at all: the round ticks are still there). Derived from
  // `rounds` rather than requested through the marker query on purpose:
  // structurally immune to the filter, no second query, and it cannot
  // disagree with the ribbon. The list arrives async with load(), so the
  // ticks appear when the rounds land; a round whose start tick falls
  // outside the position stream draws NOTHING — a tick position is never
  // invented (same bounds rule as the event markers below).
  //
  // Pass 2 — THE LIST'S OVERVIEW (unchanged): a marker is a world row
  // whose id is in the marker ANSWER — the same EventFilter the list
  // fetches with (fetchMarkerKeys → store. GetEventKeys, which shares
  // queryEvents' clause builder), so cats, rounds, player, side, team,
  // killRole, bbox, weapon, distance and headshot all apply here
  // EXACTLY as they do to the list. The old client-side gates are gone
  // on purpose: a bbox/weapon/hs arrival used to leave markers on the
  // map while the list read "No events match", and re-implementing the
  // SQL in JS would drift against its pins (the side/team keys are DB
  // joins). Chat/generic rows never intersect — the world is event kinds
  // only — so markers stay event-only. Precomputed buckets — no
  // classification at runtime.
  const markers = $derived.by(() => {
    if (!data || !data.frames) return [];
    const t0 = data.ticks[0];
    const t1 = data.ticks[data.frames - 1];
    const span = Math.max(1, t1 - t0);
    const out = [];
    // Pass 1 — the round-start ticks (the ruling above), one per round
    // row with a usable start tick inside the stream.
    for (const r of rounds) {
      if (!r || !Number.isFinite(r.startTick)) continue; // never a guessed position
      if (r.startTick < t0 || r.startTick > t1) continue;
      out.push({ cls: 'tall', pct: ((r.startTick - t0) / span) * 100, round: r.number });
    }
    if (!drawNorm.length || !markerKeys) return out; // the event pass may still be in flight
    // The ONE client-side rule the list applies to the same rows (the
    // SQL has neither): the countedOnly category rule — keeping it is
    // what makes markers a SUBSET of the list rather than a parallel
    // answer. (The renderer's WORLD layers stay unfiltered: the map
    // always shows the full spatial context — see the drawNorm comment.)
    for (const l of drawNorm) {
      if (!markerKeys.has(l.seq)) continue; // THE filter answer (keyed by seq)
      // Round rows never draw from the filtered answer: round-start
      // ticks are owned by pass 1 (a second tick at the same position
      // would duplicate it AND re-couple the tick to the filter), and
      // the round-win tick is REMOVED from the scrubber entirely (the
      // ruling). round_end keeps its category, its feed rows and its
      // map/world presence — only the scrubber's tick rendering goes.
      if (l.kind === 'round_start' || l.kind === 'round_end') continue;
      const cat = categoryById(categoryOfKind(l.kind));
      if (cat && cat.countedOnly) {
        const r = rbn.get(l.round);
        if (r && !isCounted(r)) continue;
      }
      // The ONE bucket → marker mapping (landmarks.scrubberMarkerClass —
      // the contract src/lib/landmarks.test.js pins): the typed grenade
      // buckets (smoke/fire/flash/he) count as 'det' alongside
      // explode/detonation; drop/pickup/damage and 'land' (a grenade
      // ACTIVATION — its explosion carries the det marker) carry no
      // marker ('').
      const cls = scrubberMarkerClass(l.bucket);
      if (!cls) continue;
      if (l.tick < t0 || l.tick > t1) continue;
      out.push({ cls, pct: ((l.tick - t0) / span) * 100 });
    }
    return out;
  });

  // Loop-bound ticks (the bottom edge of the scrubber, mirroring the
  // round-start ticks above it). Only while the loop is on; the bounds
  // are FRAMES (uiLoopFrom/uiLoopTo, -1 when unset), so they take the
  // scrubber's own frame→percent mapping: the range input runs 0 …
  // frames-1 linearly.
  const loopMarkers = $derived.by(() => {
    if (!uiLoopOn || !data || !data.frames) return [];
    const span = Math.max(1, data.frames - 1);
    const out = [];
    for (const f of [uiLoopFrom, uiLoopTo]) {
      if (f < 0) continue;
      out.push({ pct: (Math.min(f, span) / span) * 100 });
    }
    return out;
  });

  // --- Selection + detail ----------------------------------------------------
  let selected = $state(null); // normalized landmark row
  let detail = $state(null); // EventDetail payloads (event source only)
  let detailError = $state('');
  let payloadRaw = $state(false);
  let payloadQuery = $state('');
  let copied = $state(false);
  let entrySel = $state(''); // ?sel= from the entry URL (applied once)
  let entrySelTick = 0; // its tick when it resolves before the engine is up
  // The DEFAULT entry tick when the URL makes no time promise (no valid
  // ?tick= — the round scope is filter state and never a promise):
  // load() resolves it once — the FIRST counted round's start (frame 0
  // when no counted round carries a usable start). It is not reactive on
  // purpose: it decides where a replay LAUNCHES, not where an in-session
  // filter change lands (those never re-run startEngine).
  let entryDefaultTick = 0;
  // $state: the ?sel= effect below reads these in its guard, and load()
  // (onMount) assigns entrySel AFTER that effect's first run — as plain
  // lets the assignment was invisible to Svelte and the effect ran its
  // one dependency-free pass with entrySel '' (the deep link never
  // selected). Reactive, the assignment wakes the effect exactly once
  // and selApplied's write settles it.
  let selApplied = $state(false);
  // The LAST-APPLIED entry seed — the ONE record both seed-application
  // paths write: startEngine's fresh-mount block (seeds it with the mount
  // resolution) and the keep-alive's seed watcher below (records every
  // resolution it sees). { seek: number|null, loop: {from,to}|null } —
  // exactly nav.entrySeed's shape. Reactive like wasPlaying so the
  // watcher can read it through untrack (its own write must never
  // retrigger the effect); nothing renders from it.
  let appliedSeed = $state({ seek: null, loop: null });

  // The selected chat row's channel tag for the detail pane's Kind field
  // — the chat CHANNEL side-indicated per THE display rule: '[ALL]' for
  // all chat, the speaker's side '[T]'/'[CT]' for team chat (teams.playerSideAt
  // over the inputs this view has). A team row whose side can't be
  // resolved falls back to the bare word 'TEAM' — the channel still shows,
  // but never a guessed bracket; system rows (channel '') show nothing.
  const selectedChatChannel = $derived.by(() => {
    if (!selected || selected.source !== 'chat') return '';
    const tag = chatTag(selected.channel || '', playerSideAt(players, roundSides, selected.round, selected.steamId, selected.who));
    if (tag) return tag;
    return selected.channel === 'team' ? 'TEAM' : '';
  });

  async function select(row) {
    detailError = '';
    copied = false;
    payloadRaw = false;
    payloadQuery = '';
    selected = row;
    detail = null;
    if (row.source === 'event') {
      try {
        const details = await loadDetailsStream(id);
        if (!details) throw new Error('replay details unavailable');
        detail = { ...row, ...detailOf(details, row.seq) };
      } catch (e) {
        detailError = errText(e);
      }
    }
  }

  function closeDetail() {
    selected = null;
    detail = null;
    detailError = '';
  }

  // Entry selection: a deep link's ?sel= opens the landmark (typed
  // events resolve by id even beyond the loaded pages) and — only when
  // the URL makes NO ?tick= promise (seekEntry's guard: the tick/loop
  // seed owns the position, landing at the LOOP's start when ?loop=
  // accompanies the tick) — seeks the replay to its tick. Selection
  // during the session never seeks (the user's playback context is
  // preserved); ▶ is the explicit seek action. The RESOLUTION
  // is feed-shape (feed.entrySelection: the row already in the list, or
  // the event id to fetch — feed.fetchEntryRow); this effect is the
  // CHROME half that applies it (selection state + the seek).
  $effect(() => {
    if (!entrySel || selApplied) return;
    feedRows;
    const pick = entrySelection(entrySel, feedRows);
    if (pick && pick.row) {
      selApplied = true;
      select(pick.row);
      seekEntry(pick.row.tick);
      return;
    }
    if (!feedSettled) return;
    selApplied = true;
    if (pick && pick.seq) {
      // The enabled-claim stamp takes the category set CURRENT at
      // resolution (a one-shot: this effect never re-runs for it).
      fetchEntryRow(id, pick.seq, filter.cats)
        .then((hit) => {
          if (!hit) return;
          selected = hit.row;
          detail = hit.detail;
          seekEntry(hit.detail.tick);
        })
        .catch(() => {});
    }
  });

  // seekEntry applies the entry ?sel= seek now when the engine is up,
  // else remembers it for startEngine: the feed routinely settles BEFORE
  // the position data loads, and an unguarded `engine?.seekTick` would
  // silently no-op there — leaving the replay on the first frame instead
  // of the linked landmark.
  // THE GUARD (owner ruling 2026-11-18): when the URL carries a ?tick=
  // promise, the tick/loop seed OWNS the position — startEngine (or the
  // keep-alive's seed watcher) has already landed it (at the LOOP's
  // start when ?loop= accompanies the tick), and a ?sel= re-seek to the
  // landmark would jump PAST that landing — in-range of the armed loop,
  // so it would not even cancel it, silently violating the loop-start
  // rule. A pure ?sel= deep link (no ?tick=) keeps seeking its landmark
  // exactly as before: the guard reads entrySeed — THE same resolution
  // source both appliers use — never a second interpretation.
  function seekEntry(tick) {
    if (entrySeed(query, rounds).seek != null) return;
    if (engine) engine.seekTick(tick);
    else entrySelTick = tick;
  }

  async function copyText(text) {
    try {
      await copyClipboard(text);
      copied = true;
      setTimeout(() => (copied = false), 1500);
    } catch (e) {
      detailError = errText(e);
    }
  }

  function copyDetail() {
    if (!detail) return;
    copyText((detail.detailJson || '') + (detail.rawJson ? '\n' + detail.rawJson : ''));
  }

  function copyPayload() {
    if (selected) copyText(selected.payloadJson || '');
  }

  // --- Navigation (URL-backed) ----------------------------------------------
  // Every filter change navigates: serialize + preserve the entry
  // context (tick/loop/back/follow) + write the hash. sel is entry-only — it is not
  // re-pinned on later filter changes (selection stays local).
  // keepFollow=false drops the follow param (releaseFollow — the followed
  // card's click; the control-group indicator carries no dismiss control
  // anymore), so a preserved entry context cannot
  // re-arm it.
  // keepLoop=false drops the loop param instead (the range-edit rule —
  // see onLoopTime): after the user edits a bound the URL must mirror
  // the ENGINE's loop, never resurrect the pre-edit entry range.
  function navigateFilter(next, { keepFollow = true, keepLoop = true } = {}) {
    const q = serializeLandmarkFilter(next);
    if (query.tick) q.tick = query.tick;
    if (keepLoop && query.loop) q.loop = query.loop;
    if (query.back) q.back = query.back;
    if (keepFollow && query.follow) q.follow = query.follow;
    const target = buildHash(`/replay/${id}`, q);
    if (location.hash !== '#' + target) nav(target);
  }

  function toggleCat(catId) {
    const cats = filter.cats.includes(catId)
      ? filter.cats.filter((c) => c !== catId)
      : [...filter.cats, catId];
    navigateFilter({ ...filter, cats });
  }

  function resetFilters() {
    navigateFilter(defaultFilter());
  }

  // FilterBar commits its own (typed/scope) subset — cats ride along
  // untouched (Q3a: the gname picker is gone).
  function onBarFilter(next) {
    navigateFilter({ ...filter, ...next });
  }

  // goBack — the ?back= origin exit: Minimize's WHOLE behavior (collapse
  // to the keep-alive dock — App keeps the instance on the same-id match
  // route, resume semantics unchanged) and Close's first half (exit to
  // the origin before the teardown). The origin itself is unchanged —
  // every entry still stamps ?back=, and expandReplayHash rewrites it
  // on each dock cycle.
  function goBack() {
    nav(backPath ? '/' + backPath : `/match/${id}`);
  }

  // Minimize — the topbar button: the dock hook first (App docks the
  // instance), then the same back-origin exit goBack performs.
  function minimize() {
    onMinimize?.();
    goBack();
  }

  // closeInstance — the topbar Close cell (the cluster's leftmost):
  // EXIT to the back origin (the same goBack destination Minimize uses)
  // and TEAR THE INSTANCE DOWN through App's closeReplay — the onClose
  // prop is the collapsed dock X's exact alive=null handler, reused,
  // never forked: no dock is left behind, the route lands on the match
  // view, and the next replay entry mounts FRESH. Navigate FIRST:
  // goBack reads the live query.back (alive=null swaps the captured
  // query to {}), and the hashchange is async — both run in this tick
  // and nextReplayAlive(prev = null) agrees with either order.
  // stopPropagation rides along inside closeReplay (harmless while
  // expanded — the wrapper's expand handlers are null when active).
  function closeInstance(e) {
    goBack();
    onClose?.(e);
  }

  // --- Export (native save dialog — lib/save.js) -----------------------------
  // Cancel is a silent no-op by contract (save.js resolves ""); genuine
  // failures (the dialog itself, the backend write) surface in the feed's
  // own error line (feedError) — the export's status area, dismissible in
  // place — never only in the console.
  async function download(filename, mime, text) {
    try {
      await downloadText(filename, mime, text);
    } catch (e) {
      feedError = 'Export failed: ' + errText(e);
    }
  }

  // The single export button's menu (CSV/JSON) closes itself after a
  // pick — canonical path either way: csv.js toCSV → download.js
  // downloadText → save.js native dialog.
  function closeExport() {
    if (exportEl) exportEl.open = false;
  }

  // The export is the FEED's rows only (Q3a: no chat can reach it — the
  // chat line is composed by the row's own renderer, not here).
  function exportCSV() {
    closeExport();
    return download(
      `match-${id}-events.csv`,
      'text/csv;charset=utf-8',
      toCSV(landmarkExportRows(feedRows)),
    );
  }

  function exportJSON() {
    closeExport();
    return download(
      `match-${id}-events.json`,
      'application/json',
      JSON.stringify(feedRows, null, 2),
    );
  }

  // Feed reveal on FILTER ARRIVAL (the product-owner rule): entering the
  // replay with a non-default landmark filter must open the landmark feed
  // rail so the drill's effect is visible. THE decision is the pure helper
  // landmarks.shouldRevealFeed (non-default AND different from the filter
  // this instance already had) — this block is only its WIRING, placed
  // where Replay learns its query:
  //   - MOUNT: the effect's first run (App mounts the instance active);
  //   - KEEP-ALIVE ACTIVATION: App's `active` prop flipping false→true —
  //     the collapsed dock expanding, which is how the Heatmaps region
  //     drill reaches a live instance.
  // The effect tracks BOTH subscriptions (`active` + the filter) and
  // tells arrival from in-session churn with the plain `revealActive`
  // flag: only an arrival run DECIDES; a query edit that keeps `active`
  // true (the Filters bar, navigateFilter) just re-baselines the recorded
  // filter — so in-session edits never force the rail open, and a rail the
  // user deliberately closed stays closed for an unchanged filter. While
  // inactive the record is frozen (the arrival compares against what the
  // instance last showed), which is exactly why the dock expand —
  // expandReplayHash re-arrives with the instance's OWN captured filter,
  // same filter — never forces it open. Entry context that is not a
  // filter (?tick=/?loop=/?sel=/?back=/?follow=) never reaches the
  // helper: `filter` is the parsed LANDMARK FILTER alone, so watch links
  // arrive silently.
  let revealFilter = null; // the filter this instance last had while active
  let revealActive = false; // was `active` true on the previous run?

  $effect(() => {
    const isActive = active; // subscription: keep-alive activation
    const f = filter; // subscription: the arriving query
    if (!isActive) {
      revealActive = false;
      return;
    }
    const arriving = !revealActive;
    revealActive = true;
    if (arriving && shouldRevealFeed(revealFilter, f)) {
      // Feed AND filter panel open together (both live inside the expanded
      // rail) — a scoped arrival shows the scope it arrived with: the
      // former entry rule ("a scoped deep link opens the filter panel")
      // now gated by the new reveal condition.
      filtersOpen = true;
      eventsOpen = true;
    }
    revealFilter = f; // re-baseline on EVERY active run (edits included)
  });

  // --- Saved filter presets (Replay-owned prefs, lib/replay/prefs.js) ----------
  let saved = $state([]);
  let savedSel = $state('');
  let savedError = $state('');

  async function refreshSaved() {
    try {
      saved = await replaySavedFilters.list();
      if (savedSel && !saved.some((s) => String(s.id) === savedSel)) savedSel = '';
    } catch (e) {
      savedError = errText(e);
    }
  }

  $effect(() => {
    refreshSaved();
  });

  function applySaved() {
    const s = saved.find((x) => String(x.id) === savedSel);
    if (!s) return;
    try {
      const parsed = JSON.parse(s.filterJson || '{}');
      savedError = '';
      navigateFilter(parseLandmarkFilter(parsed));
    } catch (e) {
      savedError = 'Saved filter is not valid JSON: ' + errText(e);
    }
  }

  async function saveCurrent() {
    const name = prompt('Save current filter as:');
    if (!name) return;
    try {
      const row = await replaySavedFilters.save(name, JSON.stringify(serializeLandmarkFilter(filter)));
      await refreshSaved();
      if (row) savedSel = String(row.id);
      savedError = '';
    } catch (e) {
      savedError = errText(e);
    }
  }

  // The one confirmation modal (ConfirmDialog.svelte) gates the removal of
  // a saved filter preset — a preset is stored and cannot be restored.
  // Cancel, Escape and a backdrop click delete nothing.
  let confirmDlg = $state(null);

  // --- Export video (settings popup; see components/ExportVideoDialog.svelte) ---
  // The popup offers the match's rounds as the interval (first to last round
  // by default). Export settings are never read from the live view: the rounds
  // are the match's facts, not a view toggle.
  let exportOpen = $state(false);
  // The export preference as stored (null when absent): read before the popup opens.
  let exportRemembered = $state(null);
  async function openExport() {
    exportRemembered = decodeRememberedExportSettings(await getPref(REPLAY_PREF.exportSettings).catch(() => null));
    exportOpen = true;
  }
  // The sound decode budget for an export: the replay's load gate uses 8 s, a
  // whole render's sounds get longer before the first audio block.
  const EXPORT_DECODE_TIMEOUT_MS = 120000;

  // Start: the export job (lib/replay/exportjob.js) runs in the background. The
  // host asks for the destination with the native save dialog BEFORE any
  // session opens; refusing the dialog starts nothing. The job reads the
  // replay's data through these values only, never the DOM, so it outlives
  // this view.
  // The export runs in a second window (lib/replay/exportwindow.js): this view
  // keeps playing, and the window opens the same replay with the request. If the
  // window cannot open, the job runs in this window (exportjob.js).
  // The export window waits for the analysis read to settle (analysisGate.js, bounded),
  // so frame 0 has the team rows. The wait shows in the export window's panel, and
  // closing that window cancels it. This window only opens the export window.
  async function onExportStart(settings) {
    exportOpen = false;
    try {
      startVideoExportJob(exportRequest(settings), { exportWindow: exportWindowIO, replayId: id, settings, analysisGate });
    } catch (e) {
      feedError = 'Export failed: ' + errText(e);
    }
  }

  // cardStateOf(): the card model's mute / follow / voice inputs, live.
  function cardStateOf() {
    return {
      voiceMutedAll: uiVoiceMutedAll,
      teamMuted,
      voiceMute: uiVoiceMute,
      volumes: uiVoiceVolPlayer,
      followSlot: uiFollow,
    };
  }
  // rendererView(): the replay's value bag, every input the scene push takes,
  // read as the live view reads it now. The live push composes it with no
  // overrides (composer.js composeRendererInputs); the export receives it as its
  // viewInputs and composes it with the export's named overrides (exportHost.js).
  function rendererView() {
    return {
      rounds,
      skipFreeze: uiSkipFreeze,
      pack,
      packTf,
      layerTiles,
      doorGeom,
      elevation,
      world,
      decoyPlan: () => decoyPlanFor(),
      blindRows,
      chatLines,
      iconObj,
      playerColors: playerColorSlots,
      speakIdx,
      speakingFor,
      sideInsets: measureSideInsets,
      teamHiddenOf,
      playerConnected,
      stateIndex,
      sideIndex: sideIdx,
      bullets: () =>
        probeTimed('bullets.render', () =>
          deriveBullets(stateIndex, { ticks: data.ticks, rounds, tickRate: meta?.tickRate }),
        ),
      cameraMode: rendererCam(),
      dropLayers: { guns: dropGuns, util: dropUtil, kits: dropKits },
      overlayLayers: { hud: uiHud.score, feed: uiHud.feed, chat: uiHud.chat },
      trails: uiTrails,
      overlaysVisible: active,
      cardState: cardStateOf(),
      // The player cards' inputs (replay/cardmodel.js, the canvas card port in
      // replay/exportCards.js): the column membership, the column names, the
      // live stats stream, the voice index and the card icons.
      cardGroups,
      cardTeamNames: { left: leftTeamName, right: rightTeamName },
      analysisStats,
      speakIdx,
      // The HUD payload at a tick (the live view's per-engine-change setHud
      // push, replayed per frame by the export: exportHost.js).
      hudFor,
      cardIcons: iconMap,
      // The export's radar gate for a hidden team: the enemy-visibility ranges of
      // the slot's player at the tick (the live radarPresence reads the same).
      enemyRanges: enemyRangesAt,
      // The opponent-dead override (the radar gate reads the same rule).
      opponentDead: opponentDeadAt,
    };
  }

  // The export popup's roster: one voice row per player, and the column each
  // player stands in (the live card columns: left = CT, right = T).
  const exportRoster = $derived(
    players
      .map((p, slot) => ({
        steamId: p && p.steamId != null ? String(p.steamId) : '',
        name: (p && p.name) || `slot ${slot}`,
        color: p ? p.color ?? null : null,
        team: teamOfSlot(cardGroups)(slot),
      }))
      .filter((r) => r.steamId),
  );

  function exportRequest(settings) {
    return {
      settings,
      replay: {
        matchId: id,
        tickRate: meta?.tickRate,
        durationTicks: meta?.durationTicks,
        data,
        players,
        rounds,
        viewInputs: rendererView(),
        cueInputs: {
          landmarkRows: world?.rows || [],
          teams: analysisTeams,
          soundEvents: soundRows,
          bullets: deriveBullets(stateIndex, { ticks: data.ticks, rounds, tickRate: meta?.tickRate }),
          decoyPlan: decoyPlanFor(),
          manifestKeys: null,
        },
        getBuffer,
        prepareAudio: async () => {
          const manifest = await loadSoundManifest();
          await ensureDecoded(manifestSoundUrls(manifest), { timeoutMs: EXPORT_DECODE_TIMEOUT_MS });
          return manifest;
        },
        // The export's contract is (matchId, steamId, fromTick, toTick) — the
        // same signature as audio.js's fetchVoicePCM, passed through as-is. A
        // wrapper with a 3-argument shape shifted every argument: the steamId
        // became the matchId, the tick window became steamId/fromTick, and the
        // request reached the server with fromTick = steamId, toTick = window
        // start, which the route rejects as "empty tick range" (HTTP 400).
        fetchVoicePCM,
        theme: {
          dataTheme: document.documentElement.getAttribute('data-theme'),
          dataColorblind: document.documentElement.getAttribute('data-colorblind'),
          dataHighVis: document.documentElement.getAttribute('data-highvis'),
        },
      },
      chooseDest: (defaultName) => saveFile(defaultName, [defaultName.split('.').pop()]),
      transport: createExportTransport(),
    };
  }

  // --- Dev-only unattended export (lib/replay/exportprobe.js; make probe-export) ---
  // Armed only by ?probe=1 in the replay hash, and only when the Go sink holds a
  // probe input. It starts ONE export of this match with the probe's destination
  // (no save dialog) and posts the outcome back; the sink then quits the app.
  let exportProbe = $state(null);
  let exportProbeStarted = false;
  function probeWanted() {
    if (typeof location === 'undefined') return false;
    return new URLSearchParams(location.hash.split('?')[1] || '').get('probe') === '1';
  }
  function reportExportProbe(body) {
    // Dev probe route (probesink.go); a literal so the boundary test can read it.
    return fetch('/api/probe/export-result', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
    }).catch(() => {});
  }
  // watchReplayForProbe(eng, pause) — probe only. Records the replay's play
  // state for the export result: startPlaying, playEvents (every play seen
  // while the export runs), blocked (plays re-paused) and endPlaying (done()).
  // With pause (pauseReplay): the replay is paused the way the pause button
  // does, and any play is re-paused until done() runs; the autoplay
  // (deferAutoplay) would otherwise start the engine after the export begins.
  // Marks count the pause (probe.pauseReplay.*) in the frame probe.
  function watchReplayForProbe(eng, pause) {
    const rec = { eng, startPlaying: eng.state.playing, held: pause, blocked: 0, playEvents: 0 };
    if (pause) {
      frameProbe.mark(rec.startPlaying ? 'probe.pauseReplay.wasPlaying' : 'probe.pauseReplay.wasPaused');
      wasPlaying = false; // a probe pause is never resumed by the activation rule
      eng.pause();
    }
    const off = eng.onChange((st) => {
      if (!st.playing) return;
      rec.playEvents++;
      if (!pause) return;
      rec.blocked++;
      frameProbe.mark('probe.pauseReplay.blocked');
      eng.pause();
    });
    if (pause) frameProbe.mark('probe.pauseReplay.held');
    rec.done = () => {
      off();
      return {
        startPlaying: rec.startPlaying,
        held: rec.held,
        blocked: rec.blocked,
        playEvents: rec.playEvents,
        endPlaying: rec.eng.state.playing === true,
      };
    };
    return rec;
  }
  function startProbeExport(probe) {
    const lastTick = data.ticks?.length ? data.ticks[data.ticks.length - 1] : NaN;
    const settings = probeExportSettings(probe, { rounds, players: exportRoster });
    const tickSpan = probeExportSpan(probe, settings, { rounds, tickRate: meta?.tickRate, lastTick });
    if (!tickSpan) {
      reportExportProbe({ state: 'error', dest: probe.dest, error: 'probe: the span does not map to this match' });
      return;
    }
    const watch = engine ? watchReplayForProbe(engine, probe.pauseReplay) : null;
    const req = { ...exportRequest(settings), chooseDest: async () => probe.dest, tickSpan };
    // probe.window: the export runs in the export window (the production path).
    const opts = probe.window ? { exportWindow: exportWindowIO, replayId: id, settings, dest: probe.dest } : null;
    let job;
    try {
      job = startVideoExportJob(req, opts);
    } catch (e) {
      const replay = watch?.done();
      reportExportProbe({ state: 'error', dest: probe.dest, error: errText(e), replay });
      return;
    }
    if (probe.cancelAfterFrames) cancelJobAtFrame(probe.cancelAfterFrames);
    job.promise.then((out) => {
      const replay = watch?.done();
      return reportExportProbe({
        state: out.state,
        dest: probe.dest,
        bytes: out.result?.bytes ?? 0,
        chunks: out.result?.chunks ?? 0,
        error: out.error ? errText(out.error) : '',
        replay,
      });
    });
  }
  $effect(() => {
    const cfg = exportProbe;
    if (!cfg || exportProbeStarted || loading || !data || !meta || !rounds?.length) return;
    // The engine must exist to pause it, and to read its play state back in the
    // export result (window mode: the replay that keeps playing is this window's).
    if ((cfg.probe.pauseReplay || cfg.probe.window) && !ready) return;
    if (String(id) !== cfg.probe.matchId) return;
    exportProbeStarted = true;
    startProbeExport(cfg.probe);
  });

  // The export window (exportwindow.js): this route was opened by the first
  // window's Export action to run that job. It starts once the replay is ready
  // (the engine built, the data loaded) and reports to the first window.
  const exportWinReq =
    typeof location !== 'undefined'
      ? readExportWindowRequest(location.hash, { isDestination: isExportDestination })
      : null;
  let exportWinStarted = false;
  $effect(() => {
    const req = exportWinReq;
    if (!req || exportWinStarted || loading || !data || !meta || !rounds?.length || !ready) return;
    if (String(id) !== req.replayId) return;
    exportWinStarted = true;
    try {
      // The job waits on the analysis gate itself (its panel shows the wait).
      runInExportWindow(
        { ...exportRequest(req.settings), tickSpan: req.tickSpan },
        { jobId: req.jobId, dest: req.dest, io: exportWindowIO, gate: analysisGate },
      );
    } catch (e) {
      feedError = 'Export failed: ' + errText(e);
    }
  });

  async function removeSaved() {
    const s = saved.find((x) => String(x.id) === savedSel);
    if (!s) return;
    const ok = await confirmDlg?.ask({
      title: S.replay.deleteFilterConfirmTitle,
      message: S.fill(S.replay.deleteFilterConfirmMessage, { name: s.name }),
      confirmLabel: S.replay.deleteFilterConfirmLabel,
    });
    if (!ok) return;
    try {
      await replaySavedFilters.remove(s.id);
      savedSel = '';
      savedError = '';
      await refreshSaved();
    } catch (e) {
      savedError = errText(e);
    }
  }

  // armLoopAroundSeek — THE one path behind every event-card play button:
  // the feed row's ▶, the detail pane's "Watch this event" and "Hear around
  // the event". Seek to the START of the loop-length window around the
  // event (owner ruling 2026-11-18: a button that establishes a loop starts
  // at the loop's start, not at the event itself — the window still wraps
  // the event), START PLAYBACK (owner ruling: once the loop is armed, PLAY
  // — the old C19 "seek then pause" no longer holds for these buttons, and
  // it now agrees with every external watch link: startEngine autoplays a
  // fresh entry with its loop armed), then arm the loop-length window
  // around it (armLoopAroundTick below). The landing tick comes from
  // loopAroundTicks — the ONE derivation armLoopAroundTick uses too, never
  // a second rule.
  //
  // The ORDER: seek first, then arm — the same order startEngine's entry
  // ?loop= apply uses (seek → bounds → arm). engine.seekTick's loop-exit
  // guard (cancelLoopIfOutside) cancels an armed range the seek lands
  // OUTSIDE of, so arming after the seek is the side that can never be
  // undone by the very seek it follows. Landing on the fresh range's own
  // start bound would be inclusive anyway (engine.test.js), but the order
  // makes that moot on the first arm.
  //
  // This is view glue only — engine.seekTick itself stays position-only
  // (section K's "seek never touches play/pause" pins own that), and no
  // wasPlaying write either: the keep-alive re-records it from the engine
  // at leave. The optional voice leg is the M4 comms-around button: the
  // same path with the voice engine re-armed first, so the audio engine
  // starts from the loop's start (in-panel) and its "around" claim is
  // loop-true.
  function armLoopAroundSeek(tick, { voice = false } = {}) {
    engine?.seekTick(loopAroundTicks(tick).from);
    if (voice && voiceEngine) voiceEngine.setEnabled(true).catch(() => {});
    engine?.play();
    armLoopAroundTick(tick);
  }

  // hearTick — "Hear around the event": the armLoopAroundSeek path with
  // voice on (kept as its own name because the detail pane reads as a
  // comms button, not a plain watch).
  function hearTick(tick) {
    armLoopAroundSeek(tick, { voice: true });
  }

  // --- Round ribbon (spec 13) + HUD score/round context ---------------------
  const roundAtPlayhead = $derived(roundAtTick(rounds, uiTick));

  // The ribbon's click: the canonical round → start-tick lookup
  // (lib/rounds.js roundStartTick) — an unknown round keeps the current
  // position instead of jumping to the first frame.
  function onRibbonRound(n) {
    const start = roundStartTick(rounds, n);
    if (start != null && engine) engine.seekTick(start);
  }

  // Round transport (prev/next round buttons): the neighbouring round
  // NUMBER around the playhead. Rounds arrive in chronological (=
  // number) order, so the LAST row below the current number is the
  // previous round and the FIRST row above it is the next one. Null
  // before the first round or at either end disables the button; the
  // seek reuses the ribbon's round→tick rule (roundStartTick), so an
  // unknown number can never jump anywhere.
  const roundNav = $derived.by(() => {
    const cur = roundAtPlayhead ? roundAtPlayhead.number : null;
    let prev = null;
    let next = null;
    if (cur != null) {
      for (const r of rounds) {
        if (!r || !Number.isFinite(r.number)) continue;
        if (r.number < cur) prev = r.number;
        else if (r.number > cur && next == null) next = r.number;
      }
    }
    return { prev, next };
  });

  // Fixed-step transport: ±LOOP_SECS at the
  // match's tick rate — engine.seekRelative reads state.tick (uiTick is
  // only its mirror, so the view deliberately passes no from-tick) and,
  // with skip-freeze armed, runs the freeze-zero walk
  // (rounds.seekTargetTick): the interceding freeze time counts as 0, so
  // the landing never sits inside a freeze and playback's snap can never
  // bump the seek. Plain arithmetic with the skip off; the seek still
  // clamps to the stream, so the buttons can never overshoot (or seek to
  // a negative tick).
  function seekBySeconds(sign) {
    if (!engine) return;
    engine.seekRelative(sign * LOOP_SECS * engine.tickRate);
  }

  // hudFor builds the renderer's setHud payload for a playhead tick —
  // plain data, recomputed on every engine change (setHud redraws).
  //   score — cumulative counted wins through the last round that had
  //           ENDED at the playhead (mid-round the current round's result
  //           is not shown: never display a win the round hasn't
  //           produced); rounds.js scoreThrough is the ONE rule.
  //   teamNames — the two SIDES' names at the playhead (the sidecar's team names:
  //           clan/synthesized names, keyed by the teams' FINAL side —
  //           the extract's end-of-demo snapshot). hudTeamNames re-pairs
  //           them to the columns' CURRENT sides (leftSide/rightSide at
  //           uiFrame): the ct slot must hold the team on CT NOW, or the
  //           HUD paints the wrong team CT-blue after a halftime switch.
  //           The renderer falls back to CT / T when a name is empty.
  //   round — the round containing the playhead (label from the ONE
  //           roundIndexLabel formatter), or null before round 1.
  // The bomb/planted evidence is NOT passed: the renderer already holds
  // it from setLandmarks and applies bomb.js bombEndTick there — the
  // same terminators as the death markers (the next round's round_start —
  // the killEndTick fix) — so no rule is ever
  // duplicated here.
  // DATA-BOUNDARY-EXCEPTION-8 — Replay's playhead-bounded live values are computed from the replay's own stream at the playhead — never stored, no other surface shows them; declared in PRODUCT.md Replay exemption.
  function hudFor(tick) {
    const r = roundAtTick(rounds, tick);
    let ended = 0;
    for (const x of rounds) {
      if (x && Number.isFinite(x.endTick) && x.endTick > 0 && x.endTick <= tick) {
        ended = x.number; // rows are chronological — the last match wins
      }
    }
    // scoreThrough is by team (finished-CT 'ct', finished-T 't'); the HUD's ct slot holds the team on
    // CT at the playhead, so each slot's number is the score of the team sitting in that slot now.
    const slots = hudTeamSlots(leftSide, rightSide);
    // The HUD score needs the stored winning teams: pending analysis shows none, never 0-0.
    const won = rounds.length && analysisTeams.length ? scoreThrough(roundsWithTeams, ended, sideSwitches) : null;
    const score = won && { ct: won[slots.ct === 'a' ? 'ct' : 't'], t: won[slots.t === 'a' ? 'ct' : 't'] };
    return {
      score,
      teamNames: hudTeamNames(teamNames, leftSide, rightSide),
      teamSlots: slots,
      // The hidden team's final side (teams.js hidden-team rule): the score line paints it red and the
      // shown team in its side colour. '' = nothing hidden (the team colours, unchanged).
      hiddenFinalSide: teamHidden.left ? 'ct' : teamHidden.right ? 't' : '',
      round: r
        ? {
            number: r.number,
            label: roundIndexLabel(r),
            startTick: r.startTick,
            freezeEndTick: r.freezeEndTick,
            endTick: r.endTick,
            bombSite: r.bombSite || '',
            // The round_start payload's stored seconds (undefined when the
            // stream has none → the renderer's ROUND_TIME_S fallback).
            timeLimit: timeLimits.get(r.number),
          }
        : null,
      tickRate: meta?.tickRate,
    };
  }

  const players = $derived(meta?.players || []);

  // Generic-event rows carry only a display name (`who`) — resolve it to a
  // Steam id through the sidecar slot table (meta.players) on an EXACT
  // name match only: a partial match could link the wrong person, so an
  // unresolvable name renders as plain text (ProfileLink's non-steam
  // branch). Used by the detail pane and the landmark feed's generic rows.
  function resolveWho(name) {
    if (!name) return '';
    const hit = players.find((p) => p && p.name === name);
    return hit && isSteam(hit.steamId) ? hit.steamId : '';
  }

  // --- Player-card columns (spec 19–22, 26) --------------------------------
  // Grouping (a stable team identity across halftime — players never
  // change teams): the team that FINISHED ct sits LEFT, the finished-t
  // team RIGHT. A player whose final side is empty falls back to the
  // side their payload carried at its LAST recorded frame (recorded
  // data, never a guess); if that is unknown too they go LEFT — no side
  // is invented for them, and the card renders with the column's side,
  // which is '' (neutral) whenever the column's own side is unknown
  // (TeamColumn's contract: the column side wins over any card value).
  //
  // cardGroups is the UNFILTERED grouping — team identity (the column's
  // side) and the team-mute's steam-id list are team facts that must not
  // change when someone disconnects (see teamSteamIds below). A player
  // out of the match at the playhead is dropped one step LATER, in
  // cardColumns, so only the CARD goes away.
  function sideAtLastPayload(slot) {
    const masks = data && data.masks;
    const slotData = data && data.slots && data.slots[slot];
    if (!masks || !slotData || !slotData.flags) return '';
    for (let f = masks.length - 1; f >= 0; f--) {
      if (masks[f] & (1 << slot)) {
        // Exactly ONE frame — the last one carrying payload for this
        // slot; an absent side bit there is "unknown", not a licence to
        // keep scanning for a side we liked better.
        return sideFromFlags(slotData.flags[f]);
      }
    }
    return '';
  }

  // sideAtCoverage(slot, tick) — the coverage-time side resolver
  // presentAt asks for (playercard.js presentAt's sideAt): the canonical
  // per-frame side rule (renderer sideFromFlags, bits only — presentAt
  // owns the roster-side fallback) read at the LAST position frame AT OR
  // BEFORE `tick` THAT CARRIES THIS SLOT'S PAYLOAD. Two differences from
  // the sideAtTick above (W43's event-tick resolver for the live-stats
  // fold — different question, different need):
  //   - the payload walk-back: a coverage ANCHOR commonly lands AFTER
  //     the human's own samples ended (he disconnected the tick before
  //     the bot joined — 91080 vs 91081 in the repro), and a frame the
  //     slot was not sampled in carries flags 0 ("no evidence"), not a
  //     licence to give up: the walk finds his last real sample;
  //   - bounded history matters here: sideAtLastPayload scans from the
  //     END of the stream (a playhead question), while coverage is
  //     judged at an ANCHOR in the past — a halftime flip must not
  //     retroactively change which team the pair was on when the
  //     pairing formed (owner report 2026-11-17: bvcket finished ct, his
  //     round-12 substitute finished t, and no covering bot's card ever
  //     showed). No payload frame → the player's stored round side
  //     (sideIdx.playerSide: never the roster's final side).
  function sideAtCoverage(slot, tick) {
    const bits = sideBitsAtAnchor(slot, tick);
    if (bits) return bits;
    // The side the player STORED for the anchor's round (meta.roundSides): a bot
    // the position stream carries no bits for still has its round's side.
    return sideIdx.playerSide(String(players[slot]?.steamId ?? ''), sideIdx.roundOfTick(Number(tick)));
  }

  // sideBitsAtAnchor — the per-frame side bits of one slot at the anchor (see
  // sideAtCoverage): '' when the slot carries no payload frame at or before it.
  function sideBitsAtAnchor(slot, tick) {
    const d = data;
    if (!d || !d.slots || !d.ticks || !d.masks) return '';
    if (!Number.isInteger(slot) || slot < 0 || slot >= d.slots.length) return '';
    const sd = d.slots[slot];
    const t = Number(tick);
    if (!sd || !sd.flags || !Number.isFinite(t)) return '';
    // Last frame at or before t (ticks ascend — binary search).
    let lo = 0;
    let hi = d.ticks.length - 1;
    let hit = -1;
    while (lo <= hi) {
      const mid = (lo + hi) >> 1;
      if (d.ticks[mid] <= t) {
        hit = mid;
        lo = mid + 1;
      } else {
        hi = mid - 1;
      }
    }
    // Walk back to the last frame that carries THIS slot's payload — an
    // absent mask bit is "no evidence", not a licence to read a frame
    // the slot wasn't sampled in (the sideAtLastPayload rule, bounded).
    for (let f = hit; f >= 0; f--) {
      if (d.masks[f] & (1 << slot)) return sideFromFlags(sd.flags[f]);
    }
    return '';
  }

  // playerConnected(slot, tick) — the ONE card-presence question: is
  // this roster slot's player IN the match at `tick`? Delegated entirely
  // to playercard.js presentAt — humans run connectedAt's rule, a BOT
  // slot runs the replay exception (a bot is listed only while it covers
  // a disconnected same-side human, so a missing/empty read hides it —
  // bots fail toward NOT listed, humans never do), with sides judged at
  // the coverage anchor through sideAtCoverage. A human slot with no
  // steam id, no roster row or no rows stays visible. Reads uiTick
  // through the caller, so scrubbing back before a disconnect re-shows
  // the card and scrubbing forward hides it again. Sides are judged at
  // the coverage anchor through sideAtCoverage.
  function playerConnected(slot, tick) {
    return presentAt(connIndex, players, slot, tick, sideAtCoverage);
  }

  // The radar's per-slot gate (renderer setSlotPresence): the card presence
  // rule (playerConnected) AND, for a hidden team only, the enemy-visibility
  // ranges of that player in the current round at this tick. A shown team
  // (the default) is exactly playerConnected. Read live, so a toggle or a
  // late enemyVis load only needs pushRadarPresence() to redraw.
  function columnOfSlot(slot) {
    return columnOf(cardGroups, slot);
  }
  // opponentDeadAt(slot, tick) — the opponent-dead override for a hidden team's
  // player: true when every sampled, connected player of the OPPOSING column is
  // dead at this tick (teamhide.js opponentsAllDead). Alive state comes from the
  // per-frame mask (aliveAtFrame); a connected opponent with no sample yet, or no
  // frame at the tick, is 'unknown' and blocks the override (the safe direction).
  function frameAtTick(tick) {
    const ticks = data && data.ticks;
    const t = Number(tick);
    if (!ticks || !ticks.length || !Number.isFinite(t)) return -1;
    let lo = 0;
    let hi = ticks.length - 1;
    let hit = -1;
    while (lo <= hi) {
      const mid = (lo + hi) >> 1;
      if (ticks[mid] <= t) {
        hit = mid;
        lo = mid + 1;
      } else {
        hi = mid - 1;
      }
    }
    return hit;
  }
  function opponentDeadAt(slot, tick) {
    const col = columnOfSlot(slot);
    if (!col) return false;
    const opposing = col === 'left' ? cardGroups.right : cardGroups.left;
    const f = frameAtTick(tick);
    const states = opposing.map((o) => {
      if (!playerConnected(o, tick)) return 'absent';
      const first = firstPayloadFrame[o] ?? -1;
      if (f < 0 || first < 0 || f < first) return 'unknown';
      return aliveAtFrame(f, o) ? 'alive' : 'dead';
    });
    return opponentsAllDead(states);
  }
  // enemyRangesAt(slot, tick) — the slot's enemy-visibility ranges in the
  // current round at the tick (the radar gate and the export read the same).
  function enemyRangesAt(slot, tick) {
    const sid = players[slot] && players[slot].steamId != null ? String(players[slot].steamId) : '';
    return sid ? rangesForPlayer(enemyVis, sid, roundAtTick(rounds, tick)?.number ?? 0) : [];
  }
  // teamHiddenOf(slot): the live radar hide source, the slot's column hide
  // (teamHidden). The radar gate itself is composer.js radarGateFor (the same
  // function the export calls with its own hide source).
  function teamHiddenOf(slot) {
    const col = columnOfSlot(slot);
    return !!col && teamHidden[col];
  }
  function pushRadarPresence() {
    renderer?.setSlotPresence(radarGateFor(rendererView()));
  }
  // At most one team is hidden. Hiding a team un-hides the other (so the eye of
  // the shown team swaps which one is hidden); the hidden team's own eye shows both.
  // columnTint(col): the card tint of a column while a team is hidden — 'hidden' for the hidden
  // column, 'shown' for the other; null while nothing is hidden (the renderer's teamTintFor rule).
  function columnTint(col) {
    if (!teamHidden.left && !teamHidden.right) return null;
    return teamHidden[col] ? 'hidden' : 'shown';
  }
  function toggleTeamHidden(col) {
    const next = toggledTeamHidden(teamHidden, col);
    teamHidden.left = next.left;
    teamHidden.right = next.right;
    pushRadarPresence();
    // The score line's team colours follow the hidden team: repaint the HUD payload (setHud redraws).
    if (renderer && engine) renderer.setHud(hudFor(engine.state.tick));
  }
  const toggleLeftTeamHidden = () => toggleTeamHidden('left');
  const toggleRightTeamHidden = () => toggleTeamHidden('right');

  const cardGroups = $derived.by(() => {
    const left = [];
    const right = [];
    players.forEach((p, slot) => {
      const side = (p && p.side) || sideAtLastPayload(slot);
      (side === 't' ? right : left).push(slot); // 'ct' AND unknown → left
    });
    return { left, right };
  });

  // Column side = the side that team held AT THE PLAYHEAD's round: the teams rows
  // (the analysis stream's TeamSides output, sides.js teamSide). A column's team is its
  // final side: left = team 'ct', right = team 't'. The per-frame side bits are not
  // read here (a dead team has none), so there is no walk-back, and a pending analysis
  // gives '' (the column shows no side), never a guess.
  function columnSideAt(teamKey, frame) {
    const tick = data && data.ticks ? data.ticks[frame] : undefined;
    return sideIdx.teamSide(teamKey, Number.isFinite(tick) ? sideIdx.roundOfTick(tick) : null);
  }

  const leftSide = $derived(columnSideAt('ct', uiFrame));
  const rightSide = $derived(columnSideAt('t', uiFrame));
  // The hidden team's FINAL side ('ct' = the left column's team, 't' = the right's), '' while nothing is
  // hidden: the one input the hidden-team colour rule (teams.js) reads on the ribbon and the HUD.
  const hiddenFinalSide = $derived(teamHidden.left ? 'ct' : teamHidden.right ? 't' : '');
  // Team names: the sidecar's clan names; a missing name falls
  // back to the neutral Team 1 / Team 2 (teams.js teamNames), never to a side.
  const leftTeamName = $derived((teamNames && teamNames.ct) || neutralTeamNames().ct);
  const rightTeamName = $derived((teamNames && teamNames.t) || neutralTeamNames().t);

  // Player colors (spec 21, corrected): the CS2 TEAMMATE color out of
  // the sidecar's slot table (meta.players[].color → playercolor.colorHexOf),
  // not a voice fact — every player with a known color gets the ring, a
  // player without one gets none (never a guess). playerColorSlots is the
  // slot-indexed hex array the renderer's setVoices({colors}) consumes
  // (handoff E — the dot's rim); the card columns read the same hex.
  const playerColorSlots = $derived(colorSlotsOf(players));

  // Live K/D/A + ADR at the playhead: the producer's contribution stream
  // (analysisStats, see replay/livestats.js) folded at uiTick. sideAtTick is
  // the position store's per-frame side bits, used by the decoy plan and the
  // renderer; the live fold itself no longer reads it.
  function sideAtTick(steamId, tick) {
    const id = String(steamId);
    const slot = players.findIndex((p) => p && p.steamId != null && String(p.steamId) === id);
    const slotData = slot >= 0 && data && data.slots ? data.slots[slot] : null;
    const ticks = data && data.ticks;
    const t = Number(tick);
    if (!slotData || !slotData.flags || !ticks || !ticks.length || !Number.isFinite(t)) return '';
    // Frame at/before the event's tick (ticks are strictly increasing);
    // an event before the first frame has no side evidence → unknown.
    let lo = 0;
    let hi = ticks.length - 1;
    let frame = -1;
    while (lo <= hi) {
      const mid = (lo + hi) >> 1;
      if (ticks[mid] <= t) {
        frame = mid;
        lo = mid + 1;
      } else {
        hi = mid - 1;
      }
    }
    if (frame < 0 || frame >= slotData.flags.length) return '';
    return sideFromFlags(slotData.flags[frame]);
  }

  // decoyPlanFor — THE one decoy-plan derivation (lib/replay/decoy.js):
  // the drawable rows (drawNorm — same source the renderer's landmark
  // layers and the sfx cues get) + rounds + the state stream → the
  // decoy's rest-to-explosion rows ({landTick, detTick, x, y, side,
  // weapon, shots}) that BOTH the renderer (rest icon + noise pulses)
  // and the sfx engine (the same shots as fake gunshots) consume — the
  // bullets.js one-derivation-two-consumers pattern, pushed at the same
  // three sites deriveBullets is.
  //   - resolveFrame: the ENGINE's frame search (engine exists by the
  //     startEngine pushes; the load-time push has none → null → the
  //     plan carries no shots, never a guessed weapon — startEngine
  //     re-pushes the real one);
  //   - sideAt: sideAtTick's frame bits, then the player's STORED side in
  //     the tick's round (sideIdx.playerSide, meta.roundSides) — never the
  //     roster's final side — so the icon tint and the flight tint agree.
  function decoyPlanFor() {
    return buildDecoyPlan(drawNorm, rounds, {
      stateIndex,
      resolveFrame: engine ? (t) => engine.frameForTick(Math.max(engine.firstTick, t)) : null,
      sideAt: (steamId, tick) => {
        const bits = sideAtTick(steamId, tick);
        if (bits) return bits;
        // The stored side the player held in the tick's round (never the roster's final side).
        const round = sideIdx.roundOfTick(tick);
        return sideIdx.playerSide(String(steamId || ''), round);
      },
      players,
      tickRate: meta?.tickRate,
    });
  }

  // pushWorld — THE world push: the only place pushWorldToRenderer and
  // pushWorldToSfx are called. `to` picks the consumer ('all' by default):
  // startEngine pushes the renderer (the sfx engine does not exist yet), the
  // sfx construction pushes the sfx engine alone, and the live analysis
  // refresh pushes whichever engines exist. Each consumer is skipped while it
  // is not built, so every caller reads the same current world and decoy plan.
  function pushWorld(to = 'all') {
    if (to !== 'sfx' && renderer) pushWorldToRenderer(renderer, world, decoyPlanFor());
    if (to !== 'renderer' && sfx) pushWorldToSfx(sfx, world, decoyPlanFor());
  }

  // The fold runs through a CURSOR (replay/livestats.js): a forward playhead
  // only folds the contributions it passed; a seek back or a new stream rebuilds.
  // The cursor sits OUTSIDE the derived. A rebuild with unchanged content
  // returns THE SAME Map (statsPrev), so the cards keep their prop identity.
  const statsCursor = createLiveStatsCursor();
  let statsPrev = null;
  const statsBySteam = $derived(
    probeTimed('derive.statsBySteam', () => {
      const next = liveStatsIncremental(statsCursor, analysisStats, {
        tick: uiTick,
        steamIds: players.map((p) => (p && p.steamId != null ? String(p.steamId) : '')),
      });
      if (mapsShallowEqual(statsPrev, next)) return statsPrev;
      statsPrev = next;
      return next;
    }),
  );

  // The renderer's speaking callback — STABLE identity (the renderer
  // holds it for its lifetime) that reads the live $state speakIdx and
  // roster, so a late lanes arrival never needs the closure re-pushed.
  // Null-safe by construction: no index / no roster row → false.
  function speakingFor(slot, tick) {
    const p = players[slot];
    if (!speakIdx || !p || p.steamId == null) return false;
    return speakingAt(speakIdx, String(p.steamId), tick);
  }

  // Aliveness — the engine's lerpAt rule EXACTLY (engine.js: out.alive =
  // !!(data.masks[f] & (1 << slot))): the position store's per-frame
  // mask is the canonical aliveness, so cards and dots can never
  // disagree; never re-derived any other way. An unloaded mask (no
  // position store yet) → alive: DEAD is never shown without evidence.
  function aliveAtFrame(frame, slot) {
    return aliveAtModel(data && data.masks, frame, slot);
  }

  // The first frame each slot EVER carries a payload for — the line
  // between "no data yet" and "the stream is sampling this player".
  // The position stream samples ALIVE slots only (sidecar format doc), so
  // an absent payload means dead… but only once the slot has been seen at
  // least once: the demo's opening frames carry no payload at all, and
  // calling those DEAD would report a death the data never showed. One
  // pass per load (data changes only when a match is parsed).
  const firstPayloadFrame = $derived.by(() =>
    firstPayloadFrames(data && data.masks, (data && data.slots && data.slots.length) || 0),
  );

  // Per-player mute handlers with STABLE identity per steamId — a fresh
  // closure every frame would churn every button's onclick for nothing.
  const muteHandlerFor = (() => {
    const noop = () => {};
    const cache = new Map([['', noop]]);
    return (sid) => {
      const key = sid == null ? '' : String(sid);
      let h = cache.get(key);
      if (!h) {
        h = () => toggleVoiceMute(key);
        cache.set(key, h);
      }
      return h;
    };
  })();

  // Per-player volume-slider handlers, stable per steamId like the mute
  // handlers above (the slider's pct arrives as the only argument).
  const volumeHandlerFor = (() => {
    const cache = new Map();
    return (sid) => {
      const key = sid == null ? '' : String(sid);
      let h = cache.get(key);
      if (!h) {
        h = (pct) => setPlayerVolume(key, pct);
        cache.set(key, h);
      }
      return h;
    };
  })();

  // The steam ids a column's team mute applies to (roster order, one
  // spelling shared by the toggle and startEngine's rebuild re-apply).
  // Deliberately over the UNFILTERED cardGroups: muting a team is a
  // durable voice setting, so a player who is out of the match at this
  // playhead still gets the flag — otherwise a reconnect would land on a
  // card that reads `muted` while the engine never heard of it (the
  // exact disagreement this list exists to prevent).
  function teamSteamIds(col) {
    return (col === 'left' ? cardGroups.left : cardGroups.right)
      .map((s) => (players[s] && players[s].steamId != null ? String(players[s].steamId) : ''))
      .filter((x) => x);
  }

  // Follow handlers with STABLE identity per slot — the muteHandlerFor
  // stable-closure precedent (above): a fresh closure every frame would
  // churn every card's onclick for nothing. Clicking a card drives
  // engine.setFollow(slot) — the SAME call the F/1-9 keys and the
  // follow popover use, so everything visible (the camera dropdown →
  // "Follow", the control-group "Following <name>" row — display-only,
  // the indicator carries no controls), uiFollow → the card's .pc-mark,
  // camMode reconciliation) derives
  // from the existing onChange mirror untouched. Clicking the card you
  // are ALREADY following (uiFollow === slot) RELEASES it instead — the
  // F-toggle semantics with releaseFollow's route hygiene (it drops
  // ?follow= too, so the entry effect can never resurrect it). NO
  // alive-gating: the keyboard (input.js) and the popover gate only
  // connectivity, follow-of-dead is well-defined (the renderer holds
  // the last alive position until respawn — renderer.js draw()), and a
  // dead player's card must stay clickable. uiFollow / engine are read
  // at CLICK time, so the cached closure never goes stale.
  const followHandlerFor = (() => {
    const cache = new Map();
    return (slot) => {
      let h = cache.get(slot);
      if (!h) {
        h = () => (uiFollow === slot ? releaseFollow() : engine?.setFollow(slot));
        cache.set(slot, h);
      }
      return h;
    };
  })();

  // The card prop arrays — ONE derived that reads the playhead (uiFrame
  // / uiTick): every per-frame value (state, reload ring, alive/dead,
  // follow, speaking, muted) recomputes here, while stable refs (the
  // roster object itself, the icon maps, the memoized mute handlers) keep
  // prop churn to the values that actually changed — Svelte then writes
  // only the text/classes that differ. A player who is OUT of the match
  // at this playhead (disconnected, not yet connected) contributes NO
  // card: the slot is filtered before the props are built, so
  // TeamColumn's keyed each-block simply renders one card fewer (and one
  // more on a reconnect) — no placeholder card, no unmounted-then-
  // remounted row.
  // cardCache — the last card object per slot (plain, not reactive). A card
  // rebuilt with the same content comes back as the SAME object (reuseIfEqual),
  // so TeamColumn's each-block keeps every unchanged card's item identity.
  const cardCache = new Map();
  // The card rows themselves are the pure model's (replay/cardmodel.js — the
  // export draws the same list). This derived adds the view's handlers and the
  // identity cache only.
  const cardColumns = $derived.by(() => probeTimed('derive.cardColumns', () => {
    const ctx = {
      players,
      frame: uiFrame,
      tick: uiTick,
      connected: playerConnected,
      masks: data && data.masks,
      firstPayload: firstPayloadFrame,
      stateIndex,
      kitAt: kitEv ? (sid, t) => kitEv.hasKitAt(sid, t) : null,
      statsOf: (sid) => statsBySteam.get(sid) ?? null,
      speakingOf: (sid) => (speakIdx ? speakingAt(speakIdx, sid, uiTick) : false),
      ...cardStateOf(),
    };
    const build = (slots, col) =>
      cardListFor(slots, col, ctx).map(({ slot, ...props }) => {
        const sid = players[slot] && players[slot].steamId != null ? String(players[slot].steamId) : '';
        const card = reuseIfEqual(cardCache.get(slot), {
          ...props,
          icons: iconMap,
          iconURLs: iconUrls,
          onToggleMute: muteHandlerFor(sid),
          onSetVolume: volumeHandlerFor(sid),
          // Card click → follow/release that slot (the stable-closure
          // handler above — TeamColumn spreads it through).
          onFollow: followHandlerFor(slot),
        });
        cardCache.set(slot, card);
        return card;
      });
    return { left: build(cardGroups.left, 'left'), right: build(cardGroups.right, 'right') };
  }));

  // --- Camera mode (ONE dropdown: 'smart' | 'free' | 'follow') --------------
  // 'smart' (the DEFAULT) keeps every alive player + the active bomb on
  // screen with eased pan/zoom (renderer.js smart camera); 'free' is
  // manual drag/wheel; 'follow' locks onto a player — a SECOND dropdown
  // appears with the player list — and keeps the camera SMOOTH (smart)
  // underneath, because follow is user intent and overrides it (the
  // renderer recenters every frame; smart resumes the moment follow
  // releases).
  //
  // The camera mode is SESSION-ONLY (owner ruling, 2026-12-09): it is not
  // stored in any pref, so every replay entry starts in the default 'smart'
  // camera, whatever the user picked last time. Follow is likewise entry
  // or route state (it rides ?follow=).
  //
  // Reconciliation rule (never leave followSlot set with a mode that
  // fights it): whenever the ENGINE's follow state and this dropdown
  // disagree — the F / 1-9 keys and the canvas drag drive follow
  // directly — the dropdown follows the engine (see the onChange mirror
  // in startEngine): following renders 'follow' over the smart camera, a
  // release returns to 'smart'. A manual pan (renderer onUserCamera)
  // releases follow and drops to 'free' for the session; the wheel ZOOM is
  // exempt — it scales around the followed player and keeps follow
  // (renderer zoomAt).
  let camMode = $state('smart');
  // The camera popover's option list — the old <select>'s three entries
  // (labels included; the trigger button renders the ACTIVE one).
  const CAM_MODES = [
    { value: 'smart', label: 'Smart' },
    { value: 'free', label: 'Free' },
    { value: 'follow', label: 'Follow' },
  ];
  const camLabel = $derived(
    (CAM_MODES.find((m) => m.value === camMode) || CAM_MODES[0]).label,
  );

  // The follow selector's trigger label: the followed player in the
  // select's own option format ("3. Alpha3"), or the select's
  // placeholder while camMode is follow with no player (never a settled
  // state — onFollowPlayer always lands on one — but the button always
  // has to say something).
  const followLabel = $derived(
    uiFollow != null && players[uiFollow]
      ? `${uiFollow + 1}. ${players[uiFollow].name || `slot ${uiFollow}`}`
      : 'Follow player…',
  );

  // The stage's CONTROL GROUP rows (.rp-ctrl-list — the ratified overlay
  // audit): NON-DEFAULT control states only, each from a mirror that
  // already exists — zero new plumbing. The group replaced three
  // scattered copies of the same state: the stage's follow chip (its
  // dismiss button rides the follow row), the canvas bottom-left readout
  // (the follow:/loop: lines — snapshots carry gameplay only) and the packNote paragraph above the stage (the ONE packNote
  // is the warning row here). Each kind appears at most once, so the
  // each-key can be the kind.
  const ctrlRows = $derived.by(() => {
    const rows = [];
    const showFollow = uiFollow != null && players[uiFollow];
    if (showFollow) {
      rows.push({ kind: 'follow', name: players[uiFollow].name || `slot ${uiFollow}` });
    }
    if (uiLoopOn && uiLoopFrom >= 0 && uiLoopTo >= 0) {
      // Bounds are FRAMES internally (engine.state.loopFrom/loopTo); the
      // row speaks OVERALL MATCH TIME through the popover inputs' own
      // derived strings (loopClockOf — fmt.js over tickSeconds), the
      // exact text the canvas readout used to draw.
      rows.push({ kind: 'loop', text: `loop: ${loopFromText}–${loopToText}` });
    }
    if (uiSkipFreeze) rows.push({ kind: 'skip', text: 'skip freeze: on' });
    // Smart is the default camera — only a manual/selected mode is worth
    // a row (camLabel is the popover's own label). THE DEDUPE RULE (the
    // owner's overlay ruling, 2026-11-11): while FOLLOWING, the follow
    // row already states the fact — "Following <name>" and
    // "camera: Follow" were the same information twice — so the
    // camera-mode row renders ONLY when it adds something the follow
    // row does not: Free (a non-default mode worth surfacing), or the
    // transient follow-with-no-player state (never settled, but the
    // indicator must stay truthful if it ever shows). The indicator is
    // always right, never redundant.
    if (camMode === 'free' || (camMode === 'follow' && !showFollow)) {
      rows.push({ kind: 'cam', text: `camera: ${camLabel}` });
    }
    if (packNote) rows.push({ kind: 'note', text: packNote });
    return rows;
  });

  // The player Follow last had: the selector must never enter Follow
  // with NO player (an empty "Follow player…" selection is an unclear
  // state), so switching back to Follow resumes the player the user was
  // already following. Plain (non-reactive) view state — it is only read
  // inside event handlers, never rendered. Free/Smart release the engine
  // follow but must NOT clear this; the mirror below records every
  // non-null follow the engine reports (F/1-9 keys, canvas drag, the
  // ?follow= entry and the player popover all land there).
  let lastFollowed = null;

  // The renderer's own mode: 'follow' is a dropdown concept — the
  // renderer only knows 'smart' | 'free', and follow always rides smart.
  const rendererCam = () => (camMode === 'follow' ? 'smart' : camMode);

  function onCamMode(e) {
    const v = e.currentTarget.value;
    if (v === 'follow') {
      // Follow always needs a player: the one last followed wins (it
      // survives a detour through Free/Smart), else the ?follow= entry,
      // else the first player — so the "Follow player…" placeholder can
      // never end up as the selected state. The camera stays smooth
      // (smart).
      camMode = 'follow';
      renderer?.setCameraMode('smart');
      const want =
        lastFollowed != null && players[lastFollowed]
          ? lastFollowed
          : followSlot >= 0
            ? followSlot
            : 0;
      if (players[want]) engine?.setFollow(want);
      return;
    }
    const m = v === 'free' ? 'free' : 'smart';
    camMode = m;
    engine?.setFollow(null); // Smart/Free releases follow (lastFollowed stays)
    renderer?.setCameraMode(m);
  }

  // Pref `drop_layers` (frontend-owned kvstore pref):
  // a comma list of the ON layers ("guns", "util", "kits",
  // "guns,util", …); unset /
  // unreadable / unknown tokens → ALL OFF (the default — the drop layer
  // is opt-in). Applied once on entry; the renderer may not exist yet
  // (startEngine pushes the current state too).
  $effect(() => {
    let live = true;
    getPref(REPLAY_PREF.dropLayers)
      .then((v) => {
        if (!live) return;
        const on = String(v || '').split(',').filter(Boolean);
        dropGuns = on.includes('guns');
        dropUtil = on.includes('util');
        dropKits = on.includes('kits');
        renderer?.setDropLayers({ guns: dropGuns, util: dropUtil, kits: dropKits });
      })
      .catch(() => {
        /* unreadable store → all off */
      });
    return () => (live = false);
  });

  // toggleDropLayer — one checkbox of the multi-select: flip the layer,
  // push it to the renderer (pure visibility — the rows stay loaded) and
  // persist the durable list (the pref is the whole toggle state, so a
  // reload restores exactly this).
  function toggleDropLayer(key) {
    if (key === 'guns') dropGuns = !dropGuns;
    else if (key === 'util') dropUtil = !dropUtil;
    else dropKits = !dropKits;
    renderer?.setDropLayers({ guns: dropGuns, util: dropUtil, kits: dropKits });
    const on = [];
    if (dropGuns) on.push('guns');
    if (dropUtil) on.push('util');
    if (dropKits) on.push('kits');
    setPref(REPLAY_PREF.dropLayers, on.join(',')).catch(() => {});
  }

  // --- Follow camera (?follow=<steamid17>) -----------------------------------
  // The Match view's "open the replay on this player" hand-off: the
  // contract is a 17-digit steam id in the route query. Resolved against
  // the sidecar slot table — a malformed id or one that is not in this
  // match resolves to -1 and the param is ignored (free camera, no
  // error). Follow itself is engine state (engine.setFollow): the
  // renderer recenters the camera on that slot every frame, across
  // rounds, and the camera dropdown's Follow option / F and 1-9 keys
  // drive the same state.
  const followSlot = $derived.by(() => {
    const sid = String(query.follow || '');
    if (!sid) return -1;
    return players.findIndex((p) => p && p.steamId === sid);
  });

  // Apply the URL-driven slot whenever it changes (or the engine comes
  // up under it). Guarded against redundant emits so a manual transport
  // selection can never be clobbered by an unchanged param.
  $effect(() => {
    const slot = followSlot;
    // engine.setFollow emits onChange synchronously (→ setHud → draw): its
    // reads must not subscribe this effect, so only the follow intent and
    // the roster are tracked.
    untrack(() => {
      if (!ready || !engine) return;
      const want = slot >= 0 && players[slot] ? slot : null;
      if (engine.state.followSlot !== want) engine.setFollow(want);
    });
  });

  // Release the follow camera AND drop ?follow= from the route (entry
  // context rides the query — navigateFilter preserves it, so the
  // param has to go for the dismissal to stick). The stage indicator's
  // ✕ is GONE (the owner's overlay ruling: no controls in the stage
  // indicator), so the caller here is now ONLY the release half of a
  // CARD click — followHandlerFor routes a click on the already-followed
  // card here (the F-toggle semantics). The other release paths never
  // come through here: F / 1-9 and the canvas drag drive engine.setFollow
  // directly (input.js), and the camera popover's Smart/Free releases
  // through onCamMode below.
  function releaseFollow() {
    engine?.setFollow(null);
    if (query.follow) navigateFilter(filter, { keepFollow: false });
  }

  onMount(() => {
    load();
    // The extracted HE blast reach (game_settings): the HE circle needs it, and draws none until it is known.
    getGameSettings()
      .then((settings) => {
        heBlastReachU = settings?.['weapon_hegrenade.m_flRange'] ?? null;
        scene?.setHeBlastReach(heBlastReachU);
      })
      .catch((err) => console.warn('[replay] HE blast reach unavailable; no HE circle:', err));
    if (probeWanted()) {
      // Dev probe route (probesink.go); a literal so the boundary test can read it.
      fetch('/api/probe/export')
        .then((r) => r.json())
        .then((raw) => {
          if (!raw) return;
          const parsed = parseExportProbe(raw);
          if (parsed.ok) exportProbe = { probe: parsed.probe };
          else console.error(parsed.error);
        })
        .catch(() => {});
    }
    const offLibrary = onLibraryChanged(refreshAnalysis);
    // The completion signal for THIS match's recompute (library-changed never
    // carries it): a live viewer sees the rewritten analysis, not stale data.
    const offAnalysisDone = onAnalysisDone(analysisDoneRefresh);
    // Settings > Audio & voice changed the spatial mode: apply it to the running engine (a
    // not-yet-built engine takes uiSpatialMode when it is constructed).
    const offSpatial = onSpatialPrefChanged((mode) => {
      uiSpatialMode = prefSpatial(mode);
      sfx?.setSpatialMode(uiSpatialMode);
    });
    return () => {
      offLibrary?.();
      offAnalysisDone?.();
      offSpatial?.();
      cleanup();
    };
  });

  // --- Keep-alive activation (App's `active` prop) --------------------------
  // Deactivate (→ same-id match route, collapsed to the dock): pause the
  // engine AND remember whether to resume; close the transient popovers
  // (their anchors unmount with the chrome — same reset enterTheater does,
  // plus the feed's category picker). Everything else — theater, speed,
  // loop, layer toggles, mutes, selection, the per-element uiHud flags —
  // is view mode and SURVIVES.
  // The dock's render area is WORLD ONLY: collapse also pushes the canvas
  // overlay group off (renderer.setOverlaysVisible — the MASTER gate, so
  // the collapsed frame shows radar + gameplay and nothing else), and
  // activate re-pushes the master (ON while expanded) PLUS the four
  // per-element flags through untrack like wasPlaying, so the effect
  // still tracks ONLY `active`: the popover's rows push their own values
  // while expanded.
  // Activate (→ back on the replay route): resume iff it was playing when
  // left (engine.play() on a paused engine is a no-op when the flag was
  // cleared), then clear the flag. The effect tracks ONLY `active` —
  // wasPlaying and uiHud are read through untrack so their own writes
  // cannot retrigger. renderer.resize() repaints the frozen frame at the
  // new size in BOTH directions (the wrapper flips display:contents ↔
  // fixed box; resize draws engine state even while paused, and the
  // ResizeObserver covers every later size change) — the canvas must
  // never go blank.
  // The effect's ONLY tracked read is `active`. Everything below runs
  // inside untrack: engine.play()/pause() and renderer.resize()/draw()
  // call back synchronously (onChange → setHud → draw → the presence and
  // side callbacks, which read $state), and any of those reads would
  // otherwise subscribe this effect to the match's live state. A
  // transition is acted on once: lastActive is plain (non-reactive)
  // memory of the last value applied, so a re-run with the same value
  // does nothing.
  let lastActive = null;
  $effect(() => {
    const on = active;
    untrack(() => {
      if (on === lastActive) return;
      lastActive = on;
      if (on) {
        const resume = wasPlaying;
        wasPlaying = false;
        if (resume) engine?.play();
        const h = uiHud;
        renderer?.setOverlayLayers({ hud: h.score, feed: h.feed, chat: h.chat }); // the user's per-element flags survive the round trip
        renderer?.setOverlaysVisible(true, false); // master = active (expanded); resize() paints once
        renderer?.resize();
        return;
      }
      loopOpen = speedOpen = camOpen = followOpen = volOpen = catsOpen = uiOpen = false;
      // Remember the intent only: playback (and its audio) keeps running
      // while docked. engine.play() on return is a no-op when already playing.
      wasPlaying = shouldResumeOnReturn(!!engine, engine?.state.playing === true);
      renderer?.setOverlaysVisible(false, false); // the dock shows the world only; resize() paints once
      renderer?.resize();
    });
  });

  // --- Keep-alive entry seed (entry-once PER DISTINCT SEED) -----------------
  // A same-id navigation ACTIVATES this instance instead of remounting it,
  // so a fresh entry seed arriving mid-session must apply HERE: the round
  // watch/drill links' STAMPED ?tick= (Economy's stat cards, Combat's /
  // Utility's scoped entries — the ?roundFrom=/?roundTo=
  // beside it is feed filter and NEVER seeks), Combat's and Utility's ▶
  // links (?tick= + usually ?loop=), the Rounds tab's watch-round and
  // expanded-detail links. The
  // OPPOSITE must keep holding: identical-value query churn never moves
  // the playhead or the loop — filter edits that keep ?tick=/?loop=
  // (navigateFilter re-pins them), every expandReplayHash round trip
  // (which also drops the consumed ?tick=), ?back= rewrites, and every
  // scope-only navigation (a saved-filter jump) which
  // resolves no promise at all.
  // THE rule is nav.entrySeedPlan over nav.entrySeed — the ONE resolution
  // source startEngine also uses (no second resolver may exist):
  //   - the effect tracks ONLY the resolved VALUE: the entrySeed(query,
  //     rounds) call below IS the subscription (query prop + rounds),
  //     engine is a plain let and appliedSeed is read through untrack, so
  //     nothing here can self-retrigger (the activation effect's pattern);
  //   - a distinct non-null component applies the WHOLE current promise in
  //     startEngine's entry order (seek first — engine.seekTick is a
  //     POSITION change only, it never touches play/pause, so a seed over
  //     the collapsed dock cannot resume a user's pause — then loop bounds
  //     + arm, behind the seek's cancelLoopIfOutside), the seek TARGET
  //     being seed.loop.from when the seed carries a loop (the same
  //     loop-start landing rule startEngine applies — the two appliers
  //     must agree);
  //   - a null component is "no promise": never seek, never arm, never
  //     disarm (absence clears nothing — the toggle, the range-edit rule
  //     and cancelLoopIfOutside own every removal);
  //   - EVERY resolution is recorded into appliedSeed, so the record tracks
  //     the URL's seed and a repeat of the last value applies nothing.
  // Pre-engine runs return WITHOUT recording: the load's mount path
  // (startEngine) owns the application AND seeds appliedSeed itself —
  // engine existence splits the two appliers for good, so a resolution is
  // applied by exactly one of them, never both.
  $effect(() => {
    const seed = entrySeed(query, rounds);
    if (!engine) return; // load still in flight: startEngine applies + records the mount seed
    // Only `query` and `rounds` (via entrySeed above) are tracked. The seek
    // and loop calls emit onChange synchronously (→ setHud → draw), so they
    // run untracked; entrySeedPlan dedups identical seeds.
    untrack(() => {
      const plan = entrySeedPlan(appliedSeed, seed);
      // The same loop-start landing rule as startEngine (the two appliers
      // must agree): a seed carrying both promises seeks to the LOOP's
      // start; a tick-only seed seeks itself; a loop-only seed (applySeek
      // false) seeks nothing at all.
      if (plan.applySeek) engine.seekTick(seed.loop != null ? seed.loop.from : seed.seek);
      if (plan.applyLoop) {
        engine.setLoopTicks(seed.loop.from, seed.loop.to);
        engine.setLoopEnabled(true);
      }
      appliedSeed = seed;
    });
  });

  // teardown releases the engine/input/observer without marking the view dead
  // (startEngine re-runs it on the live path).
  function teardown() {
    // startProbeReport returns { stop(reason) }: call its stop method. Calling
    // the object itself threw here and aborted the whole teardown (engine,
    // audio, and the reporter's timers were left running).
    if (probeStop) {
      const reporter = probeStop;
      probeStop = null;
      reporter.stop('close');
    }
    ready = false;
    if (voiceEngine) voiceEngine.destroy();
    voiceEngine = null;
    if (sfx) sfx.destroy();
    sfx = null;
    uiVoiceOn = false;
    uiVoiceErr = '';
    // The new engine starts from the saved starting mutes, the same state the next startEngine
    // applies to the voice and sfx engines (footsteps: muted unless the user saved otherwise —
    // owner instruction 2026-11-10, unmute-to-listen, never a 0 fader).
    uiVoiceMutedAll = startMutes.voice;
    uiGunsMuted = startMutes.guns;
    uiUtilMuted = startMutes.utility;
    uiC4Muted = startMutes.c4;
    uiAnnouncerMuted = startMutes.announcer;
    uiStepsMuted = startMutes.footsteps;
    uiDropsMuted = startMutes.drops;
    sfxErr = '';
    if (input) input.detach();
    if (ro) ro.disconnect();
    if (offChange) offChange();
    if (scene) scene.destroy(); // engine, then renderer (cancels the smart settle loop)
    scene = null;
    input = ro = offChange = engine = renderer = null;
  }

  function cleanup() {
    live = false;
    teardown();
    closePrimeContext(); // an un-adopted primed context must not outlive the view
    closePrimeVoiceContext(); // same rule for the voice prime
  }

  // takePrimeContext hands the early sfx AudioContext (primed at load()
  // entry) to the FIRST engine construction — once taken it belongs to
  // the engine (destroy closes it).
  function takePrimeContext() {
    const c = primeCtx;
    primeCtx = null;
    return c;
  }
  // closePrimeContext closes a primed context no engine ever adopted
  // (load aborted, sounds never extracted). teardown() cannot own this:
  // the context is created before any engine exists.
  function closePrimeContext() {
    const c = primeCtx;
    primeCtx = null;
    if (c) {
      try {
        c.close();
      } catch {
        /* already closed */
      }
    }
  }

  // The voice prime's take/close twins — verbatim mirror of the sfx
  // pair above (audio.js adopts through createVoiceEngine's audioContext
  // param; the engine's destroy closes an adopted context).
  function takePrimeVoiceContext() {
    const c = primeVoiceCtx;
    primeVoiceCtx = null;
    return c;
  }
  function closePrimeVoiceContext() {
    const c = primeVoiceCtx;
    primeVoiceCtx = null;
    if (c) {
      try {
        c.close();
      } catch {
        /* already closed */
      }
    }
  }

  // Icon pipeline (handoff C): read the manifest and preload what it
  // lists. Replay never starts an extraction: the CS2 read is the one
  // atomic first-run gate (MapPackPrompt), so when icons are not there
  // Replay just falls back. On a missing manifest every card falls back
  // to text labels automatically (iconUrls stays null) and the manifest's
  // note surfaces ONCE as a .note-amber, same spirit as packNote. Guarded
  // by `live` after every await: a late load must not write into an
  // unmounted view.
  async function loadIcons() {
    const m = await loadIconManifest(); // resolves to a manifest on every path
    if (!live) return;
    if (m.count > 0) {
      iconUrls = m.icons;
      iconMap = await preloadIcons(Object.keys(m.icons)); // per-name nulls, never rejects
      if (!live) return;
      renderer?.setIcons(iconObj); // late arrival — startEngine pushes it when pre-engine
    }
    if (!m.extracted) {
      iconNote = m.note || 'equipment icons unavailable — player cards fall back to text labels';
    }
  }

  // defaultEntryTick — where a replay starts when the entry URL makes
  // NO time promise (nav.entrySeekTick returned null): the FIRST counted
  // round's start, so a pre-reprocess legacy warmup/knife row is never
  // the opening frame (the owner's ruling: entry at round 1 — and since
  // the pre-pistol sanitization gate the timeline stream itself now
  // STARTS AT round 1, so this is also the stream's first frame). No
  // counted round → 0, but the stream is empty then too (the gate writes
  // nothing pre-pistol) and the existing frames === 0 guards render a
  // blank replay — never a guessed time.
  function defaultEntryTick() {
    for (const r of rounds) {
      if (isCounted(r) && Number.isFinite(r.startTick)) return r.startTick;
    }
    return 0;
  }

  // --- Tier-2 progress (the loading ladder — PRODUCT.md "### Defaults") ---
  // The preload's stage ledger, subscribed while `loading` — transient
  // state: never seeded, never remembered, never in the URL (AGENTS.md
  // "State placement": loading is neither route-query nor registry
  // state). progress 0 = indeterminate (StatusChip's spinner); a
  // percentage only ever appears over an honest denominator (positions
  // bytes vs Content-Length, map layers i/N) — never a fabricated one.
  // preloadArm is bumped by load() AFTER it starts the preload: this
  // effect can run first (onMount's load() is the later site), and
  // without the bump it would subscribe to no entry at all.
  let preloadProgress = $state(null);
  let preloadArm = $state(0);
  $effect(() => {
    id;
    preloadArm;
    preloadProgress = null;
    const off = onReplayPreloadProgress(id, (p) => {
      preloadProgress = p;
    });
    return off;
  });

  // The details line under the indicator: the stage label, plus the
  // count for the determinate stages (fmtBytes is the one canonical byte
  // formatter). unit 'bytes' is the Content-Length-denominated positions
  // stream; the only other determinate unit is the map layer count.
  const loadDetail = $derived.by(() => {
    if (soundsPending) return ` ${S.replay.preparingSounds}`;
    const p = preloadProgress;
    if (!p || !p.stage) return '';
    if (p.total > 0 && p.unit === 'bytes') {
      return ` ${p.stage} — ${fmtBytes(p.done)} of ${fmtBytes(p.total)}`;
    }
    if (p.total > 0) return ` ${p.stage} — ${p.done} of ${p.total} layers`;
    return ` ${p.stage}…`;
  });
  // The bar's figure is the preload's overall pct (monotone across stages);
  // the detail line above keeps the head stage's own count.
  const loadPct = $derived(preloadProgress && preloadProgress.pct > 0 ? Math.min(1, preloadProgress.pct) : 0);

  // soundsPending — the load gate's wait for the replay's sounds (awaitSounds):
  // true while the loading placeholder shows "Preparing sounds…".
  let soundsPending = $state(false);

  // awaitSounds — the sound gate: every sound the replay can play is decoded
  // into the session bank BEFORE playback starts, so no decode lands in the
  // first seconds of play (the owner's probe: ~94 decodes, 120–280 ms frame
  // stalls, when a replay opened before the idle warm-up finished). Resolves
  // when the decodes settle or ENSURE_DECODED_TIMEOUT_MS elapses (the rest
  // keep decoding in the background); never rejects. Skipped (resolves at
  // once) when the manifest is empty or missing, or audio cannot decode here.
  // The URL set is the bank's manifestSoundUrls — the same listing sfx preload
  // uses for its urgent set. Resolves without starting anything when the
  // replay was closed meanwhile: the caller checks `live`.
  async function awaitSounds() {
    const manifest = await loadSoundManifest().catch(() => null);
    const urls = manifestSoundUrls(manifest);
    if (urls.length === 0 || !canDecodeAudio() || !live) return;
    const t0 = performance.now();
    soundsPending = true;
    try {
      await ensureDecoded(urls, { timeoutMs: ENSURE_DECODED_TIMEOUT_MS });
    } finally {
      soundsPending = false;
      frameProbe.mark('sfx.gate', performance.now() - t0);
    }
  }

  // Live analysis refresh (SIDECAR-PLAN S5): a library change while this replay
  // is open re-reads meta.json. Only when the analysis stream's state or
  // fingerprint moved does it re-read analysis.json and re-apply what the stream
  // feeds: the enemy-visibility windows (the radar gate), the world (kill credit
  // and death drops, via loadWorld's overlay merge) and the floors. Refreshes
  // chain, so overlapping events run one after another.
  let analysisChain = Promise.resolve();
  // refreshAnalysis queues the refresh on the chain (overlapping triggers run
  // one after another) and returns ITS promise, so a caller that has to
  // sequence behind it can — the analysis-done refresh below must let this
  // re-key the analysis memo before any other reader touches it. A failure
  // never rejects the chain: the next refresh still runs.
  function refreshAnalysis() {
    const run = analysisChain.then(applyAnalysisRefresh, applyAnalysisRefresh);
    analysisChain = run.catch(() => {});
    return analysisChain;
  }
  async function applyAnalysisRefresh() {
    if (!live || loading || noSidecar || !data || !meta) return;
    const r = await refreshAnalysisStream(id).catch(() => null);
    if (!live || !r || !r.changed) return;
    enemyVis = windowRows(r.stream);
    analysisTeams = teamRows(r.stream);
    sfx?.setTeams(analysisTeams);
    renderer?.setSideIndex(sideIdx);
    analysisPending = r.stream.state !== CURRENT;
    analysisStats = statsFromStream(r.stream.state === CURRENT ? r.stream.doc : null);
    pushRadarPresence();
    const [w, ix] = await Promise.all([
      loadWorld({ matchId: id, players: meta.players || [], stateIndex, ticks: data.ticks, tickRate: meta.tickRate ?? 0 }).catch(() => null),
      replayElevation(id).catch(() => null),
    ]);
    if (!live) return;
    if (w) {
      world = w;
      pushWorld();
    }
    elevation = ix;
    if (renderer) renderer.setElevation(elevation);
  }

  // --- Live refresh on spectra:analysis-done (owner ruling 2026-12-14) --------
  // A recompute that finishes while THIS replay is open must be seen live.
  // analysis-done is the completion signal that carries this match ({matchId,
  // error} — AnalysisDoneEvent); library-changed does not fire for a SUCCESSFUL
  // recompute (import/reprocess and failure flips only), so without this the
  // viewer keeps pre-recompute data until the component is destroyed — and
  // keep-alive never destroys it on a same-id navigation.
  //
  // The publish has already rewritten the round-attributed sidecar docs by the
  // time this arrives (library.PublishAnalysis → RewriteReplayRounds runs inside
  // the compute, before the event is emitted), so every step here READS what is
  // already there. An `error` payload refreshes too: a failed run leaves the
  // docs as they are (the rewrite is atomic per doc) and meta.json reports the
  // honest pending state, which is exactly what the UI should show.
  function analysisDoneRefresh(payload) {
    if (!live || !payload) return; // gone — a late event never applies (this
    // instance's isCurrent is `live`, false after cleanup())
    if (Number(payload.matchId) !== Number(id)) return; // another match's run: nothing here reads it
    if (noSidecar) return; // no sidecar docs to refresh
    if (loading) {
      // load() owns this match's FIRST read and its own applies; re-running the
      // refresh under it would race those slots. Arm it instead: maybeStart
      // runs it once the load settles.
      pendingAnalysisRefresh = true;
      return;
    }
    runAnalysisRefresh();
  }

  // runAnalysisRefresh — the refresh, IN ORDER: the cheap meta.json read first
  // (refreshAnalysis → refreshAnalysisStream: state/fingerprint compare, a
  // conditional analysis.json refetch, the re-apply of everything the stream
  // feeds — enemy visibility, teams/stats/pending, the world and the floors),
  // and only THEN the event documents, which carry no meta key of their own and
  // are therefore refetched unconditionally by their readers. Growing the meta
  // contract to make them conditional would buy nothing: they are small, read
  // once per completion, and the producer's doc set is what is moving.
  //
  // The order is load-bearing: refreshAnalysisStream re-keys the analysis memo
  // it compares against, so it must finish (and re-apply) BEFORE any other
  // reader touches that memo — a feed pull first would satisfy the compare from
  // the fresh read and skip the view's own re-apply, leaving the overlays on
  // pre-recompute data.
  function runAnalysisRefresh() {
    refreshAnalysis()
      .catch(() => {}) // fail-soft: the event docs below refetch either way
      .then(
        whenCurrent(isCurrent, () => {
          // The four docs the rewrite touches — rows/events now, sounds/generic
          // beside them — dropped WHOLE-SESSION: forgetEventStreams is one call
          // over every memoized document (meta and details ride the same memo),
          // and a per-doc drop would hard-code the producer's doc set here, to
          // be wrong the moment it grows. The cost is one small JSON read per
          // doc for the ONE open match, only on its own completion.
          forgetEventStreams();
          feedRefresh++; // the feed re-pulls pages + markers through its own effect
          refreshEngineRows(); // the rows the engine holds (below)
        }),
      );
  }

  // pendingAnalysisRefresh — an analysis-done that landed DURING load() (armed
  // above, cleared when the load settles in maybeStart).
  let pendingAnalysisRefresh = false;

  // refreshEngineRows — the rows the ENGINE holds, which load() read once from
  // the same documents the rewrite replaces: the connection/blind/chat rows
  // (readEventDocs — the preload's own derivation, so there is one copy of it)
  // and the sound rows, plus the round-clock time limits. Re-applied through the
  // SAME setters startEngine pushed them with (pure data, replaced on set), so
  // the canvas chat, the flash overlay, the card-visibility fold, the footstep
  // cues and the round clock follow the rewrite without a remount. Fail-soft:
  // a reader resolves null (eventstream reports it missing), never rejects, and
  // an absent document lands as the same empty default load() would show.
  function refreshEngineRows() {
    Promise.all([
      readEventDocs(id),
      loadSoundStream(id),
      Promise.all([loadRowsStream(id), loadDetailsStream(id)]).catch(() => null),
    ])
      .then(
        whenCurrent(isCurrent, ([ev, sounds, limits]) => {
          applyEventDocs(ev);
          applySoundRows(sounds);
          applyTimeLimits(limits);
          // The load-time "a document is absent" note stands (it is never
          // cleared by a refresh — a doc that was missing stays reported); a
          // doc that goes missing NOW joins it.
          eventDataMissing = eventDataMissing || missingEventStreams().length > 0;
          renderer?.setBlinds(blindRows);
          renderer?.setChat(chatLines);
          sfx?.setSoundEvents(soundRows);
        }),
      )
      .catch(whenCurrent(isCurrent, () => {})); // the readers above never reject; belt and braces
  }

  // --- The row applies shared by load()'s slots and the analysis-done refresh --
  // One copy of each derivation: load()'s progressive slots apply them when the
  // replay opens, refreshEngineRows re-applies them when a rewrite replaces the
  // documents under an open replay.

  // applyEventDocs — the connection rows (the card-visibility fold), the blind
  // rows joined with their narrow duration side channel (the flash-white
  // overlay, victim resolved to its slot) and the canvas chat.
  function applyEventDocs(ev) {
    connRows = (ev && ev.connRows) || [];
    const blinds = (ev && ev.blinds.rows) || [];
    const durs = (ev && ev.blinds.durs) || [];
    const msBySeq = new Map((durs || []).map((d) => [d.seq, d.ms]));
    const slotBySteam = new Map();
    (meta?.players || []).forEach((p, i) => {
      if (p && p.steamId) slotBySteam.set(String(p.steamId), i);
    });
    const rows = [];
    for (const b of blinds) {
      const ms = Number(msBySeq.get(b.seq));
      const slot = slotBySteam.get(String(b.victim || ''));
      if (slot == null || !(ms > 0) || !Number.isFinite(b.tick)) continue;
      rows.push({ slot, tick: b.tick, ms });
    }
    blindRows = rows;
    chatLines = (ev && ev.chatLines) || [];
  }

  // applySoundRows — the presence-gated sound_events rows (the footstep cues).
  function applySoundRows(rows) {
    soundRows = rows || [];
  }

  // applyTimeLimits — the round clock budget: the round_start rows' stored
  // timeLimit payload, keyed by the round the row carries (hudFor reads it per
  // playhead tick, so a refreshed map shows on the next frame). Fail-soft: no
  // rows, no payload or a failed read leaves the map empty and the clock keeps
  // the renderer's ROUND_TIME_S fallback.
  function applyTimeLimits(pair) {
    const map = new Map();
    const [rows, details] = pair || [];
    if (rows && details) {
      for (const r of rows) {
        if (r.kind !== 'round_start') continue;
        const raw = detailOf(details, r.seq).detailJson;
        if (!raw) continue;
        try {
          const p = JSON.parse(raw);
          if (p && Number.isFinite(p.timeLimit)) map.set(r.round, p.timeLimit);
        } catch {
          /* an unparseable payload answers nothing */
        }
      }
    }
    timeLimits = map;
  }

  async function load() {
    loading = true;
    loadError = '';
    // One fetch per event document per Replay open: drop the memo from any earlier
    // open, so a reprocessed match is never served from its previous parse.
    forgetEventStreams();
    forgetAnalysisStream();
    eventDataMissing = false;
    analysisPending = false;
    analysisSettled = false;
    analysisGate.reset();
    // VOICE PRIME (first-load audio): the voice AudioContext is born
    // HERE — synchronously at load() entry, before any await — so its
    // first resume attempt runs inside the opening click's user
    // activation window. Born later instead (setEnabled at engine
    // construction, after the async load), the context stays suspended
    // until the first replay interaction, whose pointerdown then pays
    // the whole audio device start synchronously in its own frame.
    // No voice in this match → the engine never adopts it and the
    // failure/unmount paths close it (closePrimeVoiceContext).
    if (live && !primeVoiceCtx) primeVoiceCtx = primeAudioContext();
    entrySel = query.sel || '';
    entrySelTick = 0;
    entryDefaultTick = 0;
    // A linked landmark must be visible on entry — the selection lives in
    // the feed/detail pane, which the collapsed default would hide. (A
    // SCOPED link's reveal is the shouldRevealFeed effect above — mount
    // run — not this entry-sel path.)
    if (entrySel) eventsOpen = true;
    // Icon pipeline (handoff C) in the BACKGROUND: manifest read, then
    // preload — a slow CS2 scan must never delay first paint, and the
    // cards stay reactive to the late iconMap either way.
    loadIcons().catch(() => {});
    // Sound-manifest PRIME (first-load audio): start the cold manifest
    // fetch NOW so it overlaps the bundle/sidecar reads below instead of
    // serializing after startEngine — the session memo means every later
    // load hits a warm promise and skips this entirely. Once the manifest
    // proves NON-EMPTY, create the sfx AudioContext EARLY (within the
    // opening click's user activation window) and attempt one silent
    // resume: the CONTEXT is what must be born inside that window, not
    // the engine — startEngine still constructs the engine behind the
    // same sm.count gate and adopts this context through
    // createSfxEngine's audioContext param. Not awaited: the engine
    // stays off this critical path. No sounds → no context; cleanup()
    // closes a context no engine ever adopted.
    loadSoundManifest()
      .then((sm) => {
        if (!live || primeCtx || !sm || !sm.count) return;
        primeCtx = primeAudioContext();
      })
      .catch(() => {});
    try {
      // Every read below is a progressive SLOT (lib/progressive.js): the frame
      // draws at once and each slot fills in as it settles. The uncached heavy
      // reads are the preload's per-stage promises (replayStages — one memo
      // entry per match, start-if-missing, never restarted); the cachedRead
      // reads call the services directly (the preload primed their keys, so
      // they are cache hits). A slot given `after: parent` starts once its
      // parent has a value. A failed slot that the frame needs surfaces
      // loadError once; the memo entry is dropped so a LATER visit retries.
      const stages = replayStages(id, { force: true });
      // Re-arm the progress subscription on THIS entry: the $effect above may
      // have run before load() existed (it would then have found no memo).
      preloadArm++;
      // onSettle re-checks the engine start after EVERY slot settles (value,
      // nodata, failed, or a child settled by its parent). The per-apply
      // maybeStart calls below cover only the value path: a voice index or a
      // sound read that settles nodata or fails never reaches them, and a cold
      // open can leave one of those as the last canvas stage.
      const reads = progressive({ isCurrent: () => live, errText, onSettle: () => maybeStart() });
      const surface = (msg) => {
        if (!live || loadError) return;
        loadError = msg;
        // A SURFACED failure drops its memo entry (only a rejected one can
        // go): this visit's error stands alone, a later visit retries fresh.
        closePrimeContext();
        closePrimeVoiceContext();
        dropRejectedReplayPreload(id);
      };

      // The canvas and playback start once THEIR stages have settled (the
      // engine takes every one of them at creation: its world, voice and
      // round pushes are startEngine's). The chrome never waits on this.
      let engineStarted = false;
      const maybeStart = () => {
        if (engineStarted || !live || loadError || noSidecar) return;
        for (const name of CANVAS_STAGES) {
          const s = reads.get(name);
          if (!s || s.state === 'pending') return;
        }
        engineStarted = true;
        // The sound gate (awaitSounds) holds the loading state until the
        // replay's sounds are decoded; the engine then starts as before.
        awaitSounds().then(() => {
          if (!live || loadError) return;
          loading = false;
          if (pendingAnalysisRefresh) {
            // An analysis-done landed while load() owned this match's reads:
            // every slot has applied now, so the live refresh runs at last.
            pendingAnalysisRefresh = false;
            runAnalysisRefresh();
          }
          return svelteTick().then(() => {
            if (!live || loadError) return;
            pushPreEngine();
            startEngine();
          });
        }).catch((e) => {
          // A throw on the way to the engine (pre-engine pushes, createEngine,
          // createRenderer) must show, not die as an unhandled rejection with a
          // black canvas and a play button that does nothing.
          console.error('[replay] engine start failed:', e);
          surface(S.replay.startFailed);
        });
      };

      // The load-time prefs are read FRESH — never off the memo (preload.js:
      // kvstore writes emit NO flush event, so a volume/skip-freeze change
      // made in Settings would be served stale). Every read fail-softs to null.
      reads.add(
        'prefs',
        () =>
          Promise.all([
            getPref(REPLAY_PREF.skipFreeze).catch(() => null),
            getPref(REPLAY_PREF.uiLayers).catch(() => null),
            getPref('voice_volume').catch(() => null),
            getPref('guns_volume').catch(() => null),
            getPref('utility_volume').catch(() => null),
            getPref('c4_volume').catch(() => null),
            getPref('announcer_volume').catch(() => null),
            getPref('footsteps_volume').catch(() => null),
            getPref('drops_volume').catch(() => null),
            getPref(SPATIAL_PREF).catch(() => null),
            ...Object.values(MUTE_PREFS).map((k) => getPref(k).catch(() => null)),
          ]),
        {
          apply: ([skipPref, uiLayersPref, vv, gv, uv, cv, av, sv, dv, spPref, ...mv]) => {
            // Skip-freeze: unset / unreadable → OFF (the freeze skip is opt-in).
            uiSkipFreeze = skipPref === true;
            // Visibility settings (ui_layers): restored before the first
            // draw — startEngine pushes uiHud + uiTrails to the renderer.
            overlayDiag('pref raw', typeof uiLayersPref, uiLayersPref);
            restoreUiLayers(uiLayersPref);
            overlayDiag('parsed', { score: uiHud.score, feed: uiHud.feed });
            svelteTick().then(() => overlayDiag('popover DOM', [...document.querySelectorAll('.rp-ui-pop label')].map((l) => [l.textContent.trim(), l.querySelector('input')?.checked])));
            // Replay-audio faders: null maps through prefVolume's per-key default.
            uiVoiceVol = prefVolume(vv);
            uiGunsVol = prefVolume(gv);
            uiUtilVol = prefVolume(uv);
            uiC4Vol = prefVolume(cv);
            uiAnnouncerVol = prefVolume(av);
            uiStepsVol = prefVolume(sv, FOOTSTEPS_VOL_DEFAULT); // muted by uiStepsMuted
            uiDropsVol = prefVolume(dv);
            uiSpatialMode = prefSpatial(spPref);
            // The starting mutes, set before the first engine starts (maybeStart waits for this read),
            // so no sound plays before its mute arrives.
            startMutes = Object.fromEntries(Object.keys(MUTE_PREFS).map((b, i) => [b, prefMute(mv[i], b)]));
            uiVoiceMutedAll = startMutes.voice;
            uiGunsMuted = startMutes.guns;
            uiUtilMuted = startMutes.utility;
            uiC4Muted = startMutes.c4;
            uiAnnouncerMuted = startMutes.announcer;
            uiStepsMuted = startMutes.footsteps;
            uiDropsMuted = startMutes.drops;
            maybeStart();
          },
        },
      );

      // The replay meta: the GATE. A match without a sidecar (or a meta that
      // never resolves to one) shows the noSidecar panel and nothing else.
      // The match facts (map, side switches, team names, rounds) are meta.json's
      // own header: they arrive with the meta gate, so there is no database read
      // beside it.
      reads.add('meta', () => stages.meta, {
        fail: surface,
        apply: (m) => {
          meta = m;
          noSidecar = !m || !m.hasSidecar;
          matchMap = (m && m.map) || '';
          sideSwitches = (m && m.sideSwitches) || 0;
          roundSides = (m && m.roundSides) || [];
          teamNames = (m && m.teamNames) || null;
          maybeStart();
        },
      });
      // The round rows ride the meta gate (meta.json's header), read as their own
      // step so they land after the meta like the database read they replace.
      reads.add('rounds', () => stages.meta.then((m) => (m && m.rounds) || []).catch(() => []), {
        apply: (rs) => {
          rounds = rs || [];
          // The DEFAULT entry tick (no explicit ?tick=): resolved from the
          // first counted round, once rounds have landed.
          entryDefaultTick = defaultEntryTick();
          maybeStart();
        },
      });
      // The round clock budget: the round_start rows' stored timeLimit
      // payload (detail_json `timeLimit`), read once through the memoized
      // sidecar documents. Fail-soft: no rows, no payload or a failed read
      // leaves the map empty and the clock keeps the renderer's
      // ROUND_TIME_S fallback — a stored value only ever refines it.
      reads.add('timeLimits', () => Promise.all([loadRowsStream(id), loadDetailsStream(id)]).catch(() => null), {
        apply: (pair) => {
          applyTimeLimits(pair);
          maybeStart();
        },
      });
      // The map-content notice: an asset-route read keyed by the map name the
      // meta carries. Presentation only: no notice and a failed read both show none.
      reads.add('contentMap', () => stages.meta.then((m) => (m && m.hasSidecar ? loadMapNotice(m.map) : null)).catch(() => null), {
        apply: (n) => {
          mapContentLine = n ? contentNoticeText(n) : '';
        },
      });

      // Enemy-visibility ranges (match-wide, cached by the loader): the
      // hidden-team radar gate. Fail-soft: no ranges = a hidden team's players
      // stay hidden, a shown team is unaffected.
      reads.add(
        'enemyVis',
        () => loadAnalysisStream(id).catch(() => ({ state: 'pending', doc: null })),
        {
          apply: (stream) => {
            // Settled first: applied, or failed soft (the catch above resolves to
            // a pending stream, so a soft failure lands here too). Set before the
            // rest, so a throw below cannot leave the export waiting.
            analysisSettled = true;
            analysisGate.settle();
            enemyVis = windowRows(stream);
            analysisTeams = teamRows(stream);
            sfx?.setTeams(analysisTeams);
            renderer?.setSideIndex(sideIdx);
            analysisPending = !stream || stream.state !== CURRENT;
            analysisStats = statsFromStream(stream && stream.state === CURRENT ? stream.doc : null);
            pushRadarPresence();
          },
        },
      );

      // Voice: presence gates the controls; the index (players + lanes + the
      // sparse-window map) is a dependent read, so it starts only once the
      // presence flag has a value. It also needs the timeline span (positions).
      const voicePresenceS = reads.add(
        'voicePresence',
        () => getVoicePresence(id).catch(() => null),
        {
          apply: (p) => {
            voicePresence = p;
            voicePlayers = [];
            voiceWindows = null;
          },
        },
      );
      reads.add(
        'voiceIndex',
        async (presence) => {
          if (!presence || !presence.hasVoice) return null;
          const [m, d] = await Promise.all([stages.meta, stages.positions]);
          if (!m || !m.hasSidecar || !d) return null;
          const tr = normTickRate(m.tickRate);
          const span = d.ticks[d.frames - 1] - d.ticks[0];
          return getVoiceIndex(id, Math.max(1, Math.ceil(span / tr)), voiceWindowTicks(tr)).catch(
            () => null,
          );
        },
        {
          after: voicePresenceS,
          apply: (vidx) => {
            if (!vidx) {
              voicePlayers = [];
              voiceWindows = null;
              return;
            }
            voicePlayers = vidx.players || [];
            voiceWindows = vidx.windows || null;
            speakIdx = vidx.lanes ? buildSpeakingIndex(vidx.lanes) : null;
            renderer?.setVoices({
              colors: playerColorSlots,
              speaking: speakIdx ? speakingFor : null,
            });
          },
        },
      );

      // The parsed position store (the canvas's data) and the radar pack.
      reads.add('positions', () => stages.positions, {
        fail: surface,
        apply: (d) => {
          // A null store on a match that HAS a sidecar (noSidecar keeps its own
          // panel) would otherwise leave the canvas black with no message.
          if (!d) {
            if (!noSidecar) surface(S.replay.positionsMissing);
            return;
          }
          data = d;
          maybeStart();
        },
      });
      reads.add('pack', () => stages.pack, {
        fail: surface,
        apply: (p) => {
          pack = p ? p.pack : null;
          packTf = p ? p.transform : null;
          layerTiles = p ? p.layerTiles : null;
          doorGeom = (p && p.doors) || null;
          maybeStart();
        },
      });
      // The learned elevation index is its OWN slot, read fresh on every
      // open (preload.js startElevation): the floor scan announces nothing,
      // so the memoized pack must not carry the document. Fail-soft null —
      // no marks, never a load error. In CANVAS_STAGES, so the engine still
      // starts with the index in hand (it rode the pack stage before).
      reads.add('elevation', () => stages.elevation, {
        apply: (ix) => {
          elevation = ix;
          maybeStart();
        },
      });
      // Player-state stream (fail-soft null inside loadState): the cards'
      // "no state" placeholders when absent, exactly as before.
      reads.add('state', () => stages.state, {
        apply: (s) => {
          stateIndex = s;
          maybeStart();
        },
      });
      // The world dataset (landmarks, kit evidence, drop/stamp side channels).
      reads.add('world', () => stages.world, {
        apply: (w) => {
          world = w;
          maybeStart();
        },
      });
      // Conn / blind / chat rows: the card-visibility rule, the flash-white
      // overlay (blind rows joined with their durations, dropped when the
      // victim resolves to no slot) and the canvas chat. Fail-soft inside.
      reads.add('events', () => stages.events, {
        fail: surface,
        apply: (ev) => {
          applyEventDocs(ev);
          eventDataMissing = missingEventStreams().length > 0;
          maybeStart();
        },
      });

      // Player sounds (footsteps/lands/jumps/fall damage): PRESENCE first — a
      // match whose sound table is empty fetches nothing and stays silent.
      const soundPresenceS = reads.add(
        'soundPresence',
        () => loadSoundStream(id).then((rows) => soundPresenceOf(rows, id)),
        {},
      );
      reads.add(
        'soundEvents',
        (pres) => {
          const total = pres && Number.isFinite(pres.total) ? pres.total : 0;
          return total > 0 ? loadSoundStream(id) : null;
        },
        {
          after: soundPresenceS,
          apply: (rows) => {
            applySoundRows(rows);
            eventDataMissing = missingEventStreams().length > 0;
            maybeStart();
          },
        },
      );
    } catch (e) {
      if (live) {
        loadError = errText(e);
        // A load that dies before startEngine never adopts the primed
        // context — close it here (cleanup() is the unmount backstop).
        closePrimeContext();
        closePrimeVoiceContext();
        // A SURFACED failure drops its memo entry (only a rejected one
        // can go — see dropRejectedReplayPreload): this visit's error
        // stands alone — load() runs once per mount, so there is no
        // refetch loop — while a LATER visit retries fresh instead of
        // replaying one transient failure for the whole session. The
        // no-op handler inside preloadReplay keeps the window before
        // this point free of unhandled rejections.
        dropRejectedReplayPreload(id);
      }
    }
  }

  // The canvas and playback wait on these slots (the frame does not).
  const CANVAS_STAGES = ['prefs', 'meta', 'rounds', 'positions', 'pack', 'elevation', 'state', 'world', 'events', 'voiceIndex', 'soundEvents'];

  // The pushes that the old load() made before startEngine: the state stream,
  // the bullet / decoy / round rows, to whichever consumers exist (renderer and
  // sfx are normally null here; startEngine pushes the real ones).
  function pushPreEngine() {
    renderer?.setStateIndex(stateIndex);
    renderer?.setSideIndex(sideIdx);
    // ONE derivation feeds both consumers (same rows, read-only).
    const bullets = deriveBullets(stateIndex, { ticks: data?.ticks, rounds, tickRate: meta?.tickRate });
    renderer?.setBullets(bullets);
    sfx?.setBullets(bullets);
    renderer?.setDecoyPlan(decoyPlanFor());
    sfx?.setDecoyPlan(decoyPlanFor());
    sfx?.setRounds(rounds);
    sfx?.setTeams(analysisTeams);
  }

  // afterFrames(fn) — run fn after two animation frames, so the DOM that the
  // engine's state change just wrote has been painted before the work runs.
  // A hidden tab stops rAF, so a 500 ms timer is the backstop. Runs at most
  // once; callers re-check their own session (live / engine identity).
  function afterFrames(fn) {
    let done = false;
    const run = () => {
      if (done) return;
      done = true;
      fn();
    };
    if (typeof requestAnimationFrame === 'function') {
      requestAnimationFrame(() => requestAnimationFrame(run));
    }
    setTimeout(run, 500);
  }

  // deferAutoplay(eng) — the first-launch autoplay, started after the first
  // DOM flush has settled (Svelte's tick, then two frames) instead of inside
  // startEngine, so the first played frame is not stacked on the mount work.
  // Same semantics as the synchronous play it replaces:
  //   - the user pressing play/pause meanwhile wins: any playing change seen
  //     on the engine cancels the autoplay (the watch is removed either way);
  //   - a deactivated instance (collapsed dock) is never started: the
  //     "would have played" record is set, so expanding resumes playback;
  //   - a torn-down or replaced engine is a no-op (engine identity + live).
  // engine.play() is idempotent, so an activation resume racing this call
  // can never double-play.
  function deferAutoplay(eng) {
    let userPlayed = false;
    const offWatch = eng.onChange((st) => {
      if (st.playing) userPlayed = true;
    });
    svelteTick().then(() =>
      afterFrames(() => {
        offWatch();
        if (!live || engine !== eng) return;
        if (userPlayed) return;
        if (!active) {
          wasPlaying = true;
          return;
        }
        probeTimed('engine.play', () => eng.play());
      }),
    );
  }

  // frameprobe: the startEngine span (pre-play, for reference). The body is
  // unchanged in startEngineBody; the wrapper times it on every path.
  function startEngine() {
    const engineT0 = performance.now();
    try {
      startEngineBody();
    } finally {
      frameProbe.mark('replay.startEngine', performance.now() - engineT0);
    }
  }

  function startEngineBody() {
    teardown();
    if (!canvasEl || !data || !data.frames) {
      // Was a silent return: the replay stayed black with no reason shown.
      if (!loadError) loadError = S.replay.positionsMissing;
      return;
    }
    // One shared scene (lib/replay/scene.js): the engine now, so the probe
    // report and the close/reopen driver can read it; the renderer is built
    // by scene.start below, after the probe setup, in the same order as before.
    scene = createReplayScene({
      canvas: canvasEl,
      data,
      tickRate: meta.tickRate,
      players,
      // Manual pan/zoom: drop to Free for the session (the selector
      // follows; nothing is persisted) — and, per spec
      // 17, a drag while FOLLOWING releases follow too (the engine can
      // never keep a followSlot under a camera mode that fights it).
      // The WHEEL is exempt: renderer zoomAt changes only the scale and
      // anchors on the followed player, so it never reaches this path
      // while following. camMode is written BEFORE setFollow: the
      // onChange mirror below must not read a stale 'follow' and bounce
      // back to smart. A ?follow= entry is dropped as well
      // (releaseFollow's contract), or the next route write would
      // re-arm it.
      onUserCamera: () => {
        // paused camera moves re-read the viewport (spatial audio). A failure
        // here must not abort the camera move or the pan that called us.
        try {
          sfx?.refreshSpatial();
        } catch (err) {
          if (!spatialRefreshWarned) {
            spatialRefreshWarned = true;
            console.warn('[replay] spatial audio refresh failed; camera move continues:', err);
          }
        }
        camMode = 'free';
        if (engine && engine.state.followSlot != null) engine.setFollow(null);
        if (query.follow) navigateFilter(filter, { keepFollow: false });
      },
    });
    engine = scene.engine;
    // frameprobe report sink (armed probes only; a no-op otherwise): the
    // sound-bank state at OPEN is captured here, before playback warms it.
    const bankAtOpen = frameProbe.armed ? soundBank.progress() : null;
    // Dev-only close-and-reopen driver: the live voice and sfx engines (their
    // AudioContexts are read at the close, before the teardown).
    if (frameProbe.armed) closeReopenProbe.setAudioSource(() => ({ voice: voiceEngine, sfx }));
    probeStop = startProbeReport({
      engine,
      matchId: id,
      environment: () => ({
        userAgent: navigator.userAgent,
        dpr: window.devicePixelRatio,
        canvas: canvasEl ? { w: canvasEl.width, h: canvasEl.height } : null,
        soundBankWarmAtOpen: bankAtOpen ? bankAtOpen.ready > 0 : null,
        soundBankAtOpen: bankAtOpen,
        soundBank: soundBank.progress(),
      }),
    });
    // Round freeze windows + the skip-freeze choice, pushed BEFORE the
    // entry seek and the autoplay: the engine consults rounds only inside
    // loop() (the freeze auto-skip), and rounds loaded in load() are
    // complete by now — the first played frame already knows every window.
    // The scene's ordered push: every view-derived input is read at this point,
    // in the order the renderer has always been fed. The overlay push is the
    // current-state push (the popover may have flipped an element before the
    // engine rebuilt), except over the collapsed dock, where active is false.
    scene.setHeBlastReach(heBlastReachU);
    const started = scene.start(composeRendererInputs(rendererView(), {}));
    renderer = started.renderer;
    const sessionBullets = started.bullets;
    offChange = engine.onChange((st) => probeTimed('onChange.total', () => {
      uiFrame = st.frame;
      uiTick = st.tick;
      uiPlaying = st.playing;
      uiSpeed = st.speed;
      uiFollow = st.followSlot;
      // Remember the followed player for the camera dropdown: switching
      // away to Free/Smart releases follow (uiFollow → null) but a later
      // switch back to Follow must resume THIS player (see lastFollowed).
      if (st.followSlot != null) lastFollowed = st.followSlot;
      uiLoopFrom = st.loopFrom;
      uiLoopTo = st.loopTo;
      uiLoopOn = st.loopEnabled;
      uiSkipFreeze = st.skipFreeze;
      // Camera reconciliation (spec 17): the F / 1-9 keys and the canvas
      // drag drive engine follow directly, so the dropdown follows the
      // ENGINE — following renders 'follow' over the smooth smart camera,
      // a release returns to smart. Guarded so the explicit Smart/Free
      // choices (which release follow first) never bounce.
      const following = st.followSlot != null;
      if (following !== (camMode === 'follow')) {
        camMode = following ? 'follow' : 'smart';
        renderer.setCameraMode('smart');
      }
      // setHud carries the score/round payload AND schedules the HUD paint
      // (coalesced by the renderer to one per display frame).
      probeTimed('onChange.hud', () => renderer.setHud(hudFor(st.tick)));
      // svelte.flush: the DOM patch Svelte schedules for this change. Queued
      // after the state writes above, so it runs once the flush has drained.
      if (frameProbe.enabled) {
        const tf = performance.now();
        queueMicrotask(() => frameProbe.mark('svelte.flush', performance.now() - tf));
      }
    }));
    input = attachReplayInput({
      canvas: canvasEl,
      engine,
      renderer,
      matchId: id,
      slotCount: players.length || 10,
      // Keep-alive gating: while collapsed (active false) the window keys
      // (Space/,/./digits…) and the canvas pan/wheel are inert — this
      // instance stays attached across the dock round trip, so no
      // detach/re-attach dance (and no keys leaking into the match view).
      isActive: () => active,
      // [ / ] — the SAME round→tick rule the prev/next buttons use
      // (roundNav is null-disabled at either end; onRibbonRound keeps an
      // unknown number in place), so the key can never jump where the
      // button would refuse to.
      onRound: (dir) => {
        const n = dir < 0 ? roundNav.prev : roundNav.next;
        if (n != null) onRibbonRound(n);
      },
      // X — the VIEW's toggle (never engine.toggleSkipFreeze): it flips
      // the ui state, pushes the engine AND persists the `skip_freeze`
      // pref, exactly like the toolbar button.
      onSkipFreeze: toggleSkipFreeze,
      // S — the PNG save's settle (the button's doSnapshot passes the SAME
      // handler): failures land in the transport's snapshot chip instead of
      // the console; a cancel settles null and surfaces nothing.
      onSnapshotResult,
    });
    ro = new ResizeObserver(() => renderer.resizeIfChanged());
    ro.observe(stageEl);
    // M4: voice is ON BY DEFAULT (spec 11). setEnabled(true) starts it
    // by itself — where the platform allows it immediately, otherwise
    // silently on the first interaction (audio.js's retry listeners);
    // there is no gesture hint. hearTick re-arms the same call from the
    // landmark detail.
    if (voicePresence && voicePresence.hasVoice) {
      voiceEngine = createVoiceEngine({
        engine,
        matchId: id,
        // The load()-entry prime, adopted exactly like the sfx engine's
        // (see takePrimeVoiceContext): born inside the opening click's
        // activation window, so its device start is never paid by the
        // first replay interaction's frame.
        audioContext: takePrimeVoiceContext(),
        fetchPCM: (steamId, fromTick, toTick) =>
          fetchVoicePCM(id, steamId, fromTick, toTick),
        onError: (msg) => {
          uiVoiceErr = msg;
        },
        onStateChange: (s) => {
          uiVoiceOn = s.enabled;
          uiVoiceErr = s.error;
          uiVoiceMutedAll = s.mutedAll;
        },
      });
      voiceEngine.setPlayers(voicePlayers);
      // The server-exact window map (null → the engine fetches every
      // window: fail-open, never a skipped window on a missing map).
      voiceEngine.setWindows(voiceWindows);
      voiceEngine.setMasterVolume(uiVoiceVol); // the popover's Voice fader
      voiceEngine.setMutedAll(startMutes.voice); // the saved starting mute, before any sound
      // The per-player mute map survives engine rebuilds (the player
      // cards own its UI); the per-column team mutes survive the same
      // way — re-apply each muted column as a set so a rebuilt engine
      // can never disagree with what the cards show.
      for (const p of voicePlayers) {
        if (uiVoiceMute[p.steamId]) voiceEngine.setMuted(p.steamId, true);
      }
      for (const col of ['left', 'right']) {
        if (teamMuted[col]) voiceEngine.setMutedMany(teamSteamIds(col), true);
      }
      // The volume sliders survive the rebuild the same way: each player's
      // level is pushed again from the view-owned slider maps.
      for (const p of voicePlayers) pushVoiceLevel(p.steamId);
      voiceEngine.setEnabled(true).catch(() => {});
    } else {
      // No voice in this match: the load()-entry voice prime is never
      // adopted — close it (the same rule as the no-sounds sfx path).
      closePrimeVoiceContext();
    }
    // Sound effects (guns + utility + C4 + announcer — the sound half
    // of the replay): the manifest read is MEMOIZED and PRIMED at load()
    // entry (one fetch per page load — the cold fetch overlaps the
    // bundle/sidecar reads, so load() ran it first), and an EMPTY
    // manifest — sounds never extracted — skips creation entirely: no
    // AudioContext, no retry listener, silent cues. The engine then
    // takes the same inputs the renderer gets (drawNorm, the bullets.js
    // rows + the rounds freeze gate) and the popover's persisted fader
    // levels. Construction is deferred to the microtask, so the entry
    // seek below has already happened and the engine's first change
    // seeds instead of replaying it; the AudioContext itself was primed
    // EARLIER (load()'s prime — inside the opening click's activation
    // window) and is adopted here through audioContext.
    const startedEngine = engine;
    // The sound engine is built AFTER two frames (afterFrames), so its
    // construction never lands inside the first played frames. The guards
    // run again inside: a teardown or unmount before it fires is a no-op.
    loadSoundManifest().then((sm) => afterFrames(() => probeTimed('sfx.ctor', () => {
      if (!live || engine !== startedEngine || sfx || !sm) return;
      if (!sm.count) {
        closePrimeContext(); // no sounds → the primed context is never adopted
        return;
      }
      sfx = createSfxEngine({
        engine: startedEngine,
        matchId: id,
        audioContext: takePrimeContext(),
        onError: (msg) => {
          sfxErr = msg;
        },
      });
      sfx.setRounds(rounds); // freeze gate + the counted gate for the cue lists
      sfx.setTeams(analysisTeams); // the clinch flags (the analysis stream's teams rows; [] while pending)
      // The sound pulse's gate: a hidden team's shot pulses only while the live engine would play it.
      if (scene) {
        scene.setSoundPulseGate(
          (bucket, group, pos) => (sfx ? sfx.heardAt(bucket, group, pos) : false),
          () => (sfx ? sfx.pulseKey() : ''),
        );
      }
      if (scene) scene.setPlayerSoundCues(() => (sfx ? sfx.playerSoundCues() : []));
      // THE world push for the sfx engine: the SAME world rows (kill
      // rows carry the pre-normalization victimHelmet stamp world.js
      // joined) and the SAME decoy plan the renderer just got — one
      // dataset, two consumers, once per engine construction.
      pushWorld('sfx');
      // Player sounds: the presence-gated sound_events rows (load()
      // fetched them only when the match has any) — the footstep cue
      // list is rebuilt from them, gated against the manifest keys.
      sfx.setSoundEvents(soundRows);
      // Spatial attenuation (Attenuated mode only): the renderer's own projection,
      // viewport size and shooter sample, read-only. Off never reads them.
      // slotOf/frameOf resolve a footstep's player (steamId → the sidecar
      // slot table, meta.players) and its tick (the engine's frame index).
      const slotOfSteamId = new Map(players.map((p, i) => [String(p?.steamId || ''), i]));
      sfx.setSpatialView({
        project: (p) => (renderer ? renderer.worldToScreen(p.x, p.y, p.z) : null),
        size: () => ({ w: canvasEl ? canvasEl.clientWidth : 0, h: canvasEl ? canvasEl.clientHeight : 0 }),
        playerPos: (slot, frame) => (renderer ? renderer.playerPosAt(slot, frame) : null),
        slotOf: (steamId) => {
          const key = String(steamId || '');
          return key && slotOfSteamId.has(key) ? slotOfSteamId.get(key) : -1;
        },
        frameOf: (tick) => startedEngine.frameForTick(Math.max(startedEngine.firstTick, tick)),
      });
      sfx.setSpatialMode(uiSpatialMode);
      // Gun cues: bullets.js' ONE derivation of the state stream (the
      // renderer's tracers read the same rows) — guns-only and
      // freeze-filtered upstream, so the sound engine just plays them.
      probeTimed('sfx.bullets', () => sfx.setBullets(sessionBullets));
      sfx.setVolume(uiGunsVol);
      sfx.setUtilityVolume(uiUtilVol);
      sfx.setC4Volume(uiC4Vol);
      sfx.setAnnouncerVolume(uiAnnouncerVol);
      // The footsteps fader ships at FOOTSTEPS_VOL_DEFAULT (0.8) while the
      // bus ships MUTED — applying both explicitly keeps the engine's
      // own defaults and the UI state in lockstep.
      sfx.setFootstepsVolume(uiStepsVol);
      sfx.setDropsVolume(uiDropsVol);
      sfx.setMuted('guns', uiGunsMuted);
      sfx.setMuted('utility', uiUtilMuted);
      sfx.setMuted('c4', uiC4Muted);
      sfx.setMuted('announcer', uiAnnouncerMuted);
      sfx.setMuted('footsteps', uiStepsMuted);
      sfx.setMuted('drops', uiDropsMuted);
      // Cue lists built here, before play, so the first engine emit does
      // not pay sfx.rebuildCues inside the first played frame.
      sfx.prepareCues(startedEngine.state.tick);
    })));
    // Entry position rides the URL — durable and deep-linkable.
    // entrySeed is the ONE resolution (nav.entrySeed → entrySeekTick):
    // ?tick= is the only position SOURCE — the round scope
    // (?roundFrom=/?roundTo=) is feed-filter state and NEVER seeks, so
    // a scope-only URL resolves null here; null means the URL made NO
    // time promise, and then the load-time default (entryDefaultTick:
    // the first counted round's start) applies; a ?sel= landmark
    // that resolved before the engine was up applies in between —
    // never when a ?tick= promise exists (seekEntry's guard: the
    // tick/loop seed owns the position). The LANDING rule is applied
    // below: both promises → the loop's start (owner ruling
    // 2026-11-18).
    // Applied once HERE per fresh load — the keep-alive's seed watcher
    // ("Keep-alive entry seed" above) owns every DISTINCT resolution
    // after it: entry-once PER DISTINCT SEED, not per load. Identical-
    // value churn (filter edits keeping ?tick=, expandReplayHash round
    // trips, ?back= rewrites) resolves the same seed and applies nothing.
    const seed0 = entrySeed(query, rounds);
    // The LOOP-START landing (owner ruling 2026-11-18): a seed that
    // carries BOTH promises (?tick= + ?loop= — every event link that
    // establishes a loop) lands at the LOOP's start, never at the event
    // tick; a tick-only seed seeks itself, and a loop-only seed seeks
    // nothing (falls through to the sel/default legs exactly as before).
    // Landing on loop.from is inclusive — engine.seekTick keeps an armed
    // range whose bound it sits on (engine.test.js) — and the order stays
    // seek → bounds → arm, so the arm can never be cancelled by the seek
    // it follows.
    if (seed0.seek != null && seed0.loop != null) engine.seekTick(seed0.loop.from);
    else if (seed0.seek != null) engine.seekTick(seed0.seek);
    else if (entrySelTick) engine.seekTick(entrySelTick);
    else if (entryDefaultTick) engine.seekTick(entryDefaultTick);
    // Entry loop — the URL's SECOND entry promise (nav.entryLoopRange;
    // the seek above is the first): bounds first, then arm (setLoop
    // never enables, setLoopEnabled never arms an invalid range).
    // Applied once here, right after the seek; the watcher re-arms only a
    // DISTINCT range (nav.entrySeedPlan), so in-session query churn can
    // neither re-apply nor cancel a loop — and the range-edit rule
    // (onLoopTime) owns every later change, stripping ?loop= from the
    // URL as it goes.
    if (seed0.loop) {
      engine.setLoopTicks(seed0.loop.from, seed0.loop.to);
      engine.setLoopEnabled(true);
    }
    // Seed the ONE last-applied record both paths write: the MOUNT
    // resolution becomes the watcher's baseline, so mount + a later
    // identical-value navigation can never double-apply (and a
    // no-promise mount records null, the same "no promise" a later
    // plain navigation resolves).
    appliedSeed = seed0;
    renderer.setHud(hudFor(engine.state.tick)); // first HUD paint (redraws)
    ready = true;
    // A replay starts playing as soon as it is ready — startEngine runs
    // ONCE per load (in-session filter changes never re-run it), so this
    // fires on first launch only; every later seek/filter keeps the
    // playback position. NEVER while deactivated (keep-alive): a load
    // chain finishing over the collapsed dock must start PAUSED (no
    // autoplay from the dock; only the remembered intent in wasPlaying
    // resumes it). Both orders are covered:
    //   load finishes INACTIVE → stays paused; activation applies
    //     wasPlaying (recorded at leave: no engine yet → "would have
    //     played") and starts it;
    //   user returns FIRST → active is already true here, so the play
    //     lands exactly like a fresh entry.
    // The export window never plays its own replay: it runs the export, and the
    // visible window keeps the playback (exportwindow.js).
    if (active && !exportWinReq) deferAutoplay(engine);
  }

  function togglePlay() {
    engine?.toggle();
  }

  // onMiniToggle / onMiniToggleKey — the caption bar's REAL play/pause
  // control (collapsed only; the passive ▶ resume marker is retired):
  // it plays/pauses the ENGINE while the dock shows it — real playback
  // (audio + motion) inside the mini frame — and OWNS wasPlaying while
  // collapsed, so the activation effect's resume rule continues from
  // exactly this state: dock play → wasPlaying = true (expand keeps
  // playing), dock pause → wasPlaying = false (expand stays paused — a
  // deliberate dock pause is never resumed). The glyph follows the live
  // uiPlaying mirror (the template), so no state is written twice here.
  // Isolation is the close-X pattern (App.svelte closeReplay /
  // onDockCloseKey): stopPropagation on BOTH events — the panel wrapper
  // is the expand target, so neither its click nor its Enter/Space
  // handler can ever be reached from this button — and NO preventDefault
  // on keydown: the focused BUTTON's native click activation performs
  // the toggle in a real browser (jsdom never synthesizes it). Nothing
  // here touches setOverlaysVisible: the world-only dock rule holds
  // through a dock-play.
  // stopDockEvent — the caption bar's controls live inside the expand
  // target (App's .rp-keepalive panel): their clicks and keys must never
  // bubble up and expand the dock (the scrubber, the −/+ buttons).
  function stopDockEvent(e) {
    e.stopPropagation();
  }

  function onMiniToggle(e) {
    e.stopPropagation();
    if (!engine) return; // pre-engine load over the dock: inert until ready
    if (engine.state.playing) {
      engine.pause();
      wasPlaying = false; // deliberate dock pause: expand must stay paused
    } else {
      engine.play();
      wasPlaying = true; // dock play: expand keeps playing
    }
  }

  function onMiniToggleKey(e) {
    e.stopPropagation(); // no preventDefault — the native button click fires the toggle
  }

  function onSpeed(e) {
    engine?.setSpeed(Number(e.currentTarget.value));
  }

  function onScrub(e) {
    // Scrub-drag draw coalescing (renderer requestDraw): mark the canvas
    // dirty BEFORE the seek so the seek's synchronous change cascade
    // (onChange → setHud) stores the HUD payload and lets ONE rAF paint
    // the burst's latest position — one draw per display frame instead
    // of one per input event. The seek itself is untouched: the engine
    // state still updates per event, the flush just rides the next frame
    // (input ordering preserved — engine.js is not involved in this).
    renderer?.requestDraw();
    engine?.seekFrame(Number(e.currentTarget.value));
  }

  function onLoopInput() {
    engine?.setLoop(uiLoopFrom, uiLoopTo);
  }

  // onLoopTime resolves a typed TIME to a frame: parseClock (fmt.js —
  // the inverse of the displayed fmtClock, same grammar), clamp the
  // seconds to the match range (0 → the stream's last tick), then the
  // engine's exact-frame binary search (frameForTick) lands on the first
  // frame at/after that instant, clamped to the stream. An empty field
  // CLEARS the bound (−1 — the engine's "unset"); anything unparseable
  // restores the displayed value instead, so no state changes and the
  // field snaps back to what it showed rather than a NaN reaching the
  // loop.
  //
  // RANGE-EDIT RULE: an edit that actually CHANGES a bound turns the
  // loop OFF — the user is defining a NEW range and gets one click to
  // start it (the Loop toggle), not stop-then-start. Hooked ONLY on
  // this handler's two success paths (clear + parsed commit): a parse
  // failure changes nothing and must not flip, and an $effect over the
  // bounds would also fire on the mount-time ?loop= apply (startEngine
  // below) and cancel it — the EDIT is the trigger, so it lives in the
  // handler. The entry ?loop= is dropped from the URL with it (URL ≈
  // engine state): a refresh after an edit must not resurrect the
  // pre-edit range.
  function loopBoundEdited(changed) {
    if (!changed) return;
    // setLoop (onLoopInput) may already have disabled it — clearing a
    // bound makes the interval invalid — so this is a guarded no-op
    // then, and never toggleLoop's enable-while-off trap.
    engine?.setLoopEnabled(false);
    // Only URLs that carry the promise rewrite it; a session without
    // ?loop= keeps its hash byte-identical (sel/tick/back untouched).
    if (query.loop) navigateFilter(filter, { keepLoop: false });
  }

  function onLoopTime(which, e) {
    const input = e.currentTarget;
    const shown = which === 'from' ? loopFromText : loopToText;
    const raw = String(input.value ?? '').trim();
    const prev = which === 'from' ? uiLoopFrom : uiLoopTo;
    if (raw === '') {
      const changed = prev !== -1; // clearing an already-empty bound changes nothing
      if (which === 'from') uiLoopFrom = -1;
      else uiLoopTo = -1;
      onLoopInput();
      loopBoundEdited(changed);
      return;
    }
    const sec = parseClock(raw);
    const tr = normTickRate(meta?.tickRate); // the same basis loopClockOf displays
    if (Number.isNaN(sec) || !data || !data.frames || !data.ticks || !engine) {
      input.value = shown;
      return;
    }
    const t0 = data.ticks[0];
    const total = tickSeconds(data.ticks[data.frames - 1] - t0, tr);
    const at = t0 + Math.min(Math.max(0, sec), total) * tr;
    const frame = Math.min(engine.frameForTick(at), data.frames - 1);
    const changed = frame !== prev;
    if (which === 'from') uiLoopFrom = frame;
    else uiLoopTo = frame;
    onLoopInput();
    loopBoundEdited(changed);
  }

  function toggleLoop() {
    engine?.toggleLoop();
  }

  // The loop trigger: while a loop is ACTIVE a click turns it off (the
  // popover stays shut — opening it would bury the one-click off), and
  // only while it is off does a click open the range popover.
  function onLoopButton() {
    // An open popover is dismissed first; only a click with it closed
    // cancels an active loop.
    if (loopOpen) {
      loopOpen = false;
    } else if (uiLoopOn) {
      loopOpen = false;
      toggleLoop();
    } else {
      loopOpen = !loopOpen;
    }
  }

  // loopAroundTicks — THE one in-session derivation of the loop-length
  // window AROUND a tick, in TICKS: ± LOOP_SECS at the match tick rate,
  // the `from` side floored at 0 (a negative bound is never legal — the
  // same clamp as nav.entryLoopAround). With skip-freeze ON the window is
  // LIVE time (rounds.js loopAroundSkippingFreeze): freeze time is not
  // counted, so a ±LOOP_SECS loop started on a round's first live tick
  // still covers that round's first 10 s instead of reaching back into
  // the freeze. Both armLoopAroundTick (bounds → arm) and
  // armLoopAroundSeek (the landing = this window's START) read it — the
  // frame clamping stays in armLoopAroundTick, where it belongs.
  function loopAroundTicks(tick) {
    const tr = normTickRate(meta?.tickRate);
    const half = LOOP_SECS * tr;
    if (uiSkipFreeze) {
      const lastTick = data?.frames ? data.ticks[data.frames - 1] : Infinity;
      return loopAroundSkippingFreeze(rounds, tick, half, lastTick);
    }
    return { from: Math.max(0, tick - half), to: tick + half };
  }

  // armLoopAroundTick — the ONE in-view loop armer: the loop-length window
  // AROUND a tick (loopAroundTicks above), stated as ENGINE bounds. The
  // window CLAMPS at the stream edges — frameForTick floors at 0 and the
  // `to` side clamps to the last frame — so it SHRINKS near an edge,
  // never wraps. This is the in-session twin of nav.entryLoopAround (THE
  // ?loop= stamper for the singular-event category — same ±half
  // arithmetic, same LOOP_SECS width, cross-referenced here rather than
  // re-derived from a second rule): it states the range as ENGINE bounds
  // instead of a URL string, because stamping the URL from inside Replay
  // would re-mint it and drop the filter / `sel` state. Unlike a bound
  // EDIT (loopBoundEdited — whose job is to disable) this never disarms
  // first: bounds, then arm, exactly the entry ?loop='s order (startEngine's
  // apply above), and the URL's promise is dropped on the way (an edit
  // owns the URL: a refresh must not resurrect the pre-click range) — but
  // only when there was one, so a session without ?loop= keeps its hash
  // byte-identical.
  function armLoopAroundTick(tick) {
    if (!engine || !data) return;
    const { from, to } = loopAroundTicks(tick);
    const f0 = engine.frameForTick(from); // clamps to 0
    const f1 = Math.min(data.frames - 1, engine.frameForTick(to));
    engine.setLoop(f0, f1); // never enables by itself
    if (query.loop) navigateFilter(filter, { keepLoop: false });
    engine.setLoopEnabled(true); // arm, like the entry ?loop= apply
  }

  // loop10 — the loop popover's quick-range button, beside the Loop
  // toggle: arm the loop-length window around the PLAYHEAD in one click.
  function loop10() {
    armLoopAroundTick(uiTick);
  }

  // enterTheater — the ONLY way into theater mode (the top bar's
  // #rp-theater cluster cell; the stage's .rp-theater-exit is the way
  // out — theater hides the whole top bar, so the exit button is the
  // only control left standing).
  // Every popover PANEL lives inside the transport toolbar, so entering
  // closes them all: their state would survive the transport's unmount
  // and the panels would remount OPEN on exit, floating over the stage
  // with no toolbar around them.
  function enterTheater() {
    theater = true;
    loopOpen = speedOpen = camOpen = followOpen = volOpen = uiOpen = false;
  }

  // Theater mode floats the two team-card columns over the stage's edges
  // (style.css: .replay-view.theater .replay-body > .tc-col). The smart
  // camera must fit in the band they leave open, so syncSideInsets measures
  // each column (its width + the CSS edge offset) and pushes the pair to the
  // renderer. Outside theater, or with the cards unmounted (the collapsed
  // dock), both insets are 0 and the fit is the full canvas again.
  const THEATER_CARD_EDGE = 8; // px — the .tc-col inset from the stage edge (style.css)
  // [left, right] insets for the scene push (zeros outside theater).
  function measureSideInsets() {
    if (!theater || !bodyEl) return [0, 0];
    const cols = [...bodyEl.children].filter((c) => c.classList.contains('tc-col'));
    const insetOf = (col) => (col ? col.offsetWidth + 2 * THEATER_CARD_EDGE : 0);
    return [insetOf(cols[0]), insetOf(cols[cols.length - 1])];
  }
  // The kill feed's floor: the stage y of the right-hand card column's top, so
  // the feed draws only the rows that end above the cards. null (no floor)
  // outside theater or when the right column is not rendered.
  function measureFeedFloor() {
    if (!theater || !bodyEl || !canvasEl) return null;
    const cols = [...bodyEl.children].filter((c) => c.classList.contains('tc-col'));
    const right = cols[cols.length - 1];
    if (!right || !right.offsetWidth) return null; // not rendered (display: none)
    return right.getBoundingClientRect().top - canvasEl.getBoundingClientRect().top;
  }
  // The chat's floor: the stage y of the LEFT card column's bottom edge, so the
  // chat's top row stays below the column. null outside theater or when the
  // left column is not rendered.
  function measureChatFloor() {
    if (!theater || !bodyEl || !canvasEl) return null;
    const cols = [...bodyEl.children].filter((c) => c.classList.contains('tc-col'));
    const left = cols[0];
    if (!left || !left.offsetWidth) return null; // not rendered (display: none)
    return left.getBoundingClientRect().bottom - canvasEl.getBoundingClientRect().top;
  }
  function syncSideInsets() {
    if (!renderer) return;
    const [insetL, insetR] = measureSideInsets();
    renderer.setSideInsets(insetL, insetR);
    renderer.setFeedFloor(measureFeedFloor());
    renderer.setChatFloor(measureChatFloor());
  }
  // Re-measure whenever theater, the card mount (active) or the columns'
  // own widths change; the observer only exists while theater is on.
  $effect(() => {
    const on = theater;
    const body = bodyEl;
    void active;
    // syncSideInsets → renderer.setSideInsets draws when a inset changed;
    // that draw's callbacks must not subscribe this effect.
    untrack(() => syncSideInsets());
    if (!on || !body) return;
    const cardObs = new ResizeObserver(() => syncSideInsets());
    for (const col of body.children) {
      if (col.classList.contains('tc-col')) cardObs.observe(col);
    }
    // The body too: a stage resize moves the column's top without resizing it.
    cardObs.observe(body);
    return () => cardObs.disconnect();
  });

  // Pref `ui_layers` (frontend-owned kvstore pref, the drop_layers encoding):
  // a comma list of the ON tokens, from score / feed / chat / ctrl / trails
  // (UI_LAYER_TOKENS, from lib/replay/uilayers.js). Any token not listed
  // is OFF. An UNSET pref (null/undefined — the kvstore returns nil for a
  // missing key) takes the defaults. A stored "" is a real choice
  // (everything off).
  // overlayDiag — TEMPORARY startup diagnostic for the "overlay rows unchecked on
  // startup" report. Logs only under Vite DEV or a `#/replay/<id>?probe=1` hash
  // (the existing probe gate); a normal build logs nothing. Reads only, no behaviour.
  function overlayDiag(...args) {
    const q = new URLSearchParams((globalThis.location?.hash ?? '').split('?')[1] ?? '');
    if (!import.meta.env?.DEV && q.get('probe') !== '1') return;
    console.info('spectra-replay-overlay', ...args);
  }
  function restoreUiLayers(v) {
    const s = parseUiLayers(v);
    uiHud = s.hud;
    uiTrails = s.trails;
  }
  function persistUiLayers() {
    const on = UI_LAYER_TOKENS.filter((t) => (t === 'trails' ? uiTrails : uiHud[t]));
    setPref(REPLAY_PREF.uiLayers, on.join(',')).catch(() => {});
  }

  // setUiLayer — ONE popover row's checkbox (the E3 rework of the old
  // single toggleHud): flips that element's flag and pushes the whole
  // triple (the setDropLayers push pattern — one flag, one push; the
  // renderer spread-merges). Canvas layers only: the score box, kill
  // feed and chat map {score→hud, feed, chat}; `ctrl` (the stage's
  // .rp-ctrl-list rows) is DOM-only — it gates the template directly and
  // never reaches the renderer. The master gate is untouched here:
  // setOverlaysVisible belongs to the keep-alive dock rule (boolean
  // `active`), never to an element. The flag is persisted in `ui_layers`
  // (durable across entries and reloads), and payloads keep flowing while
  // an element is hidden (setHud's additive semantics) so re-checking
  // repaints without a re-push.
  function setUiLayer(key) {
    uiHud[key] = !uiHud[key];
    if (key !== 'ctrl') renderer?.setOverlayLayers({ hud: uiHud.score, feed: uiHud.feed, chat: uiHud.chat });
    persistUiLayers();
  }

  // toggleTrails — the overlays popover's player-trails row: flip the
  // flag, push it (renderer.setTrails, the same one-flag push as the
  // drop layers) and persist it with the other UI rows.
  function toggleTrails() {
    uiTrails = !uiTrails;
    renderer?.setTrails(uiTrails);
    persistUiLayers();
  }

  // toggleSkipFreeze — view state + engine push + durable write, all in
  // one click (the toggleDropLayer pattern): the `skip_freeze` pref IS
  // the whole toggle state, so a reload restores exactly this. The
  // engine ships the matching setSkipFreeze/toggleSkipFreeze pair (the
  // setLoopEnabled/toggleLoop precedent) for callers that drive the
  // engine directly; the pref lives here, view-side.
  function toggleSkipFreeze() {
    uiSkipFreeze = !uiSkipFreeze;
    engine?.setSkipFreeze(uiSkipFreeze);
    setPref(REPLAY_PREF.skipFreeze, uiSkipFreeze).catch(() => {});
  }

  // The Follow player selector (spec 17) — only rendered while camMode
  // is 'follow'. Picking a player keeps the camera smooth (smart);
  // releasing follow itself happens through the control group's dismiss
  // row, the F/1-9 keys or a manual drag (never an empty option that
  // would strand camMode on 'follow' with no followSlot).
  function onFollowPlayer(e) {
    const v = e.currentTarget.value;
    if (v !== '') {
      const slot = Number(v);
      engine?.setFollow(slot);
      lastFollowed = slot; // resume target for the next Follow selection
    }
  }

  // onSnapshotResult — input.js's PNG-save settle contract (the snapshot()
  // it imports): an Error to surface, or null when the save settled without
  // one (written, or the native dialog cancelled — cancel stays silent by
  // save.js's contract, and the null clears a stale error on a retry).
  // The message names WHAT failed (snapshot, not export) and carries
  // the canonical errText reason; the chip in the transport owns the ✕.
  let snapError = $state('');
  function onSnapshotResult(e) {
    snapError = e ? `snapshot save failed: ${errText(e)}` : '';
  }

  function doSnapshot() {
    if (canvasEl && engine) {
      snapshot(canvasEl, id, engine.state.tick, onSnapshotResult, renderer);
    }
  }

  // --- M4 voice controls (kept for the player-card phase) -------------------
  // Per-player mute: the state + handler survive the voice-bar removal —
  // the next phase mounts the chips on the player cards and reuses these.
  function toggleVoiceMute(steamId) {
    uiVoiceMute[steamId] = !uiVoiceMute[steamId];
    voiceEngine?.setMuted(steamId, !!uiVoiceMute[steamId]);
  }

  // Per-team mute (spec 22): flip the column's flag — the cards derive
  // `muted` from it — and drive the voice engine in ONE setMutedMany.
  // On UNMUTE the individually-muted players are re-applied:
  // setMutedMany(false) cleared their engine flags too, and the card
  // formula (muteAll || team || per-player) must never disagree with
  // what is actually audible.
  function toggleTeamMute(col) {
    const v = !teamMuted[col];
    teamMuted[col] = v;
    const ids = teamSteamIds(col);
    voiceEngine?.setMutedMany(ids, v);
    if (!v) {
      for (const sid of ids) if (uiVoiceMute[sid]) voiceEngine?.setMuted(sid, true);
    }
  }
  // Stable handlers for the two column buttons — a new closure per frame
  // would rewrite both onclick handlers on every playhead tick.
  const toggleLeftTeamMute = () => toggleTeamMute('left');
  const toggleRightTeamMute = () => toggleTeamMute('right');

  // The voice level sliders. A player's level is their slider times their
  // team's slider; a player in neither column (no roster row) takes the
  // player slider alone. The engine's per-source gain is the only place
  // the product lives (audio.js setVolume).
  function teamOfSid(sid) {
    if (teamSteamIds('left').includes(sid)) return 'left';
    if (teamSteamIds('right').includes(sid)) return 'right';
    return null;
  }
  function pushVoiceLevel(sid) {
    const key = String(sid);
    const team = teamOfSid(key);
    voiceEngine?.setVolume(key, voiceLevel(uiVoiceVolPlayer[key] ?? 100, team ? uiTeamVol[team] : 100));
  }
  function setPlayerVolume(sid, pct) {
    const key = String(sid);
    uiVoiceVolPlayer[key] = pct;
    pushVoiceLevel(key);
  }
  function setTeamVolume(col, pct) {
    uiTeamVol[col] = pct;
    for (const sid of teamSteamIds(col)) pushVoiceLevel(sid);
  }
  const setLeftTeamVolume = (pct) => setTeamVolume('left', pct);
  const setRightTeamVolume = (pct) => setTeamVolume('right', pct);

  // Mute all (spec 18) — now the VOICE row's mute inside the volume
  // popover. The engine owns the flag — setMutedAll emits and the
  // onStateChange mirror updates uiVoiceMutedAll (aria-pressed/styling),
  // so the control and the engine can never disagree. No voice in this
  // match → the row's controls are disabled (voiceEngine stays null,
  // no-op); the guns/utility/C4/announcer/footsteps rows keep working
  // either way.
  function toggleVoiceMuteAll() {
    if (!voiceEngine) return;
    const next = !uiVoiceMutedAll;
    voiceEngine.setMutedAll(next);
    persistMute('voice', next);
  }

  // Volume popover faders: `input` applies live (the engine gains follow
  // immediately), `change` persists the level to the kvstore key the
  // Settings tab reads back — one key per category, shared default.
  const VOL_KEYS = {
    voice: 'voice_volume',
    guns: 'guns_volume',
    utility: 'utility_volume',
    c4: 'c4_volume',
    announcer: 'announcer_volume',
    footsteps: 'footsteps_volume',
    drops: 'drops_volume',
  };

  function onVolInput(bucket, e) {
    const v = Math.max(0, Math.min(1, Number(e.currentTarget.value) / 100));
    if (bucket === 'voice') {
      uiVoiceVol = v;
      voiceEngine?.setMasterVolume(v);
    } else if (bucket === 'guns') {
      uiGunsVol = v;
      sfx?.setVolume(v);
    } else if (bucket === 'c4') {
      // Explicit, never the fall-through: the C4 fader owns its own
      // bus (beeps + explosion) — routing it to utility would move the
      // wrong gain.
      uiC4Vol = v;
      sfx?.setC4Volume(v);
    } else if (bucket === 'announcer') {
      // Explicit too: the announcer fader owns the voice-line bus —
      // the fall-through would move utility instead.
      uiAnnouncerVol = v;
      sfx?.setAnnouncerVolume(v);
    } else if (bucket === 'footsteps') {
      // …and the footsteps fader owns the player-sound bus (the 5th
      // gain) — the fall-through would move utility instead.
      uiStepsVol = v;
      sfx?.setFootstepsVolume(v);
    } else if (bucket === 'drops') {
      // …and the drops fader owns the item-landing bus (its own gain).
      uiDropsVol = v;
      sfx?.setDropsVolume(v);
    } else {
      uiUtilVol = v;
      sfx?.setUtilityVolume(v);
    }
  }

  function onVolChange(bucket) {
    const level =
      bucket === 'voice'
        ? uiVoiceVol
        : bucket === 'guns'
          ? uiGunsVol
          : bucket === 'c4'
            ? uiC4Vol
            : bucket === 'announcer'
              ? uiAnnouncerVol
              : bucket === 'footsteps'
                ? uiStepsVol
                : bucket === 'drops'
                  ? uiDropsVol
                  : uiUtilVol;
    setPref(VOL_KEYS[bucket], level).catch((e) => (sfxErr = errText(e)));
  }

  // The popover's mutes flip the sfx engine and persist the new state under the MUTE_PREFS key
  // (the same key Settings reads), so the next replay opens with it. Per-player and team mutes
  // are not on this path.
  function persistMute(bucket, m) {
    setPref(MUTE_PREFS[bucket], m).catch((e) => (sfxErr = errText(e)));
  }

  function toggleGunsMute() {
    uiGunsMuted = !uiGunsMuted;
    sfx?.setMuted('guns', uiGunsMuted);
    persistMute('guns', uiGunsMuted);
  }

  function toggleUtilMute() {
    uiUtilMuted = !uiUtilMuted;
    sfx?.setMuted('utility', uiUtilMuted);
    persistMute('utility', uiUtilMuted);
  }

  function toggleC4Mute() {
    uiC4Muted = !uiC4Muted;
    sfx?.setMuted('c4', uiC4Muted);
    persistMute('c4', uiC4Muted);
  }

  function toggleAnnouncerMute() {
    uiAnnouncerMuted = !uiAnnouncerMuted;
    sfx?.setMuted('announcer', uiAnnouncerMuted);
    persistMute('announcer', uiAnnouncerMuted);
  }

  function toggleStepsMute() {
    uiStepsMuted = !uiStepsMuted;
    sfx?.setMuted('footsteps', uiStepsMuted);
    persistMute('footsteps', uiStepsMuted);
  }

  function toggleDropsMute() {
    uiDropsMuted = !uiDropsMuted;
    sfx?.setMuted('drops', uiDropsMuted);
    persistMute('drops', uiDropsMuted);
  }

  // The trigger reads "warn" only when EVERY audible category is muted —
  // without voice in the match the audible set is guns + utility + C4 +
  // announcer. The FOOTSTEPS bus only counts while it can actually make
  // sound: it ships MUTED (uiStepsMuted — the unmute is the user's one
  // deliberate act), and a 0-fader bus is silent even unmuted, so
  // either state keeps the trigger from reporting "everything audible is
  // muted".
  const audioAllMuted = $derived(
    (!voicePresence || !voicePresence.hasVoice || uiVoiceMutedAll) &&
      uiGunsMuted &&
      uiUtilMuted &&
      uiC4Muted &&
      uiAnnouncerMuted &&
      (uiStepsVol === 0 || uiStepsMuted) &&
      (uiDropsVol === 0 || uiDropsMuted),
  );
  // Keyboard hints — the toolbar's last cell rides these ONE per line in
  // its title tooltip ('\n' makes every browser render them stacked; a
  // ' · ' join renders as one long line). VIEW-LOCAL by design: the
  // shortcuts are this view's own (input.js's are stubbed in the DOM
  // harness), so the list lives beside its only consumer instead of
  // being imported.
  const KBD_HINTS = [
    'Space play/pause',
    ', . speed',
    '←/→ step',
    'Shift+←/→ ±64 frames (~1s)',
    '[ ] round',
    'L loop',
    'F follow',
    '1-9, 0 select',
    'X skip freeze',
    'S snapshot',
  ];
</script>

<div class="view replay-view" class:theater data-no-animate>
  <!-- Main column — the FIRST child of the view (the landmark rail
       joins as its sibling when expanded, so both columns' headers
       share the same top line). Its first line is the top bar: the
       Close · Minimize · Theater cluster left (macOS traffic-light
       order — Close exits to the ?back= origin AND tears the instance
       down through App's closeReplay, Minimize is the old Back
       behavior verbatim: exit to the origin with the instance kept
       alive in the dock, Theater hides this bar + the transport), the
       round ribbon in the middle cell (spec 13 — it shrinks before the
       buttons do), and the help `?` plus the collapsed landmark-rail
       toggle (spec 14) right. The buttons and the ?/toggle ride the
       bar's two EQUAL wings (.rp-cluster / .rp-tools — half the spare
       width each), so the ribbon cell between them lands on the bar's
       center, which is the stage's center: the ribbon reads centered
       over the radar. The cluster and the toggle used to float
       inside the render stage; the stage's corners belong to the
       HUD/canvas now. The toggle keeps the rail-visible gate the
       stage-floated one had (it appears exactly when the canvas does)
       plus the {#if !eventsOpen} gate: when the rail is open its
       aside header owns the toggle instead, at the same height as this
       bar. -->
  <div class="replay-main" class:exp-nodomfx={EXP_NODOMFX}>
    <!-- {#if !theater && active} — theater mode hides the WHOLE top line
         (the jsdom harness loads no CSS, so display:none would keep these
         focusable: the gate is structural). The cluster, ribbon and the
         rail toggle all go; the feed aside follows the same flag below.
         `active` collapses the line the same structural way: while the
         instance sits in the mini-player dock only the frozen frame and
         .rp-mini-bar remain (the mini shows chrome only on expand). -->
    {#if !theater && active}
    <div class="replay-topbar">
      <!-- The bar's LEFT WING (.rp-cluster — the equal-wing rule lives
           with .replay-topbar in public/style.css): the top-left cluster
           in macOS traffic-light order: Close (exit to
           the back origin + TEAR DOWN via App's closeReplay — the dock
           X's exact path through the onClose prop), Minimize (today's
           Back behavior verbatim: collapse to the keep-alive dock,
           instance alive, resume semantics unchanged — no text label),
           Theater (moved OUT of the transport's control group; the
           stage's .rp-theater-exit stays the way out, because theater
           hides this whole bar). Icon-only .btn cells like their
           neighbors; the ribbon and the right wing keep their places. -->
      <div class="rp-cluster">
        <button class="btn rp-close" aria-label={S.replay.closeLabel} title={S.replay.closeLabel} onclick={closeInstance}>
          <span class="codicon codicon-close" aria-hidden="true"></span>
        </button>
        <button class="btn rp-minimize" aria-label={S.replay.minimizeLabel} title={S.replay.minimizeLabel} onclick={minimize}>
          <span class="codicon codicon-chrome-minimize" aria-hidden="true"></span>
        </button>
        <button
          class="btn rp-theater"
          id="rp-theater"
          aria-label={S.replay.theaterModeAria}
          title={S.replay.theaterModeTitle}
          onclick={enterTheater}
          ><span class="codicon codicon-screen-full" aria-hidden="true"></span></button
        >
      </div>
      <div class="rp-ribbon">
        {#if rounds.length}
          <!-- The canonical RoundStrip (Replay passes onselect, which
               seeks the replay to the round's start tick through the
               round→tick rule; without it the strip's own round-page
               navigation applies). -->
          <RoundStrip
            {rounds}
            current={roundAtPlayhead ? roundAtPlayhead.number : 0}
            matchId={id}
            teamAbove={teamNames ? teamNames.ct : ''}
            teamBelow={teamNames ? teamNames.t : ''}
            {hiddenFinalSide}
            sideAbove={leftSide}
            sideBelow={rightSide}
            teams={analysisTeams}
            {nav}
            onselect={onRibbonRound}
          />
        {/if}
      </div>
      <!-- The bar's RIGHT WING (.rp-tools): the view's help
           affordance (HelpButton.svelte) and the collapsed rail toggle
           (which the expanded feed's own header owns) — one `?`,
           primary chrome only (Part 8's placement ruling). The two wings
           take HALF the bar's spare space each, so the ribbon cell
           between them sits on the bar's center — and the stage is
           centered under it (owner answer: the ribbon is centered over
           the radar). -->
      <div class="rp-tools">
        <HelpButton section="replay" {openDocs} />
        {#if !eventsOpen && railVisible}
          <button
            class="side-toggle rp-rail-toggle"
            aria-expanded="false"
            aria-label={S.fill(S.replay.eventsCountAria, { n: feedCountLabel })}
            title={S.fill(S.replay.eventsCountAria, { n: feedCountLabel })}
            onclick={() => (eventsOpen = true)}
          >
            <span class="codicon codicon-chevron-left" aria-hidden="true"></span>
          </button>
        {/if}
      </div>
    </div>
    {/if}
    {#if loadError}
      <p class="error" role="alert">{loadError}</p>
    {/if}

    {#if noSidecar}
      <div class="panel empty">
        <p class="empty-title" role="status">{S.replay.noReplayData}</p>
        <p class="muted">
          {S.replay.noSidecarNote}
        </p>
        <button class="btn primary" onclick={() => nav('/library')}>
          {S.replay.goToLibrary}
        </button>
      </div>
    {:else if !loadError}
      <!-- The map-pack note (the old .note-amber paragraph above the
           stage) moved INTO the stage's control group — the ONE
           packNote copy; iconNote and the frame-mismatch note keep
           their paragraphs (nothing else shows them). Both paragraphs
           are chrome: gated by `active` so the collapsed dock shows
           only frame + caption. -->
      {#if active && iconNote}
        <!-- Icon extraction failed after one attempt (handoff C): cards
             already fell back to text labels; this says why, once. -->
        <p class="note-amber" role="status">{iconNote}</p>
      {/if}
      {#if analysisPending && !noSidecar}
        <p class="note-amber" role="status">{S.replay.analysisPending}</p>
      {/if}
      {#if eventDataMissing && !noSidecar}
        <p class="note-amber" role="status">
          {S.replay.eventDataUnavailable} {S.replay.eventDataUnavailableNote}
        </p>
      {/if}
      {#if active && meta && data && data.frames !== meta.frames}
        <p class="note-amber" role="status">
          {S.replay.frameMismatchLead} {data.frames}{S.replay.frameMismatchMid} {meta.frames}
        </p>
      {/if}
      <div
        class="replay-body"
        bind:this={bodyEl}
        style:--card-group-alpha={CARD_GROUP_BACKDROP.alpha}
        style:--card-group-radius="{CARD_GROUP_BACKDROP.radius}px"
      >
        <!-- Player-card columns (spec 19): finished-CT LEFT, finished-T
             RIGHT (the grouping is stable across halftime); each column's
             side — and with it the team name color AND every card tint —
             is that team's side AT THE PLAYHEAD (leftSide/rightSide flip
             at halftime, see columnSideAt). Gated by `active`: the
             collapsed dock is frame + caption ONLY (the cards unmount;
             teamMuted/state live in this component and survive). The
             STAGE below is deliberately NEVER gated — the renderer holds
             the canvas element across the dock round trip, so an
             unmount here would leave it drawing into a detached node. -->
        {#if active && !EXP_NOCARDS}
        <TeamColumn
          teamName={leftTeamName}
          finalSide="ct"
          side={leftSide}
          players={cardColumns.left}
          teamMuted={teamMuted.left}
          onToggleTeamMute={toggleLeftTeamMute}
          teamVolume={uiTeamVol.left}
          onSetTeamVolume={setLeftTeamVolume}
          teamHidden={teamHidden.left}
          onToggleTeamHidden={toggleLeftTeamHidden}
          tint={columnTint('left')}
        />
        {/if}
        <div class="replay-stage" bind:this={stageEl}>
          <canvas bind:this={canvasEl} aria-label={S.replay.canvasAria}></canvas>
          <!-- The dock's click-to-expand cue: a veil over the RENDER (this
               stage) only, never the caption (.rp-mini-bar sits below the
               stage). Collapsed only; the .replay-stage:hover rule in
               style.css shows it, and pointer-events:none lets the click
               fall through to the expand target (App's .rp-keepalive). -->
          {#if !active}
            <span class="rp-mini-expand-cue" aria-hidden="true"
              ><span class="codicon codicon-screen-full"></span></span
            >
          {/if}
          <!-- The canvas area until its stages land (positions, pack, state,
               world, events, voice): the frame above is already drawn; this
               placeholder is the only thing that waits on the data. -->
          {#if !data || soundsPending}
            <div class="replay-stage-wait">
              <p class="muted load-progress" role="status">{'Loading replay…' + loadDetail}</p>
            </div>
          {/if}
          <!-- Theater mode's way OUT: rendered only while theater is on,
               a SIBLING of the canvas (outside .rp-ctrl-list and outside
               every overlay-gated block — the one element neither the
               UI popover nor the control group may ever hide: it is the
               only control left on screen, so hiding it would softlock
               the view). TOP-LEFT of the stage — the region map's
               reserved top-left slot (renderer.js); the score box's
               left bound (CTRL_GROUP_BUDGET) keeps the top-center HUD
               clear of it. `active`
               joins the gate only for the collapsed dock (chrome-only
               frame; the button returns with the chrome on expand —
               theater itself survives the round trip). -->
          {#if theater && active}
            <button
              class="btn rp-theater-exit"
              aria-label={S.replay.exitTheaterLabel}
              title={S.replay.exitTheaterLabel}
              onclick={() => (theater = false)}
            >
              <span class="codicon codicon-screen-normal" aria-hidden="true"></span>
            </button>
          {/if}
          <!-- The top-left cluster (Close · Minimize · Theater) and the
               collapsed landmark-rail toggle used to float here (top-left
               / top-right of the stage); both now live in the main
               column's .replay-topbar above —
               the stage's corners belong to the overlay region map now
               (renderer.js): the theater-exit button top-left while
               theater mode is on, the canvas score box top-center, the
               kill feed top-right, the chat bottom-left, the DOM
               control group bottom-right. -->
          <!-- Control group: one row per NON-DEFAULT control state
               (ctrlRows — every state already had a mirror, so this adds
               no plumbing). It is the ONE copy of each line: the
               retired canvas readout's follow:/loop: text (rows 1/2 —
               snapshots carry gameplay only now) and the
               packNote paragraph that used to sit above the stage (the
               note row). The canvas copy of all three died with the
               readout. DISPLAY-ONLY (the owner's overlay ruling,
               2026-11-11): the indicator carries NO controls — the
               follow row's old ✕ is gone because the camera controls
               already own release (F key, the camera popover's
               Smart/Free, clicking the followed card again — and while
               following, the camera row is deduped away with it, see
               ctrlRows). The collapsed dock hides it with the rest of
               the chrome. -->
          {#if uiHud.ctrl && ctrlRows.length && active}
            <div class="rp-ctrl-list" role="status">
              {#each ctrlRows as row (row.kind)}
                {#if row.kind === 'follow'}
                  <div class="rp-ctrl-row">
                    <span class="codicon codicon-eye" aria-hidden="true"></span>
                    <span class="rp-ctrl-text">{S.fill(S.replay.followingRow, { name: row.name })}</span>
                  </div>
                {:else}
                  <div class="rp-ctrl-row" class:rp-ctrl-warn={row.kind === 'note'}>{row.text}</div>
                {/if}
              {/each}
            </div>
          {/if}
        </div>
        {#if active && !EXP_NOCARDS}
        <TeamColumn
          teamName={rightTeamName}
          finalSide="t"
          side={rightSide}
          players={cardColumns.right}
          teamMuted={teamMuted.right}
          onToggleTeamMute={toggleRightTeamMute}
          teamVolume={uiTeamVol.right}
          onSetTeamVolume={setRightTeamVolume}
          teamHidden={teamHidden.right}
          onToggleTeamHidden={toggleRightTeamHidden}
          tint={columnTint('right')}
        />
        {/if}
      </div>

      <!-- {#if !theater && active} — theater mode hides the WHOLE
           transport line (scrubber + control cluster) the same structural
           way as the top bar above: the stage fills the column, and the
           stage's own .rp-theater-exit is the only control left. The
           collapsed dock hides it too — frame + caption only. -->
      {#if !theater && active}
      <!-- Two lines: the scrubber owns the FULL-WIDTH line (round
           markers + the game-time readout ride with it), the centered
           button/control cluster keeps the ONE .toolbar row below it. -->
      <div class="replay-transport" role="group" aria-label={S.replay.transportAria}>
        <div class="replay-scrub">
          <div class="scrubber-wrap">
            <input
              class="scrubber"
              type="range"
              min="0"
              max={Math.max(0, frames - 1)}
              value={uiFrame}
              oninput={onScrub}
              aria-label={S.replay.frameAria}
            />
            {#each markers as m, i (i)}
              <!-- data-round rides ONLY the pass-1 round-start ticks
                   (undefined omits the attribute) — the DOM twin of the
                   ruling: every tall tick is a round start. -->
              <span class="scrub-marker {m.cls}" data-round={m.round} style="left:{m.pct}%"></span>
            {/each}
            {#each loopMarkers as m, i (i)}
              <span class="scrub-marker loop" style="left:{m.pct}%"></span>
            {/each}
          </div>
          <span class="mono replay-readout" title={S.fill(S.replay.readoutTitle, { frame: uiFrame + 1, frames, tick: uiTick })}
            >{scrubTime}</span
          >
        </div>

        <div
          class="toolbar"
          role="group"
          onpointerup={(e) => {
            // A clicked toolbar button keeps focus, which would hand the
            // NEXT Space to its native activation instead of the global
            // transport hotkey (input.js defers to a focused control).
            // Release it on pointer-up so a mouse click never leaves the
            // Space key hijacked.
            const btn = e.target?.closest?.('button');
            if (btn) btn.blur();
          }}
        >
          <!-- Round transport (prev/next round): flank the play
               cluster — disabled at either end or while the playhead
               round is unknown (before the first round). -->
          <button
            class="btn"
            id="rp-round-prev"
            aria-label={S.replay.prevRoundLabel}
            title={S.replay.prevRoundLabel}
            disabled={!ready || roundNav.prev == null}
            onclick={() => onRibbonRound(roundNav.prev)}
            ><span class="codicon codicon-chevron-left" aria-hidden="true"></span></button
          >
          <button
            class="btn"
            id="rp-seek-back"
            aria-label={S.fill(S.replay.seekBackLabel, { n: LOOP_SECS })}
            title={S.fill(S.replay.seekBackLabel, { n: LOOP_SECS })}
            disabled={!ready}
            onclick={() => seekBySeconds(-1)}
            ><span class="codicon codicon-arrow-small-left" aria-hidden="true"></span></button
          >
          <button
            class="btn primary"
            aria-label={uiPlaying ? S.replay.pause : S.replay.play}
            title={uiPlaying ? S.replay.pauseSpace : S.replay.playSpace}
            disabled={!ready}
            onclick={togglePlay}><span class="codicon {uiPlaying ? 'codicon-debug-pause' : 'codicon-play'}"></span></button
          >
          <button
            class="btn"
            id="rp-seek-fwd"
            aria-label={S.fill(S.replay.seekFwdLabel, { n: LOOP_SECS })}
            title={S.fill(S.replay.seekFwdLabel, { n: LOOP_SECS })}
            disabled={!ready}
            onclick={() => seekBySeconds(1)}
            ><span class="codicon codicon-arrow-small-right" aria-hidden="true"></span></button
          >
          <button
            class="btn"
            id="rp-round-next"
            aria-label={S.replay.nextRoundLabel}
            title={S.replay.nextRoundLabel}
            disabled={!ready || roundNav.next == null}
            onclick={() => onRibbonRound(roundNav.next)}
            ><span class="codicon codicon-chevron-right" aria-hidden="true"></span></button
          >
          <!-- Speed: the transport ladder as a floating popover (the
               same pattern as the loop control below — a native
               <select> read as a foreign object among the icon
               buttons). The option button carries `value`, so the SAME
               onSpeed handler the select used runs unchanged; the
               trigger shows the current step in the select's own
               "1×" label format. -->
          <span class="rp-pop-host" id="rp-speed" bind:this={speedAnchor}>
            <button
              class="btn"
              aria-label={`Speed ${uiSpeed}×`}
              title={S.replay.speedTriggerTitle}
              aria-expanded={speedOpen}
              onclick={() => (speedOpen = !speedOpen)}>{uiSpeed}×</button
            >
            <Popover open={speedOpen} preload anchor={speedAnchor} onClose={() => (speedOpen = false)}>
              <div class="rp-pop rp-speed-pop" role="group" aria-label={S.replay.speedAria}>
                {#each SPEEDS as s (s)}
                  <button
                    class="btn small"
                    class:primary={uiSpeed === s}
                    value={s}
                    onclick={(e) => {
                      onSpeed(e);
                      speedOpen = false;
                    }}>{s}×</button
                  >
                {/each}
              </div>
            </Popover>
          </span>

          <!-- Skip freeze: auto-jump the pre-round freeze during
               playback — the loop trigger's markup minus the popover: an
               icon-only toggle in the SAME cluster slot family, armed
               state in .warn + aria-pressed. OFF by default, persisted in
               the frontend-owned `skip_freeze` pref (a view-owned kvstore
               key); the ENGINE owns the jump (freezeWindowAt over the
               rounds pushed in startEngine), so paused scrubbing/stepping
               still inspects a freeze freely. -->
          <button
            class="btn"
            id="rp-skip-freeze"
            class:on={uiSkipFreeze}
            aria-pressed={uiSkipFreeze}
            aria-label={S.replay.skipFreezeAria}
            title={S.replay.skipFreezeTitle}
            onclick={toggleSkipFreeze}
            ><span class="codicon codicon-skip" aria-hidden="true"></span></button
          >

          <!-- Loop (spec 12): the from/to TIME inputs + the toggle grouped
               in ONE popover behind a loop-like codicon (sync). Popover
               is the canonical dismissal component (Escape + outside
               click); the panel anchors ABOVE the button because the
               transport sits at the bottom of the column. The inputs are
               text and speak overall match time ("1:00"), not frames —
               onLoopTime parses them back (fmt.js parseClock). -->
          <span class="rp-loop rp-pop-host" bind:this={loopAnchor}>
            <button
              class="btn"
              class:on={uiLoopOn}
              aria-pressed={uiLoopOn}
              aria-expanded={loopOpen}
              aria-label={S.replay.loopRangeAria}
              title={uiLoopOn ? S.replay.loopRangeOnTitle : S.replay.loopRangeTitle}
              onclick={onLoopButton}
              ><span class="codicon codicon-sync" aria-hidden="true"></span></button
            >
            <Popover open={loopOpen} preload anchor={loopAnchor} onClose={() => (loopOpen = false)}>
              <div class="rp-pop rp-loop-pop loop-group" role="group" aria-label={S.replay.loopRangeAria}>
                <label class="sr-only" for="rp-loop-from">{S.replay.loopStartTime}</label>
                <input
                  class="input mono loop-input"
                  id="rp-loop-from"
                  type="text"
                  placeholder={S.replay.loopStartPlaceholder}
                  value={loopFromText}
                  onchange={(e) => onLoopTime('from', e)}
                />
                <span class="muted">–</span>
                <label class="sr-only" for="rp-loop-to">{S.replay.loopStopTime}</label>
                <input
                  class="input mono loop-input"
                  id="rp-loop-to"
                  type="text"
                  placeholder={S.replay.loopStopPlaceholder}
                  value={loopToText}
                  onchange={(e) => onLoopTime('to', e)}
                />
                <button
                  class="btn small"
                  class:on={uiLoopOn}
                  title={S.replay.toggleLoopTitle}
                  onclick={toggleLoop}>{S.replay.loopBtnLabel}</button
                >
                <!-- Quick range: the loop length (±LOOP_SECS) AROUND the playhead, clamped at
                     the stream edges (never wraps) — bounds then arm,
                     one click. It never DISABLES first (unlike a bound
                     edit): the window is the point of the click. Both
                     the label and the tooltip read the state, so they
                     always state the width the click arms. -->
                <button
                  class="btn small"
                  title={S.fill(S.replay.loop10Title, { n: LOOP_SECS })}
                  disabled={!ready}
                  onclick={loop10}>{S.fill(S.replay.loop10Label, { n: LOOP_SECS })}</button
                >
              </div>
            </Popover>
          </span>

          <span class="toolbar-sep" aria-hidden="true"></span>

          <!-- The theater cell MOVED OUT to the top bar's Close ·
               Minimize · Theater cluster (the top-left controls rework):
               this slot runs straight from the loop group's separator to
               the camera selector, and entering theater still hides the
               top bar + this transport — the stage's .rp-theater-exit
               (rendered only then) remains the way out. Session-only:
               no pref, no route write. -->

          <!-- Camera (spec 17): Smart/Free/Follow as a popover — the
               player list appears as a second (native) dropdown only
               while Follow is selected. The option button carries
               `value`, so the SAME onCamMode handler the select used
               runs unchanged (the camera mode is session state: every
               entry starts Smart). -->
          <span class="rp-pop-host" id="rp-cam" bind:this={camAnchor}>
            <button
              class="btn"
              aria-label={`Camera mode: ${camLabel}`}
              aria-expanded={camOpen}
              title={`Camera mode: ${camLabel} — ${S.replay.cameraHelpTitle}`}
              onclick={() => (camOpen = !camOpen)}
              ><span class="codicon codicon-device-camera-video" aria-hidden="true"></span></button
            >
            <Popover open={camOpen} preload anchor={camAnchor} onClose={() => (camOpen = false)}>
              <div class="rp-pop rp-cam-pop" role="group" aria-label={S.replay.cameraModeAria}>
                {#each CAM_MODES as m (m.value)}
                  <button
                    class="btn small"
                    class:primary={camMode === m.value}
                    value={m.value}
                    onclick={(e) => {
                      onCamMode(e);
                      camOpen = false;
                    }}>{m.label}</button
                  >
                {/each}
              </div>
            </Popover>
          </span>

          {#if camMode === 'follow'}
            <!-- Follow player (spec 17): the old native <select> as the
                 toolbar's popover pattern (the speed/camera/overlays
                 controls): a trigger showing the followed player in the
                 select's own option format, the player list inside the
                 panel. The option button carries `value`, so the SAME
                 onFollowPlayer handler runs unchanged; only rendered
                 while camMode is 'follow' — exactly where the select
                 sat, between the camera control and the overlays popover.
                 Preloaded like its five siblings — the trigger itself only
                 exists once camMode is 'follow', but opening the list in
                 follow mode hitched the same way the other six did. What
                 makes the preload safe HERE is the closed-state
                 short-circuit on the option gate below: the list reads
                 uiTick per frame, and a preloaded hidden copy must not, so
                 while closed the gate never calls playerConnected and the
                 panel renders its static rows behind `hidden`. -->
            <span class="rp-pop-host" id="rp-follow" bind:this={followAnchor}>
              <button
                class="btn"
                aria-expanded={followOpen}
                aria-haspopup="true"
                aria-label={S.replay.followPlayerAria}
                title={S.replay.followPlayerTitle}
                onclick={() => (followOpen = !followOpen)}>{followLabel}</button
              >
              <Popover open={followOpen} preload anchor={followAnchor} onClose={() => (followOpen = false)}>
                <div class="rp-pop rp-follow-pop" role="group" aria-label={S.replay.followPlayerAria}>
                  {#each players as p, i (i)}
                    <!-- Only players IN the match at the playhead are followable —
                         a disconnected slot has no position for the camera to
                         track (the same filter the card columns apply).
                         The gate reads uiTick (per frame), so it is
                         short-circuited while the panel is closed: a
                         preloaded hidden copy would otherwise re-render
                         every frame. Closed renders every slot behind
                         `hidden`; the OPEN path filters exactly as before. -->
                    {#if !followOpen || playerConnected(i, uiTick)}
                      <button
                        class="btn small"
                        class:primary={uiFollow === i}
                        value={i}
                        onclick={(e) => {
                          onFollowPlayer(e);
                          followOpen = false;
                        }}>{i + 1}. {p.name || `slot ${i}`}</button>
                    {/if}
                  {/each}
                </div>
              </Popover>
            </span>
          {/if}

          <!-- Overlays AND drops — ONE popover on the eye button, two headed
               groups: UI (the four per-element overlay checkboxes — score/timer,
               kill feed, chat, stage indicators — then player trails) and
               drops (the guns/utility/kits multi-select, persisted in the
               drop_layers pref, ALL OFF by default). The trigger's armed look
               (eye-closed + .warn) is a SUMMARY of the five UI rows: it arms
               only when every UI row is off (uiAllOff). Drops never count. Icon-only,
               between the camera selector and the volume. Overlay flags and
               trails persist in the frontend-owned `ui_layers` pref; the rows
               reuse .rp-drop-item. -->
          <span class="rp-pop-host" bind:this={uiAnchor}>
            <button
              class="btn"
              id="rp-ui"
              class:warn={uiAllOff}
              aria-expanded={uiOpen}
              aria-haspopup="true"
              aria-label={S.replay.uiOverlaysAria}
              title={S.replay.uiOverlaysTitle}
              onclick={() => (uiOpen = !uiOpen)}
              ><span class="codicon {uiAllOff ? 'codicon-eye-closed' : 'codicon-eye'}" aria-hidden="true"></span></button
            >
            <Popover open={uiOpen} preload anchor={uiAnchor} onClose={() => (uiOpen = false)}>
              <div class="rp-pop rp-ui-pop" role="group" aria-label={S.replay.uiOverlaysAria}>
                <div class="rp-pop-group" role="group" aria-label={S.replay.overlaysHeadUi}>
                  <div class="rp-pop-head">{S.replay.overlaysHeadUi}</div>
                  <label class="rp-drop-item" title={S.replay.overlayScoreTitle}>
                    <input type="checkbox" checked={uiHud.score} onchange={() => setUiLayer('score')} />
                    {S.replay.overlayScore}
                  </label>
                  <label class="rp-drop-item" title={S.replay.overlayFeedTitle}>
                    <input type="checkbox" checked={uiHud.feed} onchange={() => setUiLayer('feed')} />
                    {S.replay.overlayFeed}
                  </label>
                  <label class="rp-drop-item" title={S.replay.overlayChatTitle}>
                    <input type="checkbox" checked={uiHud.chat} onchange={() => setUiLayer('chat')} />
                    {S.replay.overlayChat}
                  </label>
                  <label class="rp-drop-item" title={S.replay.overlayStageTitle}>
                    <input type="checkbox" checked={uiHud.ctrl} onchange={() => setUiLayer('ctrl')} />
                    {S.replay.overlayStage}
                  </label>
                  <label class="rp-drop-item" title={S.replay.overlayTrailsTitle}>
                    <input type="checkbox" checked={uiTrails} onchange={toggleTrails} />
                    {S.replay.overlayTrails}
                  </label>
                </div>
                <div class="rp-pop-group" role="group" aria-label={S.replay.dropMarkersAria}>
                  <div class="rp-pop-head">{S.replay.dropsLabel}</div>
                  {#each DROP_LAYERS as l (l.key)}
                    <label class="rp-drop-item" title={`Show dropped ${l.label.toLowerCase()} on the map`}>
                      <input
                        type="checkbox"
                        checked={!!dropLayerOn[l.key]}
                        onchange={() => toggleDropLayer(l.key)}
                      />
                      {l.label}
                    </label>
                  {/each}
                </div>
              </div>
            </Popover>
          </span>

          <!-- Volume (the old mute-all button, repurposed): ONE popover
               with the six replay-audio faders — Voice / Guns /
               Utility / C4 / Announcer / Footsteps — anchored exactly
               like the loop
               control
               above. The trigger is NEVER disabled: voice is just one
               row of six (its row goes disabled when the match has no
               voice, while guns/utility/C4/announcer/footsteps always
               work). The
               engine
               owns the voice mute flag and mirrors it through
               onStateChange. The trigger's GLYPH follows the same
               canonical all-muted state as its warn look
               (audioAllMuted): codicon-mute while every audible bus is
               muted, codicon-unmute otherwise — the row-mute swap
               pattern of the six fader rows. Its label names the
               control (the six faders), not a state, so it stays the
               same either way. -->
          <span class="rp-pop-host rp-vol" bind:this={volAnchor}>
            <button
              class="btn"
              class:warn={audioAllMuted}
              aria-expanded={volOpen}
              aria-label={S.replay.volumeAria}
              title={S.replay.volumeTitle}
              onclick={() => (volOpen = !volOpen)}
              ><span
                class="codicon {audioAllMuted ? 'codicon-mute' : 'codicon-unmute'}"
                aria-hidden="true"></span></button
            >
            <Popover open={volOpen} preload anchor={volAnchor} onClose={() => (volOpen = false)}>
              <div class="rp-pop rp-vol-pop" role="group" aria-label={S.replay.volumeAria}>
                <SoundBucketControl
                  id="rp-vol-voice"
                  label={S.replay.volVoiceLabel}
                  value={Math.round(uiVoiceVol * 100)}
                  muted={uiVoiceMutedAll}
                  disabled={!voicePresence || !voicePresence.hasVoice}
                  rangeAria={S.replay.volVoiceAria}
                  muteAria={S.replay.muteVoice}
                  muteTitle={S.replay.muteVoice}
                  unmuteTitle={S.replay.unmuteVoice}
                  onInput={(e) => onVolInput('voice', e)}
                  onChange={() => onVolChange('voice')}
                  onToggleMute={toggleVoiceMuteAll}
                />
                <SoundBucketControl
                  id="rp-vol-guns"
                  label={S.replay.volGunsLabel}
                  value={Math.round(uiGunsVol * 100)}
                  muted={uiGunsMuted}
                  rangeAria={S.replay.volGunsAria}
                  muteAria={S.replay.muteGuns}
                  muteTitle={S.replay.muteGuns}
                  unmuteTitle={S.replay.unmuteGuns}
                  onInput={(e) => onVolInput('guns', e)}
                  onChange={() => onVolChange('guns')}
                  onToggleMute={toggleGunsMute}
                />
                <SoundBucketControl
                  id="rp-vol-utility"
                  label={S.replay.volUtilityLabel}
                  value={Math.round(uiUtilVol * 100)}
                  muted={uiUtilMuted}
                  rangeAria={S.replay.volUtilityAria}
                  muteAria={S.replay.muteUtility}
                  muteTitle={S.replay.muteUtility}
                  unmuteTitle={S.replay.unmuteUtility}
                  onInput={(e) => onVolInput('utility', e)}
                  onChange={() => onVolChange('utility')}
                  onToggleMute={toggleUtilMute}
                />
                <SoundBucketControl
                  id="rp-vol-c4"
                  label="C4"
                  value={Math.round(uiC4Vol * 100)}
                  muted={uiC4Muted}
                  rangeAria={S.replay.volC4Aria}
                  muteAria={S.replay.muteC4Aria}
                  muteTitle={S.replay.muteC4}
                  unmuteTitle={S.replay.unmuteC4}
                  onInput={(e) => onVolInput('c4', e)}
                  onChange={() => onVolChange('c4')}
                  onToggleMute={toggleC4Mute}
                />
                <SoundBucketControl
                  id="rp-vol-announcer"
                  label={S.replay.volAnnouncerLabel}
                  value={Math.round(uiAnnouncerVol * 100)}
                  muted={uiAnnouncerMuted}
                  rangeAria={S.replay.volAnnouncerAria}
                  muteAria={S.replay.muteAnnouncer}
                  muteTitle={S.replay.muteAnnouncer}
                  unmuteTitle={S.replay.unmuteAnnouncer}
                  onInput={(e) => onVolInput('announcer', e)}
                  onChange={() => onVolChange('announcer')}
                  onToggleMute={toggleAnnouncerMute}
                />
                <SoundBucketControl
                  id="rp-vol-footsteps"
                  label={S.replay.volFootstepsLabel}
                  value={Math.round(uiStepsVol * 100)}
                  muted={uiStepsMuted}
                  rangeAria={S.replay.volFootstepsAria}
                  muteAria={S.replay.muteFootsteps}
                  muteTitle={S.replay.muteFootsteps}
                  unmuteTitle={S.replay.unmuteFootsteps}
                  onInput={(e) => onVolInput('footsteps', e)}
                  onChange={() => onVolChange('footsteps')}
                  onToggleMute={toggleStepsMute}
                />
                <SoundBucketControl
                  id="rp-vol-drops"
                  label={S.replay.volDropsLabel}
                  value={Math.round(uiDropsVol * 100)}
                  muted={uiDropsMuted}
                  rangeAria={S.replay.volDropsAria}
                  muteAria={S.replay.muteDrops}
                  muteTitle={S.replay.muteDrops}
                  unmuteTitle={S.replay.unmuteDrops}
                  onInput={(e) => onVolInput('drops', e)}
                  onChange={() => onVolChange('drops')}
                  onToggleMute={toggleDropsMute}
                />
              </div>
            </Popover>
          </span>

          <span class="toolbar-sep" aria-hidden="true"></span>

          {#if uiVoiceErr}
            <span class="error rp-voice-hint" role="alert"
              >{uiVoiceErr} {S.replay.voiceErrLead} <span class="mono">{S.replay.gstPluginsGood}</span> {S.replay.voiceErrTail}</span
            >
          {:else if sfxErr}
            <!-- The sound-effect engine's own device failure (its message
                 already carries the GStreamer hint — no doubling). -->
            <span class="error rp-voice-hint" role="alert">{sfxErr}</span>
          {/if}

          {#if ready && data}
            <button
              class="btn"
              aria-label={S.replay.snapshotAria}
              title={S.replay.snapshotTitle}
              onclick={doSnapshot}
              ><span class="codicon codicon-device-camera" aria-hidden="true"></span></button
            >
            <!-- The snapshot's own status line: only a FAILED save ever
                 renders — cancel and success settle null and clear it — and
                 the ✕ next to it clears it in place. -->
            {#if snapError}
              <span class="chip bad" role="alert" title={snapError}>{snapError}</span>
              <button
                class="btn small ghost"
                aria-label={S.replay.dismissSnapshotErrorAria}
                title={S.replay.dismissLabel}
                onclick={() => (snapError = '')}
                ><span class="codicon codicon-close" aria-hidden="true"></span></button
              >
            {/if}
          {/if}

          <!-- Export video (beside the snapshot cell): opens the settings popup
               (ExportVideoDialog). The popup never renders here; the export driver takes the settings
               on Start (onExportStart). Export settings are not read from
               the live view. -->
          <button
            class="btn"
            id="rp-export"
            aria-label={S.exportVideo.buttonAria}
            title={S.exportVideo.buttonTitle}
            onclick={openExport}
            ><span class="codicon codicon-file-media" aria-hidden="true"></span></button
          >

          <span class="toolbar-sep" aria-hidden="true"></span>

          <!-- Keyboard hints — the toolbar's LAST cell (rightmost): one
               codicon, no label, the shortcuts ride the title, ONE PER
               LINE (KBD_HINTS joined with '\n'). Outside the ready/data
               gate so it always shows. -->
          <span class="muted" title={KBD_HINTS.join('\n')}><span class="codicon codicon-keyboard" aria-hidden="true"></span></span>
        </div>
      </div>
      {/if}
    {/if}
    <!-- Mini-player dock bar (keep-alive, collapsed only): the frozen
         frame's compact caption — playhead time (the SAME scrubTime the
         scrubber line shows), the REAL play/pause control, and the
         expand hint. The whole .rp-keepalive panel (App) is the click
         and Enter/Space target — EXCEPT this button: onMiniToggle /
         onMiniToggleKey stop propagation on BOTH events, so clicking it
         (or Enter/Space on the focused button) toggles playback and
         NEVER expands the panel. The glyphs mirror the transport's play
         button exactly (codicon-play paused / codicon-debug-pause
         playing), driven by the live uiPlaying engine mirror; the
         toggle owns wasPlaying while collapsed (dock pause → expand
         stays paused, dock play → expand keeps playing). Dock-play
         never touches the canvas overlays — the world-only dock rule
         (setOverlaysVisible) stays until expand. -->
    {#if !active}
      <!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
      <div
        class="rp-mini-bar"
        role="group"
        aria-label={S.replay.transportAria}
        onclick={stopDockEvent}
        onkeydown={stopDockEvent}
      >
        <button
          class="btn primary rp-mini-toggle"
          aria-label={uiPlaying ? S.replay.pause : S.replay.play}
          title={uiPlaying ? S.replay.pause : S.replay.play}
          onclick={onMiniToggle}
          onkeydown={onMiniToggleKey}
          ><span
            class="codicon {uiPlaying ? 'codicon-debug-pause' : 'codicon-play'}"
            aria-hidden="true"
          ></span></button
        >
        <span class="mono rp-mini-time" title={S.replay.playheadTitle}>{scrubTime}</span>
        <!-- The mini scrubber: the main scrubber's own handler (onScrub)
             seeks — no tick marks, no second seek path. -->
        <input
          class="scrubber rp-mini-scrub"
          type="range"
          min="0"
          max={Math.max(0, frames - 1)}
          value={uiFrame}
          oninput={onScrub}
          aria-label={S.replay.frameAria}
        />
        <button
          class="btn rp-mini-size"
          aria-label={S.replay.miniSmaller}
          title={S.replay.miniSmaller}
          disabled={miniStep <= 0}
          onclick={() => onMiniResize?.(-1)}><span class="codicon codicon-remove" aria-hidden="true"></span></button
        >
        <button
          class="btn rp-mini-size"
          aria-label={S.replay.miniLarger}
          title={S.replay.miniLarger}
          disabled={miniStep >= MINI_STEPS}
          onclick={() => onMiniResize?.(1)}><span class="codicon codicon-add" aria-hidden="true"></span></button
        >
      </div>
    {/if}
  </div>
  {#if railVisible && eventsOpen && !theater && active}
  <aside class="replay-side" aria-label={S.replay.eventFeedAria}>
    <button
      class="side-toggle"
      aria-expanded="true"
      aria-label={S.fill(S.replay.eventsCountAria, { n: feedCountLabel })}
      title={S.fill(S.replay.eventsCountAria, { n: feedCountLabel })}
      onclick={() => (eventsOpen = false)}
    >
      <h2>{S.replay.eventsHeading}</h2>
      <span class="spacer"></span>
      <span class="muted num">{feedCountLabel}</span>
      <!-- Hiding the panel points right — matching the collapsed
           stage handle's left-pointing chevron (click to expand). -->
      <span class="muted"><span class="codicon codicon-chevron-right"></span></span>
    </button>
      <!-- The middle of the panel scrolls as a unit (controls →
           filter panel → list); the detail pane pins below it, so a
           long feed can never clip the selected event. -->
      <div class="lm-scroll">
      <!-- Controls row: ONE Filters toggle governs every filter
           surface below it — the category dropdown, name picker, scope
           bar and presets/Reset all show/hide TOGETHER (filtersOpen);
           export is not a filter and stays in this row. -->
      <div class="lm-toolbar" role="group" aria-label={S.replay.feedControlsAria}>
        <button
          class="btn small"
          class:primary={filtersOpen}
          aria-expanded={filtersOpen}
          onclick={() => (filtersOpen = !filtersOpen)}
          title={S.replay.filtersToggleTitle}
        >
          <span class="codicon codicon-filter" aria-hidden="true"></span> {S.replay.filtersLabel}
          <span class="muted lm-filter-count">{filter.cats.length}</span>
        </button>
        <span class="spacer"></span>
        <details class="lm-export" bind:this={exportEl}>
          <summary
            class="btn small"
            aria-label={S.replay.exportFeedAria}
            title={S.replay.exportFeedTitle}
            ><span class="codicon codicon-export" aria-hidden="true"></span></summary
          >
          <div class="lm-export-menu" role="menu">
            <button
              type="button"
              role="menuitem"
              class="lm-export-item"
              disabled={!feedRows.length}
              onclick={exportCSV}>{S.replay.exportCsvLabel}</button
            >
            <button
              type="button"
              role="menuitem"
              class="lm-export-item"
              disabled={!feedRows.length}
              onclick={exportJSON}>{S.replay.exportJsonLabel}</button
            >
          </div>
        </details>
      </div>

      {#if filtersOpen}
        <!-- The whole filter surface: the category multi-select →
             game-events name picker → scope bar → saved presets + Reset. -->
        <div class="lm-filter-panel">
          <!-- Categories: ONE dropdown whose panel is a checkbox list
               (multi-select) instead of a wall of pills. The sparse
               default (round starts) is what a fresh URL carries;
               everything else is opt-in. -->
          <span class="lm-cats" bind:this={catsAnchor}>
            <button
              class="btn small"
              aria-expanded={catsOpen}
              aria-haspopup="true"
              title={S.replay.categoriesTitle}
              onclick={() => (catsOpen = !catsOpen)}
            >
              {S.replay.categoriesLabel}
              <span class="muted lm-filter-count">{filter.cats.length}</span>
              <span class="codicon codicon-chevron-down" aria-hidden="true"></span>
            </button>
            <Popover open={catsOpen} preload anchor={catsAnchor} onClose={() => (catsOpen = false)}>
              <div class="lm-cat-menu" role="group" aria-label={S.replay.eventCategoriesAria}>
                {#each CATEGORIES as c (c.id)}
                  <label
                    class="lm-cat-item"
                    title={c.default ? `${c.label} (on by default)` : `Show ${c.label.toLowerCase()} in the feed`}
                  >
                    <input
                      type="checkbox"
                      checked={filter.cats.includes(c.id)}
                      onchange={() => toggleCat(c.id)}
                    />
                    {c.label}
                  </label>
                {/each}
              </div>
            </Popover>
          </span>


          <FilterBar
            {id}
            filter={filter}
            onchange={onBarFilter}
            showReset={false}
            onerror={(e) => (filterError = errText(e))}
          />
          {#if filterError}
            <p class="error" role="alert">
              {filterError}
              <button
                class="btn small ghost"
                aria-label={S.replay.dismissLabel}
                title={S.replay.dismissLabel}
                onclick={() => (filterError = '')}
                ><span class="codicon codicon-close" aria-hidden="true"></span></button
              >
            </p>
          {/if}

          <!-- Saved-preset row — TWO lines by construction (the owner's
               screenshot: "Saved fi" truncated on a 90px floor with Reset
               orphaned on its own line): the select owns the first line
               (flex-basis 100% → "Saved filters…" always reads in full)
               and the four actions ride ONE flex item on the next, so
               Apply/Save/×/Reset can never split across lines and Reset
               is never orphaned alone. -->
          <div class="lm-toolbar" role="group" aria-label={S.replay.savedPresetsAria}>
            <select class="input lm-saved" aria-label={S.replay.savedFiltersAria} value={savedSel} onchange={(e) => (savedSel = e.currentTarget.value)}>
              <option value="">{S.replay.savedFiltersOption}</option>
              {#each saved as s (s.id)}
                <option value={String(s.id)}>{s.name}</option>
              {/each}
            </select>
            <div class="lm-saved-actions">
              <button class="btn small" disabled={!savedSel} onclick={applySaved}>{S.replay.applyBtn}</button>
              <button class="btn small" onclick={saveCurrent} title={S.replay.saveFilterTitle}>{S.replay.saveBtn}</button>
              <button class="btn small" disabled={!savedSel} title={S.replay.deleteFilterTitle} onclick={removeSaved}><span class="codicon codicon-close"></span></button>
              <button class="btn small" onclick={resetFilters} title={S.replay.resetFiltersTitle}>{S.replay.resetBtn}</button>
            </div>
          </div>
        </div>
      {/if}
      {#if savedError}
        <p class="error" role="alert">{savedError}</p>
      {/if}
      {#if feedError}
        <!-- The feed's error line — load failures AND (since the export
             audit) a failed CSV/JSON export, which names itself in the
             message. Clearable in place: the ✕ (Match's warnings-panel
             dismiss pattern) and the next filter change both clear it. -->
        <p class="error" role="alert">
          {feedError}
          <button
            class="btn small ghost"
            aria-label={S.replay.dismissLabel}
            title={S.replay.dismissLabel}
            onclick={() => (feedError = '')}
            ><span class="codicon codicon-close" aria-hidden="true"></span></button
          >
        </p>
      {/if}

      {#if !selected}
      <ul class="landmark-list" aria-label={S.replay.eventsListAria}>
        {#each listRows as row (row.key)}
          <LandmarkRow
            {row}
            {nav}
            resolveSteam={resolveWho}
            roundByNumber={rbn}
            tickRate={meta?.tickRate}
            {players}
            {roundSides}
            selected={selected?.key === row.key}
            onselect={select}
            onseek={(r) => armLoopAroundSeek(r.tick)}
          />
        {:else}
          <li class="muted lm-empty" role="status">
            {#if filter.cats.length === 0}
              {S.replay.noCategoriesEnabled}
            {:else if feedLoading}
              <span class="lm-pending muted" aria-busy="true">…</span>
            {:else}
              {S.replay.noEventsMatch}
            {/if}
          </li>
        {/each}
      </ul>
      {#if hasMore}
        <button class="btn small lm-more" onclick={loadMore} disabled={feedLoading}>
          {feedLoading ? 'Loading…' : 'Load more…'}
        </button>
      {/if}
      {/if}
      {#if selected}
        <div class="lm-detail" aria-label={S.replay.selectedEventAria}>
          <div class="lm-detail-head">
            <span class="chip kind">{categoryById(selected.category)?.label || selected.category}</span>
            {#if selected.source === 'event'}
              <span class="mono">#{selected.seq}</span>
            {/if}
            <span class="mono muted">{S.fill(S.replay.tickLabel, { tick: selected.tick })}</span>
            <span class="chip round-chip">{selected.round >= 1 ? `R${selected.round}` : roundIndexLabel(rbn.get(selected.round) ?? selected.round)}</span>
            <div class="spacer"></div>
            {#if voicePresence && voicePresence.hasVoice}
              <button
                class="btn small"
                title={S.replay.hearVoiceTitle}
                onclick={() => hearTick(selected.tick)}>{S.replay.hearBtn} <span class="codicon codicon-play"></span></button
              >
            {/if}
            <button class="btn small ghost" aria-label={S.replay.closeDetailAria} title={S.replay.closeDetailTitle} onclick={closeDetail}><span class="codicon codicon-close"></span></button>
          </div>
          {#if detailError}
            <p class="error" role="alert">{detailError}</p>
          {/if}
          {#if selected.source === 'event'}
            <dl class="facts lm-facts">
              <div>
                <dt>{S.replay.factAttacker}</dt>
                <dd><ProfileLink steam={selected.attacker} name={selected.attackerName || '—'} {nav} title={S.fill(S.replay.openProfile, { name: selected.attackerName })} /></dd>
              </div>
              <div>
                <dt>{S.replay.factVictim}</dt>
                <dd><ProfileLink steam={selected.victim} name={selected.victimName || '—'} {nav} title={S.fill(S.replay.openProfile, { name: selected.victimName })} /></dd>
              </div>
              <div>
                <dt>{S.replay.factAssister}</dt>
                <dd>
                  <ProfileLink
                    steam={selected.assister}
                    name={selected.assisterName || '—'}
                    {nav}
                    title={S.fill(S.replay.openProfile, { name: selected.assisterName })}
                  />
                </dd>
              </div>
              <div>
                <dt>{S.replay.factWeapon}</dt>
                <dd class="mono">{selected.weapon || '—'}</dd>
              </div>
              <div>
                <dt>{S.replay.factDamage}</dt>
                <dd class="num">{selected.dmg}</dd>
              </div>
              <div>
                <dt>{S.replay.factDistance}</dt>
                <dd class="num">{selected.distance ? Math.round(selected.distance) : '—'}</dd>
              </div>
              <div>
                <dt>{S.replay.factHitgroup}</dt>
                <dd>{selected.hitgroup || '—'}</dd>
              </div>
              <div>
                <dt>{S.replay.factSite}</dt>
                <dd>{selected.site || '—'}</dd>
              </div>
              <div class="fact-wide">
                <dt>{S.replay.factFlags}</dt>
                <dd><EventFlags event={selected} none /></dd>
              </div>
            </dl>
            {#if detail}
              <details class="json-block" open>
                <summary>{S.replay.detailJsonSummary}</summary>
                <pre class="mono">{prettyJson(detail.detailJson)}</pre>
              </details>
              <details class="json-block">
                <summary>{S.replay.rawJsonSummary}</summary>
                <pre class="mono">{prettyJson(detail.rawJson)}</pre>
              </details>
              <button class="btn small" onclick={copyDetail}>{copied ? S.replay.copied : S.replay.copyPayloads}</button>
            {:else if !detailError}
              <p class="payload-pending muted" aria-busy="true">…</p>
            {/if}
          {:else if selected.source === 'chat'}
            <dl class="facts lm-facts">
              <div>
                <dt>{S.replay.factTime}</dt>
                <dd title={S.fill(S.replay.tickLabel, { tick: selected.tick })}>{chatClock(selected, rbn, meta?.tickRate)}</dd>
              </div>
              <div>
                <dt>{S.replay.factFrom}</dt>
                <dd><ProfileLink steam={selected.steamId} name={selected.who || '—'} {nav} title={S.fill(S.replay.openProfile, { name: selected.who })} /></dd>
              </div>
              <div>
                <dt>{S.replay.factKind}</dt>
                <dd
                  >{selected.kind || 'chat'}{selectedChatChannel ? ` · ${selectedChatChannel}` : ''}{selected.decrypted
                    ? S.replay.decryptedSuffix
                    : ''}</dd
                >
              </div>
            </dl>
            <p class="lm-chat-text">{selected.text}</p>
          {:else}
            <dl class="facts lm-facts">
              <div>
                <dt>{S.replay.factEvent}</dt>
                <dd class="mono">{selected.name}</dd>
              </div>
              <div>
                <dt>{S.replay.factTick}</dt>
                <dd class="num mono">{selected.tick}</dd>
              </div>
              <div>
                <dt>{S.replay.factRound}</dt>
                <dd class="num">{roundIndexLabel(rbn.get(selected.round) ?? selected.round)}</dd>
              </div>
              {#if selected.who}
                <div>
                  <dt>{S.replay.factPlayer}</dt>
                  <dd>
                    <!-- Generic rows carry only a display name — resolve
                         it through the replay meta's player list on an
                         EXACT match only; unresolvable stays plain text. -->
                    <ProfileLink
                      steam={resolveWho(selected.who)}
                      name={selected.who}
                      {nav}
                      title={S.fill(S.replay.openProfile, { name: selected.who })}
                    />
                  </dd>
                </div>
              {/if}
              {#if selected.label}
                <div class="fact-wide">
                  <dt>{S.replay.factDetail}</dt>
                  <dd>{selected.label}</dd>
                </div>
              {/if}
            </dl>
            <div class="lm-payload">
              <div class="row-between">
                <span class="spacer"></span>
                <input
                  class="input"
                  placeholder={S.replay.filterKeysPlaceholder}
                  bind:value={payloadQuery}
                  aria-label={S.replay.filterPayloadKeysAria}
                />
                <button
                  class="btn small ghost"
                  aria-pressed={payloadRaw}
                  title={S.replay.toggleRawJsonTitle}
                  onclick={() => (payloadRaw = !payloadRaw)}>{payloadRaw ? 'tree' : 'raw'}</button
                >
              </div>
              {#if payloadRaw}
                <pre class="mono">{selected.payloadJson}</pre>
              {:else}
                <PayloadTree json={selected.payloadJson} query={payloadQuery.trim()} />
              {/if}
              <button class="btn small" onclick={copyPayload}>{copied ? S.replay.copied : S.replay.copyLabel}</button>
            </div>
          {/if}
          <div class="lm-detail-actions">
            <button class="btn small primary" onclick={() => armLoopAroundSeek(selected.tick)}>
              <span class="codicon codicon-play"></span> {S.replay.seekToEvent}
            </button>
          </div>
        </div>
      {/if}
      </div>
      <!-- /lm-scroll -->
  </aside>
  {/if}
</div>

<ConfirmDialog bind:this={confirmDlg} />
<ExportVideoDialog
  open={exportOpen}
  mapName={matchMap}
  {rounds}
  roster={exportRoster}
  teamNames={{ ct: leftTeamName, t: rightTeamName }}
  onStart={onExportStart}
  onClose={() => (exportOpen = false)}
  remembered={exportRemembered}
  onRemember={(choice) => setPref(REPLAY_PREF.exportSettings, JSON.stringify(choice)).catch(() => {})}
/>
