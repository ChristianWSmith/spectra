package main

import (
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ChristianWSmith/spectra/internal/mappack"
)

// eventAssetRun is the run-state event: the whole snapshot (assetRunSnapshot)
// after a change. It rides next to spectra:asset-progress, which keeps its
// per-family payloads for the other emitters.
const eventAssetRun = "spectra:asset-run"

// assetRunMinInterval throttles the progress-only snapshots. State changes
// (a row starting, finishing or failing, the run's close) are never throttled.
const assetRunMinInterval = 100 * time.Millisecond

// Run kinds: what the run is for, carried in every snapshot (assetRunSnapshot.Kind). The frontend decides
// from it what a run shows: a read or a render opens the CS2 data screen, an export or an import from the
// Settings card stays on the card.
const (
	assetKindRead   = "read"
	assetKindRender = "render"
	assetKindImport = "import"
	assetKindExport = "export"
)

// Row kinds and states of one CS2 extraction run (assetRunItem).
const (
	runKindMap     = "map"
	runKindIcons   = "icons"
	runKindSounds  = "sounds"
	runKindWeapons = "weapons"
	runKindPromote = "promote"

	runQueued  = "queued"
	runRunning = "running"
	runDone    = "done"
	runFailed  = "failed"
	runSkipped = "skipped" // still queued when the run ended: it never started
)

// assetRunStepWeight is the share of the whole run that each non-map step
// takes, in the same relative units as mappack's map part weights (one fresh
// seven-map run measured icons 0.3 s, sounds 3.3 s, weapons 0.3 s, promote
// instant; rounded so each step stays visible). The map jobs take the weight
// of their part stream (WithPartProgress), so the overall fraction is one
// weighted sum over every step.
var assetRunStepWeight = map[string]float64{
	runKindIcons:   1,
	runKindSounds:  4,
	runKindWeapons: 1,
	runKindPromote: 1,
}

// Row kinds of an import or export run (assetKindImport, assetKindExport). Every phase walks all the bytes of
// the archive, so every row's total is the archive's data bytes (transferStart) and its done is the bytes its
// phase has walked. An import's install row is runKindPromote; an export has a hash pass and a write pass.
const (
	runKindVerify = "verify"
	runKindUnpack = "unpack"
	runKindHash   = "hash"
	runKindWrite  = "write"
)

// assetRunItem is one row of a run: a map job, or the icon, sound, weapon or
// install step. Name is the map name (maps only). Step is the current step:
// a mappack.MapStep* name for maps, the family name otherwise. Fraction is the
// row's own progress 0..1; Done and Total are the drawing blocks of the section
// in progress (maps) or the step's own item count. Note holds a map's
// non-failing findings (its tile note); Error is a failure.
type assetRunItem struct {
	ID       string  `json:"id"`
	Kind     string  `json:"kind"`
	Name     string  `json:"name,omitempty"`
	State    string  `json:"state"`
	Step     string  `json:"step,omitempty"`
	Fraction float64 `json:"fraction"`
	Done     int     `json:"done"`
	Total    int     `json:"total"`
	Note     string  `json:"note,omitempty"`
	Error    string  `json:"error,omitempty"`

	// Map bookkeeping (not serialized): the parts the job runs, the part in
	// progress and its fraction, and the weight of the finished parts.
	parts     []string
	tileUpp   float64 // the tiles' detail (game units per px) the part weights are read at; 0 = the default
	curPart   string
	curFrac   float64
	completed float64

	// startOrder and endOrder are the run's counter at the row's first start and at its end
	// (0 = not yet). They order the list (rowBefore); they are not serialized.
	startOrder int64
	endOrder   int64
}

// markStarted records the order a row first started in. Only the first start counts.
func (r *assetRun) markStarted(it *assetRunItem) {
	if it.startOrder == 0 {
		r.orderN++
		it.startOrder = r.orderN
	}
}

// markEnded records the order a row ended in (done or failed). Only the first end counts.
func (r *assetRun) markEnded(it *assetRunItem) {
	if it.endOrder == 0 {
		r.orderN++
		it.endOrder = r.orderN
	}
}

// assetWaitImports is the wait the run names while the import jobs that were
// already running finish before the read starts.
const assetWaitImports = "imports"

// assetRunSnapshot is the whole run at one moment: the overall fraction
// (weighted over every step, never falling) and the rows, in the order the
// view shows them: failed first, then done, running, queued, skipped (see rowBefore).
// Waiting names the wait in progress ("imports": the running imports must
// finish first); WorkStarted is the wall clock in ms when the read's own work
// began (0 while it waits), so the time left never counts the wait.
//
// Run and Seq order the snapshots of one process: Run is the run's id (it
// increases with every run), Seq counts the run's state changes (it increases
// with every change, emitted or not). Events may reach the frontend out of
// order, so the frontend keeps only the newest by (run, seq).
type assetRunSnapshot struct {
	Run         int64          `json:"run"`
	Kind        string         `json:"kind"`
	Seq         int64          `json:"seq"`
	Active      bool           `json:"active"`
	Fraction    float64        `json:"fraction"`
	Waiting     string         `json:"waiting,omitempty"`
	WorkStarted int64          `json:"workStarted,omitempty"`
	Items       []assetRunItem `json:"items"`
}

// assetRun is the live state of one extraction run, fed by the family
// progress callback and the map events (mappack.WithMapEvents). It emits a
// snapshot on every change through emit. One mutex guards every field, so
// the concurrent map jobs can report at once.
type assetRun struct {
	mu       sync.Mutex
	emit     func(assetRunSnapshot) // nil = no emitter (package tests, the CLI)
	items    []*assetRunItem
	byID     map[string]*assetRunItem
	fam      map[string]float64 // family -> its own fraction, monotone
	mapTotal float64            // the map part stream's weighted total
	overall  float64            // the overall fraction last computed, monotone
	active   bool
	lastEmit time.Time
	// orderN counts the row starts and ends of the run (markStarted, markEnded): the order rows
	// started and finished in, a counter and never the clock.
	orderN int64
	// stateChanged is set by any row's state or step change since the last
	// emit: that emit is never throttled.
	stateChanged bool
	// waiting is the wait in progress ("" = none); workStarted is when the
	// read's own work began (zero while it waits).
	waiting     string
	workStarted time.Time
	// id is the run's id (assetRunIDs) and seq its change counter (see assetRunSnapshot).
	id  int64
	seq int64
	// mapsOnly is a run of the map redraw (RedrawMaps): it has no step rows
	// and no step weight, only the map rows and the map weight.
	mapsOnly bool
	// kind is the run's kind (assetKindRead, assetKindRender, assetKindImport, assetKindExport).
	kind string
}

// attach sets the emitter of a run made by beginRun and emits its first
// snapshot. The run is not yet visible to any step, so nothing races it.
func (r *assetRun) attach(emit func(assetRunSnapshot)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.emit = emit
	r.notifyLocked(true)
}

// beginWait names the wait the run is in (see assetWaitImports) and emits it.
func (r *assetRun) beginWait(what string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.waiting = what
	r.notifyLocked(true)
}

// endWait ends the wait and starts the read's own clock. Calling it again
// keeps the first start.
func (r *assetRun) endWait() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.waiting = ""
	if r.workStarted.IsZero() {
		r.workStarted = time.Now()
	}
	r.notifyLocked(true)
}

// assetRunIDs numbers the runs of this process: each new run takes the next id.
var assetRunIDs atomic.Int64

func newAssetRunKind(emit func(assetRunSnapshot), mapsOnly bool) *assetRun {
	r := &assetRun{emit: emit, byID: map[string]*assetRunItem{}, fam: map[string]float64{}, active: true, mapsOnly: mapsOnly, kind: assetKindRead}
	if mapsOnly {
		r.kind = assetKindRender
	}
	r.id = assetRunIDs.Add(1)
	if !mapsOnly {
		for _, k := range []string{runKindIcons, runKindSounds, runKindWeapons, runKindPromote} {
			r.add(&assetRunItem{ID: k, Kind: k, State: runQueued})
		}
	}
	r.mu.Lock()
	r.notifyLocked(true)
	r.mu.Unlock()
	return r
}

func (r *assetRun) add(it *assetRunItem) {
	r.items = append(r.items, it)
	r.byID[it.ID] = it
}

// family feeds one spectra:asset-progress payload. The map part stream sets
// the map weight and fraction; icons, sounds and weapons set their own
// fraction; the promote announcement starts the install row and its closing
// payload (done == total > 0) finishes it.
func (r *assetRun) family(family, stage string, done, total int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	switch family {
	case assetFamilyMapPacks:
		if stage == assetStagePart && total > 0 {
			r.mapTotal = float64(total)
			r.setFam(family, float64(done)/float64(total))
		}
	case assetFamilyIcons, assetFamilySounds, assetFamilyWeapons:
		r.setRunning(family, family)
		if total > 0 {
			r.setFam(family, float64(done)/float64(total))
			if it := r.byID[family]; it != nil {
				it.Done, it.Total = done, total
				it.Fraction = float64(done) / float64(total)
			}
		}
	case assetFamilyPromote:
		r.setRunning(runKindPromote, assetFamilyPromote)
		if total > 0 && done < total {
			// The install's own stages (commitStagedRun): the row and the install's share move with them.
			r.setFam(assetFamilyPromote, float64(done)/float64(total))
			if it := r.byID[runKindPromote]; it != nil {
				it.Done, it.Total = done, total
				it.Fraction = float64(done) / float64(total)
			}
		}
		if total > 0 && done >= total {
			// The promote runs only after every step succeeded, so its close
			// means the whole read is done.
			for fam := range assetRunStepWeight {
				r.setFam(fam, 1)
			}
			r.setFam(assetFamilyMapPacks, 1)
			r.setFam(assetFamilyPromote, 1)
			r.finishRow(runKindPromote, "")
		}
	default:
		return
	}
	r.notifyLocked(false)
}

// settle closes the run's install and step rows from the run's report, once
// the run has returned: a step with errors fails its row, a step that ran
// clean is done (its progress payloads only ever set the running state), and
// a failed promote or database update fails the install row. The map rows
// are settled by their own finished events.
func (r *assetRun) settle(steps map[string]extractStep, promoteErr string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	// The backstop for a step that never reported its end (stepEnded): the rows in run order, and a row
	// that has already ended keeps its state (finishRow).
	for _, name := range cs2ExtractOrder {
		id, ok := stepRowID(name)
		if !ok {
			continue
		}
		st, ran := steps[name]
		if !ran || st.Skipped {
			continue
		}
		r.endStepRowLocked(id, st)
	}
	if promoteErr != "" {
		r.finishRow(runKindPromote, promoteErr)
	}
	r.notifyLocked(true)
}

func (r *assetRun) setFam(family string, f float64) {
	if f > r.fam[family] {
		r.fam[family] = f
	}
}

// setRunning moves a queued row into running at step. A row that has ended
// keeps its state.
func (r *assetRun) setRunning(id, step string) {
	it := r.byID[id]
	if it == nil || it.State == runDone || it.State == runFailed {
		return
	}
	if it.State != runRunning || it.Step != step {
		r.stateChanged = true
	}
	it.State, it.Step = runRunning, step
	r.markStarted(it)
}

// stepRowID is the row of an icons, sounds or weapons step.
func stepRowID(step string) (string, bool) {
	switch step {
	case stepNameIcons:
		return runKindIcons, true
	case stepNameSounds:
		return runKindSounds, true
	case stepNameWeapons:
		return runKindWeapons, true
	}
	return "", false
}

// stepEnded ends a step's row as the step returns (runCS2ExtractionEnding). A skipped step has no row
// state to end here, and a row that has ended already is left as it is.
func (r *assetRun) stepEnded(st extractStep) {
	r.mu.Lock()
	defer r.mu.Unlock()
	id, ok := stepRowID(st.Name)
	if !ok || st.Skipped {
		return
	}
	r.endStepRowLocked(id, st)
	r.notifyLocked(true)
}

// endStepRowLocked ends the row of a step with its error, if any. Caller holds mu.
func (r *assetRun) endStepRowLocked(id string, st extractStep) {
	if len(st.Errors) > 0 {
		r.finishRow(id, st.Errors[0])
		return
	}
	r.finishRow(id, "")
}

// finishRow ends a row: failed when errMsg is set, else done. A row that has ended keeps its state.
func (r *assetRun) finishRow(id, errMsg string) {
	it := r.byID[id]
	if it == nil || it.State == runDone || it.State == runFailed {
		return
	}
	r.stateChanged = true
	if errMsg != "" {
		it.State, it.Error = runFailed, errMsg
	} else {
		it.State, it.Fraction = runDone, 1
	}
	r.markEnded(it)
}

// mapEvent feeds one mappack.MapEvent (the WithMapEvents callback). mappack
// serializes the calls.
func (r *assetRun) mapEvent(ev mappack.MapEvent) {
	r.mu.Lock()
	defer r.mu.Unlock()
	id := "map:" + ev.Map
	switch ev.Kind {
	case mappack.MapEventQueued:
		if r.byID[id] == nil {
			r.add(&assetRunItem{ID: id, Kind: runKindMap, Name: ev.Map, State: runQueued, parts: ev.Parts, tileUpp: ev.TileUpp})
			r.stateChanged = true
		}
	case mappack.MapEventStep:
		it := r.byID[id]
		if it == nil || it.State == runDone || it.State == runFailed {
			break
		}
		if it.State != runRunning || it.Step != ev.Step {
			r.stateChanged = true
		}
		it.State, it.Step = runRunning, ev.Step
		r.markStarted(it)
		if part := mappack.MapPartOf(ev.Step); part != it.curPart {
			if it.curPart != "" {
				it.completed += float64(mappack.MapPartWeightAt(it.curPart, it.tileUpp))
			}
			it.curPart, it.curFrac = part, 0
		}
		if f := mapPartFraction(ev.Step, ev.Fraction, it.tileUpp); f > it.curFrac {
			it.curFrac = f
		}
		if ev.Total > 0 {
			it.Done, it.Total = ev.Done, ev.Total
		}
		it.Fraction = it.mapFraction()
	case mappack.MapEventFinished:
		it := r.byID[id]
		if it == nil {
			break
		}
		it.Note = ev.Note
		r.stateChanged = true
		if ev.Err != "" {
			it.State, it.Error = runFailed, ev.Err
		} else {
			it.State, it.Fraction = runDone, 1
		}
		r.markEnded(it)
	}
	r.notifyLocked(false)
}

// mapPartFraction is the fraction of a map part a step reports: the tile
// plan is the planning share of the tiles part at upp (mappack.TileWeights),
// the drawing the rest.
func mapPartFraction(step string, frac, upp float64) float64 {
	plan, draw := mappack.TileWeights(upp)
	share := float64(plan) / float64(plan+draw)
	switch step {
	case mappack.MapStepPlanning:
		return share * frac
	case mappack.MapStepDrawing:
		return share + (1-share)*frac
	}
	return 0
}

// mapFraction is the row's weighted fraction over its own parts. It never
// falls: a part's share only adds.
func (it *assetRunItem) mapFraction() float64 {
	var total float64
	for _, p := range it.parts {
		total += float64(mappack.MapPartWeightAt(p, it.tileUpp))
	}
	if total <= 0 {
		return it.Fraction
	}
	f := (it.completed + float64(mappack.MapPartWeightAt(it.curPart, it.tileUpp))*it.curFrac) / total
	if f > 1 {
		f = 1
	}
	if f < it.Fraction {
		return it.Fraction
	}
	return f
}

// transferRows adds the rows of an import or export run. They stay queued until their phase reports.
func (r *assetRun) transferRows(ids ...string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, id := range ids {
		r.add(&assetRunItem{ID: id, Kind: id, State: runQueued})
	}
	r.notifyLocked(true)
}

// transferStart sets every row's total to the archive's data bytes, once they are known and before the first
// phase reports.
func (r *assetRun) transferStart(total int64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, it := range r.items {
		it.Total = int(total)
	}
	r.notifyLocked(true)
}

// phase reports one byte-counted phase of a transfer run: the row runs, and done of total bytes have been
// walked. The row's done never falls.
func (r *assetRun) phase(id string, done, total int64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	it := r.byID[id]
	if it == nil || it.State == runDone || it.State == runFailed {
		return
	}
	r.setRunning(id, id)
	if int(done) > it.Done {
		it.Done = int(done)
	}
	it.Total = int(total)
	if total > 0 {
		if f := float64(done) / float64(total); f > it.Fraction {
			it.Fraction = f
		}
		// A verify, unpack or checksum phase that reached its total is done. The install row is not: its last
		// report comes before the database step, which closePhases judges.
		if done >= total && id != runKindPromote {
			r.finishRow(id, "")
		}
	}
	r.notifyLocked(false)
}

// closePhases ends the rows still running once the run's work has returned: with errMsg the running phase
// fails with it, else every running phase is done (its done is its total). A failure between two phases (no
// row running) fails the next queued row, the phase the run stopped before. Rows that never started are
// skipped by finish.
func (r *assetRun) closePhases(errMsg string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var running []string
	for _, it := range r.items {
		if it.State == runRunning {
			running = append(running, it.ID)
		}
	}
	for _, id := range running {
		it := r.byID[id]
		if errMsg == "" {
			it.Done = it.Total
		}
		r.finishRow(id, errMsg)
	}
	if errMsg != "" && len(running) == 0 {
		for _, it := range r.items {
			if it.State == runQueued {
				r.finishRow(it.ID, errMsg)
				break
			}
		}
	}
	r.notifyLocked(true)
}

// transferLocked is the overall fraction of a transfer run: the bytes its rows have walked over the bytes they
// walk in all, monotone. Caller holds mu.
func (r *assetRun) transferLocked() float64 {
	var done, total int
	for _, it := range r.items {
		done += it.Done
		total += it.Total
	}
	if total <= 0 {
		return r.overall
	}
	f := float64(done) / float64(total)
	if f > 1 {
		f = 1
	}
	if f < r.overall {
		return r.overall
	}
	return f
}

// overallLocked is the run's weighted fraction over every step, monotone.
// Caller holds mu.
func (r *assetRun) overallLocked() float64 {
	if r.kind == assetKindImport || r.kind == assetKindExport {
		return r.transferLocked()
	}
	sum, total := r.fam[assetFamilyMapPacks]*r.mapTotal, r.mapTotal
	if !r.mapsOnly {
		for fam, w := range assetRunStepWeight {
			total += w
			sum += r.fam[fam] * w
		}
	}
	if total <= 0 {
		return r.overall
	}
	f := sum / total
	if f > 1 {
		f = 1
	}
	// While the install still runs, the bar stops short of full: a bar at 99.7 % rounds to 100 on the page
	// before the last step ends. The bar reads 100 only once the install's row is done (or the run has ended).
	if r.active && !r.mapsOnly && r.fam[assetFamilyPromote] < 1 && f > overallInstallCap {
		f = overallInstallCap
	}
	if f < r.overall {
		return r.overall
	}
	return f
}

// overallInstallCap is the highest overall fraction a run shows while its install row is not done.
const overallInstallCap = 0.99

// snapshotLocked builds the view. Caller holds mu.
func (r *assetRun) snapshotLocked() assetRunSnapshot {
	order := make([]*assetRunItem, len(r.items))
	copy(order, r.items)
	sort.SliceStable(order, func(i, j int) bool { return rowBefore(order[i], order[j]) })
	items := make([]assetRunItem, 0, len(order))
	for _, it := range order {
		items = append(items, *it)
	}
	snap := assetRunSnapshot{Run: r.id, Kind: r.kind, Seq: r.seq, Active: r.active, Fraction: r.overall, Waiting: r.waiting, Items: items}
	if !r.workStarted.IsZero() {
		snap.WorkStarted = r.workStarted.UnixMilli()
	}
	return snap
}

// runGroup is the list's group of a row: failed, done, running, waiting (queued), not started (skipped).
func runGroup(it *assetRunItem) int {
	switch it.State {
	case runFailed:
		return 0
	case runDone:
		return 1
	case runRunning:
		return 2
	case runSkipped:
		return 4
	}
	return 3
}

// rowBefore orders the run's rows, the one list the frontend shows:
//  1. failed rows, in the order they failed (they stay on top so that they are seen);
//  2. done rows, in the order they finished: a row that finishes goes to the end of them and never moves;
//  3. running rows, the one that started last on top;
//  4. waiting rows, in their add order, with the install row always last;
//  5. rows not started because the run ended, in their add order.
//
// A step change inside a row moves nothing. Equal keys keep the add order (SliceStable).
func rowBefore(a, b *assetRunItem) bool {
	ga, gb := runGroup(a), runGroup(b)
	if ga != gb {
		return ga < gb
	}
	switch ga {
	case 0, 1:
		return a.endOrder < b.endOrder
	case 2:
		return a.startOrder > b.startOrder
	case 3:
		if (a.Kind == runKindPromote) != (b.Kind == runKindPromote) {
			return b.Kind == runKindPromote
		}
	}
	return false
}

// notifyLocked recomputes the overall fraction and emits the snapshot. A
// progress-only change (force false) is throttled to assetRunMinInterval.
// Caller holds mu.
func (r *assetRun) notifyLocked(force bool) {
	r.overall = r.overallLocked()
	r.seq++
	if r.emit == nil {
		r.stateChanged = false
		return
	}
	now := time.Now()
	if !force && !r.stateChanged && now.Sub(r.lastEmit) < assetRunMinInterval {
		return
	}
	r.stateChanged = false
	r.lastEmit = now
	r.emit(r.snapshotLocked())
}

// finish closes the run: rows still queued never started and become skipped,
// and the closing snapshot is always emitted, never throttled.
func (r *assetRun) finish() {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, it := range r.items {
		if it.State == runQueued {
			it.State = runSkipped
		}
	}
	r.active = false
	r.notifyLocked(true)
}

// finalSnapshot is the run's snapshot once it has ended (the call's answer):
// the rows as Go ended them, Active false. Nil for a nil run.
func (r *assetRun) finalSnapshot() *assetRunSnapshot {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	s := r.snapshotLocked()
	return &s
}

// snapshot is the getter's view: nil when no run is active.
func (r *assetRun) snapshot() *assetRunSnapshot {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.active {
		return nil
	}
	s := r.snapshotLocked()
	return &s
}
