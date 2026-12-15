<script lang="ts">
  import type { Day } from "../lib/api";
  import { duration } from "../lib/format";

  let { days }: { days: Day[] } = $props();

  type Bar = { label: string; ms: number };
  const short = (date: string) =>
    new Date(`${date}T12:00`).toLocaleDateString(undefined, {
      day: "numeric",
      month: "short",
    });

  // A bar per day, or per week when days would be too thin to see.
  const weekly = $derived(days.length > 31);
  const bars = $derived.by((): Bar[] => {
    if (!weekly)
      return days.map((d) => ({ label: short(d.date), ms: d.listened_ms }));
    const out: Bar[] = [];
    for (let end = days.length; end > 0; end -= 7) {
      const week = days.slice(Math.max(0, end - 7), end);
      out.unshift({
        label: `Week of ${short(week[0]!.date)}`,
        ms: week.reduce((sum, d) => sum + d.listened_ms, 0),
      });
    }
    return out;
  });
  const max = $derived(Math.max(...bars.map((b) => b.ms), 1));
  const best = $derived(bars.findIndex((b) => b.ms === max));
  let hover = $state<number | null>(null);
  const shown = $derived(bars[hover ?? best]);
</script>

<figure class="card">
  <figcaption>
    <h2>Listening per {weekly ? "week" : "day"}</h2>
    {#if shown?.ms}
      <p class="faint tabular">
        {shown.label}: <strong>{duration(shown.ms)}</strong>
        {hover === null ? "(most)" : ""}
      </p>
    {/if}
  </figcaption>
  <div class="plot" aria-hidden="true">
    {#each bars as bar, i (i)}
      <div
        class="slot"
        role="presentation"
        onpointerenter={() => (hover = i)}
        onpointerleave={() => (hover = null)}
      >
        <div
          class="bar"
          class:on={(hover ?? best) === i}
          style:height="{(bar.ms / max) * 100}%"
        ></div>
      </div>
    {/each}
  </div>
  <div class="axis faint" aria-hidden="true">
    <span>{bars[0]?.label}</span><span>{bars.at(-1)?.label}</span>
  </div>
  <details>
    <summary class="faint">Show as a table</summary>
    <div class="table-wrap">
      <table class="data">
        <thead>
          <tr><th>{weekly ? "Week" : "Day"}</th><th>Listened</th></tr>
        </thead>
        <tbody>
          {#each bars as bar, i (i)}
            <tr><td>{bar.label}</td><td>{duration(bar.ms)}</td></tr>
          {/each}
        </tbody>
      </table>
    </div>
  </details>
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
    align-items: baseline;
    gap: 4px 16px;
  }
  .plot {
    display: flex;
    height: 140px;
    border-bottom: 1px solid var(--hairline);
  }
  .slot {
    flex: 1;
    display: flex;
    align-items: flex-end;
    justify-content: center;
    padding: 0 1px;
  }
  .bar {
    width: 100%;
    max-width: 24px;
    border-radius: 4px 4px 0 0;
    background: var(--spotlight);
    opacity: 0.6;
  }
  .on {
    opacity: 1;
  }
  .axis {
    display: flex;
    justify-content: space-between;
  }
  summary {
    cursor: pointer;
  }
  details[open] summary {
    margin-bottom: 8px;
  }
</style>
