// utilRowCells(r): the value cells of one utility grenade row, read from the throw log's row shape
// (throwfacts.js utilRow / pinRowOf). The shared row (components/UtilLogRow.svelte) and the utility
// library's popup header both format a throw through this, so the table row and the header cannot drift.
import * as S from './strings/index.js';
import { DASH, fmtMs, fmtZeroDash } from './fmt.js';
import { parseJsonArray } from './helperdefs.js';
import { utilKindLabel } from './heatkinds.js';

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
