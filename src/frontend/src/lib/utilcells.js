// utilRowCells(r): the value cells of one utility grenade row, read from the throw log's row shape
// (throwfacts.js utilRow / pinRowOf). The shared row (components/UtilLogRow.svelte) and the utility
// library's popup header both format a throw through this, so the table row and the header cannot drift.
import * as S from './strings/index.js';
import { DASH, fmtMs, fmtZeroDash } from './fmt.js';
import { parseJsonArray } from './helperdefs.js';
import { utilKindLabel } from './heatkinds.js';
import { scoreline } from './teams.js';

// utilKindGroup(kind): the library's kind filter group of a stored kind. Molotov and incendiary are
// the one "fire" group (the kind filter's fire button, whose icon is the molotov's).
export function utilKindGroup(kind) {
  return kind === 'molotov' || kind === 'incendiary' ? 'fire' : kind;
}

// utilSortValue(key, p): the sort value of one utility library pin (the raw pin, ListUtilityPins), per
// column key. A value the pin does not have is null, never zero: a stale, missing or undetonated pin has
// no live damage, blind or affected count, and sortRows puts a null last in both directions. Text values
// are the cell's own text; numbers are the stored counts.
export function utilSortValue(key, p) {
  switch (key) {
    case 'map':
      return p.map || null;
    case 'match':
      return p.state === 'missing'
        ? null
        : scoreline({ ctName: p.ctName, tName: p.tName, scoreCt: p.scoreCt, scoreT: p.scoreT });
    case 'kind':
      return p.kind ? utilKindLabel(p.kind) : null;
    case 'thrower':
      return p.throwerName || p.thrower || null;
    case 'damage':
      return p.damage ?? null;
    case 'blind':
      return p.flashMs ?? null;
    case 'affected':
      return p.affected ? parseJsonArray(p.affected).length : null;
    case 'detZone':
      return p.detZone || null;
    case 'throwZone':
      return p.zone || null;
    default:
      return null;
  }
}

export function utilRowCells(r) {
  return {
    kind: utilKindLabel(r.kind),
    damage: fmtZeroDash(r.damage, S.utility.unitDamage),
    blind: r.flashMsTotal > 0 ? fmtMs(r.flashMsTotal) : DASH,
    affected: fmtZeroDash(parseJsonArray(r.affected).length, S.utility.unitAffected),
    detZone: r.detZone || DASH,
    throwZone: r.throwZone || DASH,
  };
}
