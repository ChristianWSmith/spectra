package metrics

// Known-answer test for the P3 style rows (DESIGN.md 5.7): the trade involvement
// per round, the kill-after-death share, the utility-enabled kill share, the
// damage share and the assist share, and the three match-scope team totals
// they divide by. One match (id 1), two rounds, 64 ticks per second.
//
// Players, all human, with the player_stats team key set:
//
//	P 76561198000000301  ct  team Alpha
//	Q 76561198000000302  ct  team Alpha
//	R 76561198000000303  t   team Bravo
//	S 76561198000000304  t   team Bravo
//
// Each player is on the round roster for both rounds, so match_rounds is 2 each.
//
// Flash and blind (utility_events kind flash, thrower P, round 1, detonation
// tick 1000, throw tick 990; blind events from P, 2000 ms, at tick 1010):
//
//	P blinds R and S at 1010; the window is [1010, 1138].
//
// Kills (attacker, victim, assister), round 1 then round 2:
//
//	1050 P kills S       (inside S's blind window: blind kill for P)
//	1100 Q kills R       (inside R's blind window, Q is P's teammate: flash assist for P)
//	2500 R kills P, assisted by S (S is on the victim's opposite side: assist for S)
//	2600 Q kills S
//
// Damage (dmg equals capped_dmg; enemy damage only):
//
//	round 1: R to Q 50 (tick 900), R to P 20 (950), P to R 60 (1005), P to S 40 (1040), Q to R 30 (1090)
//	round 2: S to P 10 (2000)
//
// Columns from the store (the metric inputs, per player P, Q, R, S):
//
//	kills                  P 1  Q 2  R 1  S 0
//	total_damage           P 100 (60 + 40)  Q 30  R 70 (50 + 20)  S 10
//	assists (not flash)    P 0  Q 0  R 0  S 1
//	flash_assists          P 1  Q 0  R 0  S 0
//	blind_kills            P 1  Q 0  R 0  S 0
//	trade_kills            P 2  Q 1  R 0  S 0   (player_stats.trade_kills; P's
//	                       single kill answered two deaths — see the kill_tags
//	                       trade rows the fixture seeds below)
//	traded_deaths          P 0  Q 1  R 0  S 1   (match_trade_opps.traded)
//	trade_opps             P 2  Q 1  R 1  S 1   (match_trade_opps.opps; P's two
//	                       answered deaths each carry an opportunity — the
//	                       forced-opportunity pairing, kills ≤ opps always)
//	match_rounds           2 each
//
// Team totals (the sum over every player with the same team key, the player
// included; the same value for each teammate):
//
//	match_team_kills       Alpha 1 + 2 = 3 (P, Q); Bravo 1 + 0 = 1 (R, S)
//	match_team_damage      Alpha 100 + 30 = 130 (P, Q); Bravo 70 + 10 = 80 (R, S)
//	match_team_assists     Alpha 0 (P, Q); Bravo 0 + 1 = 1 (R, S)
//
// Expected career rows (one match, so each sum is the match value):
//
//	career_trade_involvement_per_round   (trade kills + traded deaths) / 2
//	    P (2 + 0) / 2 = 1.0    Q (1 + 1) / 2 = 1.0    R 0 / 2 = 0    S (0 + 1) / 2 = 0.5
//	career_trade_kill_share        DISTINCT trade-tagged kills / kills
//	    P 1 / 1 = 1.0 (two tags, one kill — the old sum read 2/1 = 200%)
//	    Q 1 / 2 = 0.5    R 0 / 1 = 0    S 0 / 0 = NULL
//	career_utility_enabled_kill_share    (flash assists + blind kills) / team kills
//	    P (1 + 1) / 3 = 2/3    Q 0 / 3 = 0    R 0 / 1 = 0    S 0 / 1 = 0
//	career_damage_share                  total damage / team damage
//	    P 100 / 130 = 10/13    Q 30 / 130 = 3/13    R 70 / 80 = 0.875    S 10 / 80 = 0.125
//	career_assist_share                  assists / team assists
//	    P 0 / 0 = NULL    Q 0 / 0 = NULL    R 0 / 1 = 0    S 1 / 1 = 1.0
//
// Expected match-scope rows: match_team_kills P 3, Q 3, R 1, S 1;
// match_team_damage P 130, Q 130, R 80, S 80; match_team_assists P 0, Q 0,
// R 1, S 1.
const ()
