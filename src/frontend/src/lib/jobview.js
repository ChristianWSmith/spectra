// The library row's view of an import/reprocess job: pure helpers the Library
// reads when it draws a job row, so the rules are unit-tested without the DOM.
//
// Two sources meet on a row. The jobs list (the stored snapshot, a jobs read)
// is the row's base. The live point (spectra:job-progress, services.js's job
// store) overlays its stage, progress and stage point. A job's live point
// leaves the store on spectra:job-done, but the jobs list still holds the
// pre-done snapshot until the post-done read lands: a point retained for that
// window (retainFinished) keeps the row on the job's last true point, and it
// is dropped once the applied list shows the job terminal (settleFinished).

const TERMINAL_JOB = new Set(['done', 'failed', 'cancelled']);

// isTerminalJob: the job reached an end state (its list status is final).
export function isTerminalJob(status) {
  return TERMINAL_JOB.has(status);
}

// liveJobView overlays a live point on a jobs-list row. live is the job's
// last point (undefined: the row is the list's own). finished marks a point
// kept past spectra:job-done: the list still shows the job in flight, so the
// point overlays the stage and progress but the status stays the list's.
// A live, unfinished job that the list still shows queued reads running once
// its live stage is past queued: the stored status lags until the next read.
// A job parked on memory (stage memory) is still queued: it has not started.
export function liveJobView(j, live, finished = false) {
  if (!live) return j;
  const out = {
    ...j,
    stage: live.stage || j.stage,
    progress: live.progress ?? j.progress,
    stagePoint: live.stagePoint,
  };
  const started = live.stage && live.stage !== 'queued' && live.stage !== 'memory';
  if (!finished && (j.status === 'queued' || j.status === 'running') && started) {
    out.status = 'running';
  }
  return out;
}

// retainFinished keeps the last live point of every job that left the live
// snapshot (spectra:job-done drops it there). prevLive and nextLive are the
// live snapshots (Maps keyed by job id) before and after the change; finished
// is the retained set so far. A job that is live again is no longer finished.
export function retainFinished(finished, prevLive, nextLive) {
  const out = new Map(finished);
  for (const [id, point] of prevLive) {
    if (!nextLive.has(id)) out.set(id, point);
  }
  for (const id of nextLive.keys()) out.delete(id);
  return out;
}

// settleFinished drops a retained point once the applied jobs list shows its
// job terminal, or no longer lists it. Until then the point stays: the list
// read that lands after job-done is the one that settles the row.
export function settleFinished(finished, jobs) {
  if (finished.size === 0) return finished;
  const out = new Map();
  for (const [id, point] of finished) {
    const j = jobs.find((x) => x.id === id);
    if (j && !isTerminalJob(j.status)) out.set(id, point);
  }
  return out;
}

// chipStage is the stage name a progress chip shows. The analyze pass's own
// 100% point is the post-analysis dwell (the replay is marked ready, the
// career and the documents are written): it reads "finishing", not
// "analyzing with a full bar". Any other stage, or a point below 1, is itself.
export function chipStage(stage, point) {
  return stage === 'analyze' && typeof point === 'number' && point >= 1 ? 'finishing' : stage;
}
