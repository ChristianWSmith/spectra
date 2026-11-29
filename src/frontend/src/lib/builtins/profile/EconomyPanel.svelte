<script>
  import { S, fmtPercent, splitTable, MetricTd } from 'spectra/helpers';
  // Economy (builtin profile panel, DESIGN 5.10 P6). The round win rate by buy class for the
  // context's player (the profile-scope buy_class_win_rate, dim = class), in the class order
  // save, pistol, eco, force, full. The value is the stored fraction, shown as a percent; a
  // class with no row for this player is the dash. The view orders, labels and formats the
  // fetched values; it computes nothing (no ratio, no sum). Semi-eco is not a buy class.
  // Not shown: the round count per class and the average equipment value (no profile-scope
  // metric for either on main; the per-match rows are match-scope).

  let { spectra, context } = $props();
  const steamId = $derived(context.steamId);

  const CLASSES = [
    { key: 'save', label: S.economy.classSave },
    { key: 'pistol', label: S.economy.classPistol },
    { key: 'eco', label: S.economy.classEco },
    { key: 'force', label: S.economy.classForce },
    { key: 'full', label: S.economy.classFull },
  ];
  const SEEDS = ['buy_class_win_rate'];

  const table = splitTable(() => ({ spectra, steamId, seeds: SEEDS }));
  const sweep = table.sweep;
  const defs = $derived(table.defs);
  const { cellFor } = table;
</script>

<div class="prof-economy">
  <h2>{S.profilePanels.economyHeading}</h2>
  <table class="data-table">
    <thead>
      <tr>
        <th scope="col">{S.profilePanels.thEconClass}</th>
        <th scope="col" class="num" title={defs.get('buy_class_win_rate')?.doc}>{S.profilePanels.thEconWinRate}</th>
      </tr>
    </thead>
    <tbody>
      {#each CLASSES as cls (cls.key)}
        <tr>
          <td>{cls.label}</td>
          <MetricTd pres={cellFor('buy_class_win_rate', cls.key)} format={fmtPercent} chip={sweep.chip(defs.get('buy_class_win_rate'))} />
        </tr>
      {/each}
    </tbody>
  </table>
</div>
