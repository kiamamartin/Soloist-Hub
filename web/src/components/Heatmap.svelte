<script lang="ts">
  import { duration } from "../lib/format";

  /** Listened ms by [weekday][hour], Sunday first */
  let { grid }: { grid: number[][] } = $props();

  const names = ["Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"];
  const order = [1, 2, 3, 4, 5, 6, 0];
  const max = $derived(Math.max(...grid.flat(), 1));
  const level = (ms: number) => (ms > 0 ? Math.ceil((ms / max) * 4) : 0);
  const hour = (h: number) => `${String(h).padStart(2, "0")}:00`;

  let hover = $state<[number, number] | null>(null);
</script>

<figure class="card">
  <figcaption>
    <h2>When you listen</h2>
    <p class="faint tabular">
      {#if hover}
        {names[hover[0]]}
        {hour(hover[1])}:
        <strong>{duration(grid[hover[0]]![hover[1]]!)}</strong>
      {:else}
        less <span class="key">
          {#each [0, 1, 2, 3, 4] as l (l)}<i class="l{l}"></i>{/each}
        </span> more
      {/if}
    </p>
  </figcaption>
  <table onpointerleave={() => (hover = null)}>
    <caption class="sr-only">Listening time by weekday and hour</caption>
    <thead>
      <tr>
        <td></td>
        {#each Array(24).keys() as h (h)}
          <th scope="col">
            <span class={h % 6 ? "sr-only" : "hour"}>
              {hour(h).slice(0, 2)}
            </span>
          </th>
        {/each}
      </tr>
    </thead>
    <tbody>
      {#each order as d (d)}
        <tr>
          <th scope="row">{names[d]}</th>
          {#each grid[d] ?? [] as ms, h (h)}
            <td class="cell" onpointerenter={() => (hover = [d, h])}>
              <div class="l{level(ms)}"></div>
              <span class="sr-only">{duration(ms)}</span>
            </td>
          {/each}
        </tr>
      {/each}
    </tbody>
  </table>
</figure>

<style>
  figure {
    display: grid;
    gap: 12px;
    grid-template-columns: minmax(0, 1fr);
  }
  figcaption {
    display: flex;
    flex-wrap: wrap;
    justify-content: space-between;
    align-items: center;
    gap: 4px 16px;
  }
  table {
    width: 100%;
    table-layout: fixed;
    border-collapse: collapse;
  }
  th,
  td {
    padding: 0;
    position: relative;
    font-size: 11px;
    font-weight: 600;
    color: var(--fg-2);
    text-align: left;
  }
  thead td,
  tbody th {
    width: 32px;
  }
  .hour {
    position: absolute;
    bottom: 2px;
  }
  thead tr {
    height: 18px;
  }
  .cell {
    height: 22px;
    padding: 1px;
  }
  .cell div {
    height: 100%;
    border-radius: 3px;
  }
  .cell:hover div {
    outline: 1px solid var(--fg-0);
  }
  .key {
    display: inline-flex;
    gap: 2px;
    vertical-align: -1px;
    margin: 0 4px;
  }
  i {
    width: 12px;
    height: 12px;
    border-radius: 3px;
  }
  /* One hue, dark to light */
  .l0 {
    background: rgb(255 255 255 / 0.07);
  }
  .l1 {
    background: #5c4a22;
  }
  .l2 {
    background: #8f702d;
  }
  .l3 {
    background: #c2983f;
  }
  .l4 {
    background: var(--spotlight);
  }
</style>
