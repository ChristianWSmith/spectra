import { SQL_ROSTER, SQL_TEAMS, namesOf, rosterOf, reportSlot } from '../../helperdefs.js';
import { PENDING_READ, teamNameOf } from './panelhelpers.js';
// matchreads.svelte.js — the match's roster and team names, for the match panels that show a team's
// players or name. The two reads join the panel's own progressive set, so they draw with its other
// reads. A failed read shows in the team's name and reports to the frame's banner.
//
//   const teamReads = matchReads(() => spectra); // once, at the component's top level
//   const roster = $derived(teamReads.roster);  // rows, or null until they land
//   const names = $derived(teamReads.names);    // { ct, t } team names, or null until both land
//   // in the match effect, after the panel's own resets:
//   teamReads.reset();
//   if (matchId == null) return;
//   teamReads.add(reads);
//   <Slot read={teamReads.nameRead(side, fallback)} />   the team's name as a Slot state

export function matchReads(getSpectra) {
  let roster = $state(null);
  let teams = $state(null);
  // The two reads as state objects: a failed one is the team name's read.
  let rosterRead = $state(PENDING_READ);
  let teamsRead = $state(PENDING_READ);
  const namesNow = () => (teams && roster ? namesOf(teams, rosterOf(roster)) : null);
  return {
    get roster() {
      return roster;
    },
    get names() {
      return namesNow();
    },
    reset() {
      roster = null;
      teams = null;
      rosterRead = PENDING_READ;
      teamsRead = PENDING_READ;
    },
    add(reads) {
      const spectra = getSpectra();
      const failed = reportSlot(spectra);
      reads.add('roster', () => spectra.queryAsReady(SQL_ROSTER), {
        apply: (r) => {
          roster = r.rows;
          rosterRead = { state: 'value', value: r.rows, error: '' };
        },
        fail: (e, slot) => {
          failed(e, slot);
          rosterRead = { state: 'failed', value: null, error: slot.error };
        },
      });
      reads.add('teams', () => spectra.queryAsReady(SQL_TEAMS), {
        apply: (r) => {
          teams = r.rows;
          teamsRead = { state: 'value', value: r.rows, error: '' };
        },
        fail: (e, slot) => {
          failed(e, slot);
          teamsRead = { state: 'failed', value: null, error: slot.error };
        },
      });
    },
    // A side's team name as the state its Slot reads: the first failed read, else pending until both
    // have arrived, else the name (a side with no team takes the fallback).
    nameRead(side, fallback) {
      const failedRead = [teamsRead, rosterRead].find((r) => r.state === 'failed');
      if (failedRead) return failedRead;
      const names = namesNow();
      return names ? { state: 'value', value: teamNameOf(names, side, fallback), error: '' } : PENDING_READ;
    },
  };
}
