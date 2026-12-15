<script lang="ts">
  import Cover from "../components/Cover.svelte";
  import DailyChart from "../components/DailyChart.svelte";
  import Heatmap from "../components/Heatmap.svelte";
  import {
    api,
    explain,
    type Day,
    type Summary,
    type TopEntry,
  } from "../lib/api";
  import { creators, duration, spotifyLink } from "../lib/format";

  const ranges = { 7: "Week", 30: "Month", 365: "Year" };
  let days = $state(30);

  interface Data {
    summary: Summary;
    tracks: TopEntry[];
    artists: TopEntry[];
    albums: TopEntry[];
    daily: Day[];
    heatmap: number[][];
  }
  let data = $state.raw<Data | null>(null);
  let error = $state("");

  async function load(d: number): Promise<Data> {
    const top = (by: string) =>
      api
        .get<{ entries: TopEntry[] }>(`/stats/top?by=${by}&days=${d}&limit=8`)
        .then((r) => r.entries);
    const [summary, tracks, artists, albums, daily, heatmap] =
      await Promise.all([
        api.get<Summary>(`/stats/summary?days=${d}`),
        top("track"),
        top("artist"),
        top("album"),
        api.get<{ days: Day[] }>(`/stats/daily?days=${d}`).then((r) => r.days),
        api
          .get<{ listened_ms: number[][] }>(`/stats/heatmap?days=${d}`)
          .then((r) => r.listened_ms),
      ]);
    return { summary, tracks, artists, albums, daily, heatmap };
  }

  $effect(() => {
    let stale = false;
    load(days)
      .then((d) => {
        if (stale) return;
        data = d;
        error = "";
      })
      .catch((err) => {
        if (!stale) error = explain(err);
      });
    return () => (stale = true);
  });
</script>

{#snippet shelf(title: string, entries: TopEntry[], art: boolean)}
  <section aria-label={title}>
    <h2>{title}</h2>
    <ol class="shelf">
      {#each entries as e, i (e.uri)}
        {@const link = spotifyLink(e.uri)}
        <li class:card={!art}>
          {#if art}<div class="art">
              <Cover covers={e.covers} size="default" />
            </div>
          {:else}<div class="rank tabular" aria-hidden="true">{i + 1}</div>{/if}
          <div class="name truncate">
            {#if link}<a href={link} target="_blank" rel="noreferrer">
                {e.name}
              </a>{:else}{e.name}{/if}
          </div>
          {#if e.creators.length}
            <div class="faint truncate">{creators(e.creators)}</div>
          {/if}
          <div class="faint">
            {e.plays}
            {e.plays === 1 ? "play" : "plays"} · {duration(e.listened_ms)}
          </div>
        </li>
      {/each}
    </ol>
  </section>
{/snippet}

<div class="page">
  <div class="page-head">
    <h1>Stats</h1>
    <fieldset class="segmented">
      <legend class="sr-only">Period</legend>
      {#each Object.entries(ranges) as [value, label] (value)}
        <label>
          <input
            type="radio"
            name="range"
            value={Number(value)}
            bind:group={days}
          />{label}
        </label>
      {/each}
    </fieldset>
  </div>

  {#if error}<p class="muted" role="alert">{error}</p>{/if}
  {#if data}
    {@const s = data.summary}
    {#if s.entries === 0}
      <p class="muted">Nothing recorded in this period yet.</p>
    {:else}
      <dl class="tiles">
        <div class="card">
          <dt>Listened</dt>
          <dd>{duration(s.listened_ms)}</dd>
        </div>
        <div class="card">
          <dt>Plays</dt>
          <dd>{s.plays}</dd>
        </div>
        <div class="card">
          <dt>Played to the end</dt>
          <dd>{s.plays ? Math.round((s.completed / s.plays) * 100) : 0}%</dd>
        </div>
        <div class="card">
          <dt>Skipped</dt>
          <dd>{Math.round(s.skip_rate * 100)}%</dd>
        </div>
      </dl>
      <div class="charts">
        <DailyChart days={data.daily} />
        <Heatmap grid={data.heatmap} />
      </div>
      {#if data.tracks.length}
        {@render shelf("Top tracks", data.tracks, true)}
        {@render shelf("Top albums", data.albums, true)}
        {@render shelf("Top artists", data.artists, false)}
      {/if}
    {/if}
  {/if}
</div>

<style>
  .tiles {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(140px, 1fr));
    gap: 12px;
  }
  .tiles .card {
    padding: 14px 18px;
  }
  dt {
    color: var(--fg-1);
    font-size: 13px;
  }
  dd {
    font: 700 26px/1.2 var(--font-sans);
    letter-spacing: -0.02em;
  }
  .charts {
    display: grid;
    gap: 16px;
    grid-template-columns: minmax(0, 1fr);
  }
  section {
    display: grid;
    gap: 10px;
    grid-template-columns: minmax(0, 1fr);
  }
  .shelf {
    display: flex;
    gap: 14px;
    overflow-x: auto;
    margin: 0 calc(-1 * var(--gutter));
    padding: 2px var(--gutter) 10px;
    scroll-snap-type: x proximity;
    scroll-padding: var(--gutter);
  }
  .shelf li {
    flex: none;
    width: 148px;
    scroll-snap-align: start;
  }
  .art {
    border-radius: var(--radius-art);
    margin-bottom: 8px;
  }
  .rank {
    font: 700 26px/1.2 var(--font-sans);
    color: var(--spotlight);
  }
  .name {
    font-weight: 600;
  }
  @media (min-width: 1200px) {
    .charts {
      grid-template-columns: repeat(2, minmax(0, 1fr));
    }
  }
</style>
