# CS2 constants that no source provides

This is the list of CS2 numbers that Spectra hardcodes, and that neither the demo nor the installed game files give us. Go through it after each CS2 update, and when a metric moves for no clear reason. A value that the demo or the game files do provide does not belong here: read it from that source instead.

To re-check an entry, run its check. If the number changed, change the written value (the constant named under Copies), run `go generate` in `src/internal/thresholds` for the generated frontend copy, and update the other copies by hand. Copies are named by constant, not line number, so search for the name.

## Smoke cloud radius: 144 world units

- **Meaning.** Radius of the smoke cloud, modelled as a sphere around the detonation point. The encounter model uses it for line of sight through smoke, and the smoke voxel model uses it as the horizontal growth bound.
- **Copies.**
  - `src/internal/thresholds/thresholds.go`, `SmokeRadius` (the written value)
  - `src/frontend/src/lib/thresholds.generated.js`, `SMOKE_RADIUS` (generated)
  - `src/internal/encounter/smoke.go`, `SmokeRadius` (points at the threshold)
  - `src/internal/smokevox/smokevox.go`, `RadiusU` (a literal 144.0, not linked to the threshold, so it can drift)
  - Comments only: `src/frontend/src/lib/replay/renderer.js`, `src/internal/extract/smoke_voxel_format_test.go`
  - Not a copy: `CarveRadiusU` in `src/internal/smokevox/smokevox.go` is also 144, but it is the owner-ratified HE carve radius (CS2.md, "HE carve model constants RATIFIED"). Check it under that entry.
- **Source.** CS:GO's documented radius (288 units across), as quoted in CS2.md, "Grenade throw mechanics, and the smoke volume model (CS2)". CS2 has no published value. Not measured.
- **If outdated.** Encounter and smoke-occlusion results are wrong, and the replay draws smoke at the wrong size. The literal in `smokevox.go` can disagree with the threshold without any error.
- **Check.** Probably: the smoke voxel frames the demo carries (`CSmokeGrenadeProjectile`, `m_VoxelFrameData` and `m_nVoxelUpdate`, which CS2.md says are networked). Take the largest horizontal distance of a filled cell from the detonation point over a set of golden smokes. Confidence: medium. Not yet run.

## Fire radius: 130 world units, and 65 for one fire cell

- **Meaning.** Drawn radius of one molotov or incendiary fire. A fire cell is drawn at half of it.
- **Copies.** `src/frontend/src/lib/replay/renderer.js`, `FIRE_RADIUS`. `FIRE_CELL_RADIUS` is derived from it (half). No other copy.
- **Source.** None. The comment in `renderer.js` says the value is used without measurement. CS2.md, "Inferno (molly/incendiary) fire", gives a footprint of about 117 to 144 units, which brackets the value. Source: unmeasured.
- **If outdated.** Fire circles in the replay are drawn at the wrong size. No metric reads this value.
- **Check.** Probably: the stored per-cell fire positions (the inferno cell streams in the sidecar). Take the largest distance from the fire origin among the cells that burn, and compare with 130. Confidence: medium. Not yet run.

## Counter-strafe fraction: 0.34 of the weapon's max run speed

- **Meaning.** A shot counts as fired while nearly stopped when the horizontal speed is below 0.34 times the weapon's max run speed. The value is the duck speed modifier.
- **Copies.** `src/internal/thresholds/thresholds.go`, `CounterStrafeFraction` (the written value, Go only). The SQL reads it through the `COUNTER_STRAFE_FRACTION` macro, so there is no literal in the store. Text copy: `src/internal/metrics/fixtures_test.go` (the metric's interpretation text).
- **Source.** CS:GO source (`CS_PLAYER_SPEED_DUCK_MODIFIER` in `weapon_csbase.cpp`), quoted in CS2.md, "Player movement speed for accuracy (horizontal vs 3-D)". CS2 is not confirmed.
- **If outdated.** The match and career counter-strafe rates are wrong.
- **Check.** The demo's networked max-speed field does not show the ducked speed (the audit found the same value standing and crouched), so the demo alone does not settle it. The check needs a movement measurement: the horizontal speed of a crouched pawn at full walk input. Confidence: low. Probably a practice-server test with cheats on; not in CS2.md.

## Jump heights: 56 world units (normal jump) and 65 (stationary crouch jump)

- **Meaning.** The height a normal jump with horizontal travel reaches (56), and a stationary crouch jump (65). The zone editor uses them as its height steps.
- **Copies.** `src/internal/thresholds/thresholds.go`, `JumpUnits` and `CrouchJumpUnits` (written values). `src/frontend/src/lib/thresholds.generated.js`, `JUMP_UNITS` and `CROUCH_JUMP_UNITS` (generated). `src/frontend/src/lib/zoneheights.js` imports both and states 56 and 65 in its comments and examples.
- **Source.** 56: owner ruling, 2026-12-05 (CS2.md, "Jump height: 56 moving vs 65 stationary crouch"). 65: community measurement (cs2-nav's crouch jump constant, cited in CS2.md). Not from the demo.
- **If outdated.** Zone editor heights and bounds are wrong.
- **Check.** Probably: from the demo's stored pawn positions, take the largest rise above the floor within one jump, once stationary and once moving. Confidence: medium. Not yet run. A practice server with cheats on and `getpos` at the top of a jump would also work; not in CS2.md.

## Step height: 18 world units (walk up a ledge without jumping)

- **Meaning.** The largest height a player walks over without jumping. It is the `sv_stepsize` convar.
- **Copies.** `src/internal/thresholds/thresholds.go`, `FloorStepHeight` (written value). `src/frontend/src/lib/thresholds.generated.js`, `FLOOR_STEP_HEIGHT` (generated). `src/frontend/src/lib/replay/elevation.js`, `STEP_HEIGHT` (alias). `src/internal/mappack/ladders.go`, `ladderStep` (literal 18.0, not linked).
- **Source.** The Source engine default, from CS2.md, "Player step height (walk up without jumping)". CS 1.6, CS:Source and CS:GO use 18. CS2's default is not confirmed. The convar exists in CS2's convar list.
- **If outdated.** The floor map and the elevation split are wrong: floors a player can walk up to are included or missed.
- **Check.** Probably: a practice server with cheats on, reading `sv_stepsize` by name in the console. Confidence: low. Demo check, probably: the largest upward step a pawn takes without a jump, on stairs. Confidence: low.

## Walkable slope: normal z of 0.7 (about 45.6 degrees)

- **Meaning.** The steepest surface a player may stand on: a face whose normal z is at least 0.7.
- **Copies.** `src/internal/thresholds/thresholds.go`, `FloorWalkableNormalZ` (written value, Go only). `src/internal/floors/floors.go`, `WalkableNormalZ` (alias). `src/internal/mappack/ladders.go`, `ladderCos` (literal .7, not linked).
- **Source.** Owner-given bound. The code says so (`KindOwner`, "owner-given slope bound"). It is not a game read.
- **If outdated.** Floor and ladder reach change. This is a Spectra bound, so a CS2 update matters only if the game changes its slope rule.
- **Check.** No known way. The owner decides this value.

## Loss bonus cap: 4 losses

- **Meaning.** The loss count after which the loss bonus stops growing. With $1400 at count 0 and $500 per loss, the top is $3400.
- **Copies.** `src/internal/thresholds/thresholds.go`, `LossBonusMax` (written value, Go only). Comments in `src/internal/analytics/lossbonus.go` and `src/frontend/src/lib/econ.js` repeat the amounts.
- **Not in this list.** The other loss bonus numbers have a source: `cash_team_loser_bonus` (1400) and `cash_team_loser_bonus_consecutive_rounds` (500) are in the game's `gamemode_competitive.cfg`, and `mp_starting_losses` (1) is among the server settings a demo carries.
- **Source.** CS2.md, "Loss bonus": a public money wiki and Valve's convar list.
- **Disagreement to settle.** The code comment names `mp_consecutive_loss_max` for the cap. CS2.md names `mp_consecutive_loss_aversion` for the step down after a win. Settle which convar does what when re-checking.
- **If outdated.** The loss-bonus analysis (`round_loss_bonus`) is wrong for teams on long losing streaks.
- **Check.** Probably: a demo in which one team loses five or more rounds in a row. The money its players get for the fifth and sixth loss should be the same. Confidence: medium. Not yet run.

## Overtime: 3 rounds per overtime half, and the money reset at round 25

- **Meaning.** Overtime is MR3: 3-round halves, and a 6-round block. Sides switch every 3 rounds after round 27. Money resets at the first round of each overtime half, which is counted index 24 (round 25) and every 3 rounds after it.
- **Copies.** `src/internal/rules/moneyreset.go`: `MoneyResetOTEvery` (3) and `MoneyResetOTFirstRound` (24). `src/internal/rules/sideparity.go`: `SwitchOTEvery` (3) and `RegulationRounds` (24). `src/frontend/src/lib/rounds.js`, `separatorAfter`: the literals 24 and 3 in `(n - 24) % 3`. The money amounts ($800 for regulation, $10,000 for overtime) appear only in a comment in `moneyreset.go`.
- **Source.** Public tournament rules (MR12 and MR3), as cited in CS2.md, "MR12 regulation + MR3 overtime". The start money is cited to `mp_overtime_startmoney` in CS2.md, "Money resets". Not from the demo's convars, and none of the `mp_overtime_*` convars are in the demo. The value 24 is also the regulation length, which the round count of a demo shows.
- **If outdated.** The money-reset and side-switch flags in overtime are wrong.
- **Check.** Probably: a demo with an overtime. The money of each side should jump at the reset rounds (25, 28, 31 in round numbers) and the sides should switch after round 27. Confidence: medium. Not yet run.

## Walk and run split: 130 world units per second

- **Meaning.** Throw facts call a horizontal speed of up to 130 units per second "walking", and anything above it "running".
- **Copies.** `src/frontend/src/lib/throwfacts.js`, `movementOf` (the literal 130, in code and in its comment). No other copy.
- **Source.** Source unknown. CS2.md, "Grenade throw mechanics", uses 130 as a band in its own counts and cites no game value for it. CS2.md has a run speed of 250 but no walk speed.
- **If outdated.** Throw facts classify walking and running wrongly.
- **Check.** Probably: the histogram of the pawn's horizontal speed in a demo. Walking and running should show as two clusters, and the split falls in the gap between them. Confidence: low. Not yet run.

## Ladder reach: 64 world units

- **Meaning.** A crouch jump reaches a ladder that starts up to 64 units higher, or the next ladder across a gap of up to 64 units.
- **Copies.** `src/internal/mappack/ladders.go`, `ladderGap` (the only copy). The other ladder constants in that block (`ladderStep`, `ladderHead`, `ladderHalf`, `ladderArm`) come from the same port.
- **Source.** Source unknown. The code cites `radar/ladders.py`, which is not in this repository. CS2.md has no entry on ladder reach.
- **If outdated.** Ladder landings on the map are placed wrongly.
- **Check.** No known way. Probably a practice-server test with cheats on: a crouch jump onto a ladder top, measured with `getpos`. Confidence: low. Not in CS2.md.

## Fallbacks

Used only when a demo lacks the real value.

- **Smoke life, 1412 ticks.** `src/frontend/src/lib/replay/renderer.js`, `SMOKE_AREA_FALLBACK_TICKS`. Used when a smoke has no expired event. CS2.md measures it from demos (detonate to expired).
- **Fire life, 352 ticks (incendiary) and 450 ticks (molotov, and the default for an unknown type).** `renderer.js`, `FIRE_AREA_FALLBACK_TICKS` and `FIRE_AREA_FALLBACK_UNKNOWN_TICKS`. Used when a fire has no paired end event. CS2.md measures 352 and 449 or 450. The 450 is an owner setting (2026-11-12).
- **Tick rate, 64.** `src/internal/thresholds/thresholds.go`, `UtilDefaultTickRate` (generated as `UTIL_DEFAULT_TICK_RATE`). Literal fallbacks also sit in `src/frontend/src/lib/fmt.js` and `src/frontend/src/lib/replay/roundcut.js`. Used when a match stores no tick rate.
