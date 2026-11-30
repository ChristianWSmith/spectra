<script>
  import { ProfileBasis } from 'spectra/helpers';
  import { S, fmtInt, fmtMoney, fmtPercent, splitTable, MetricTd } from 'spectra/helpers';
  // Economy (builtin profile panel, DESIGN 5.10 P6). Per buy class for the context's player,
  // in the class order save, pistol, eco, force, full: the round win rate (buy_class_win_rate),
  // the round count (buy_class_rounds) and the average equipment value (buy_class_avg_equip),
  // all profile-scope with dim = class. The win rate is the stored fraction, shown as a percent;
  // the count is an integer and the equipment a money amount. A class with no row for this
  // player is the dash. The view orders, labels and formats the fetched values; it computes
  // nothing (no ratio, no sum). Semi-eco is not a buy class.

  let { spectra, context } = $props();
  const steamId = $derived(context.steamId);

  const CLASSES = [
    { key: 'save', label: S.economy.classSave },
    { key: 'pistol', label: S.economy.classPistol },
    { key: 'eco', label: S.economy.classEco },
    { key: 'force', label: S.economy.classForce },
    { key: 'full', label: S.economy.classFull },
  ];
  const SEEDS = ['buy_class_win_rate', 'buy_class_rounds', 'buy_class_avg_equip'];

  const table = splitTable(() => ({ spectra, steamId, seeds: SEEDS }));
  const sweep = table.sweep;
  const defs = $derived(table.defs);
  const { cellFor } = table;
</script>

<div class="prof-economy">
  <h2>{S.profilePanels.economyHeading}</h2>
  <ProfileBasis />
  <div class="table-scroll">
    <table class="data-table">
      <thead>
        <tr>
          <th scope="col">{S.profilePanels.thEconClass}</th>
          <th scope="col" class="num" title={defs.get('buy_class_win_rate')?.doc}>{S.profilePanels.thEconWinRate}</th>
          <th scope="col" class="num" title={defs.get('buy_class_rounds')?.doc}>{S.profilePanels.thEconRounds}</th>
          <th scope="col" class="num" title={defs.get('buy_class_avg_equip')?.doc}>{S.profilePanels.thEconAvgEquip}</th>
        </tr>
      </thead>
      <tbody>
        {#each CLASSES as cls (cls.key)}
          <tr>
            <td>{cls.label}</td>
            <MetricTd pres={cellFor('buy_class_win_rate', cls.key)} format={fmtPercent} chip={sweep.chip(defs.get('buy_class_win_rate'))} />
            <MetricTd pres={cellFor('buy_class_rounds', cls.key)} format={fmtInt} chip={sweep.chip(defs.get('buy_class_rounds'))} />
            <MetricTd pres={cellFor('buy_class_avg_equip', cls.key)} format={fmtMoney} chip={sweep.chip(defs.get('buy_class_avg_equip'))} />
          </tr>
        {/each}
      </tbody>
    </table>
  </div>
</div>
