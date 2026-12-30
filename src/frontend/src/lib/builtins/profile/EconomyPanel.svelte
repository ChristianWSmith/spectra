<script>
  import { S, fmtInt, splitTable, MetricCell, StatCard, RateRing, CardPile, BUY_CLASSES } from 'spectra/helpers';
  // Economy (builtin profile panel, DESIGN 5.10 P6). Per buy class for the context's player,
  // in the class order pistol, eco, hero, force, full: one card each, with the round win rate
  // (buy_class_win_rate) as a percent ring and the round count (buy_class_rounds) underneath.
  // Both are profile-scope reads partitioned by class. A class with no row for this player is
  // the dash. The view orders, labels and formats the fetched values; it computes nothing (no
  // ratio, no sum). Semi-eco is not a buy class. A second pile holds the favourite, underdog and
  // even win rates (career_role_win_rate, partitioned by role) with their round counts.

  let { spectra, context } = $props();
  const steamId = $derived(context.steamId);

  // The class order is the shared list (econ.js BUY_CLASSES); this panel names each class.
  const CLASS_LABEL = {
    pistol: S.economy.classPistol,
    eco: S.economy.classEco,
    hero: S.economy.classHero,
    force: S.economy.classForce,
    full: S.economy.classFull,
  };
  const CLASSES = BUY_CLASSES.map((key) => ({ key, label: CLASS_LABEL[key] }));
  const WIN = 'career_buy_class_win_rate';
  const ROUNDS = 'career_buy_class_rounds';
  // The favourite, underdog and even rates: one profile metric partitioned by role (dim = role).
  const ROLE_WIN = 'career_role_win_rate';
  const ROLE_ROUNDS = 'career_role_rounds';
  const ROLES = [
    { key: 'favorite', label: S.economy.roleFavoriteLabel },
    { key: 'underdog', label: S.economy.roleUnderdogLabel },
    { key: 'even', label: S.economy.roleEvenLabel },
  ];
  const SEEDS = [WIN, ROUNDS, ROLE_WIN, ROLE_ROUNDS];

  const table = splitTable(() => ({ spectra, steamId, seeds: SEEDS }));
  const sweep = table.sweep;
  const defs = $derived(table.defs);
  const { cellFor } = table;
</script>

<div class="prof-economy">
  <CardPile cls="prof-cards" label={S.profilePanels.economyHeading}>
    {#each CLASSES as cls (cls.key)}
      {const win = $derived(cellFor(WIN, cls.key))}
      <StatCard label={cls.label} labelTitle={defs.get(WIN)?.doc} title={defs.get(WIN)?.doc}>
        {#snippet valueSlot()}
          <RateRing pres={win} prefix={S.profilePanels.thEconWinRate} />
        {/snippet}
        {#snippet subSlot()}
          <span class="prof-clutch-totals">
            <span>{S.profilePanels.thEconRounds} <MetricCell pres={cellFor(ROUNDS, cls.key)} format={fmtInt} /></span>
          </span>
        {/snippet}
      </StatCard>
    {/each}
  </CardPile>
  <CardPile cls="prof-role-cards" label={S.profilePanels.economyRoleHeading}>
    {#each ROLES as role (role.key)}
      {const win = $derived(cellFor(ROLE_WIN, role.key))}
      <StatCard label={role.label} labelTitle={defs.get(ROLE_WIN)?.doc} title={defs.get(ROLE_WIN)?.doc}>
        {#snippet valueSlot()}
          <RateRing pres={win} prefix={S.profilePanels.thEconWinRate} />
        {/snippet}
        {#snippet subSlot()}
          <span class="prof-clutch-totals">
            <span>{S.profilePanels.thEconRounds} <MetricCell pres={cellFor(ROLE_ROUNDS, role.key)} format={fmtInt} /></span>
          </span>
        {/snippet}
      </StatCard>
    {/each}
  </CardPile>
</div>

<style>
  .prof-clutch-totals {
    display: flex;
    flex-wrap: wrap;
    justify-content: center;
    gap: 8px;
  }
</style>
