<script>
  // TeamBlock — one team's block of a player table: a tbody whose head row names the team in its
  // team colour (teamClass of the side), then the block's rows. `head` is the head cell's content (the
  // team's name, or a Slot of it), `colspan` spans the head across the table's columns, `cls` is the
  // tbody's class (a table's styles reach the block through it), and `children` renders the rows.
  import { teamClass } from '../teams.js';

  let { side, colspan, head, cls = 'team-block', children } = $props();
</script>

<tbody class={cls}>
  <tr class="team-head">
    <th class={teamClass(side)} colspan={colspan} scope="colgroup">{@render head()}</th>
  </tr>
  {@render children()}
</tbody>

<style>
  .team-head th {
    text-align: left;
    font-weight: 600;
  }
</style>
