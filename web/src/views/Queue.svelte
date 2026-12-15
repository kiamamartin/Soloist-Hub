<script lang="ts">
  import TrackRow from "../components/TrackRow.svelte";
  import { api, explain, type Queue } from "../lib/api";
  import { clock } from "../lib/format";
  import { hub } from "../lib/hub.svelte";

  let full = $state.raw<Queue | null>(null);
  let error = $state("");

  // The stream carries at most 10 entries; fetch the rest when they change.
  // Keyed on content, because fetching itself makes Soloist announce the queue.
  const key = $derived(
    hub.queue.upcoming.map((e) => e.item?.uri).join(" ") +
      hub.playback?.item?.uri,
  );
  $effect(() => {
    void key;
    if (!hub.usable) return;
    let stale = false;
    api
      .get<Queue>("/queue?limit=80")
      .then((q) => {
        if (stale) return;
        full = q;
        error = "";
      })
      .catch((err) => {
        if (!stale) error = explain(err);
      });
    return () => (stale = true);
  });

  const queue = $derived(full ?? hub.queue);
</script>

<div class="page">
  <h1>Queue</h1>
  {#if error}<p class="muted" role="alert">{error}</p>{/if}

  {#if queue.previous.length}
    <details class="card">
      <summary>Played before ({queue.previous.length})</summary>
      <ol>
        {#each queue.previous as entry, i (i)}
          <li><TrackRow track={entry.item} /></li>
        {/each}
      </ol>
    </details>
  {/if}

  {#if hub.playback?.item}
    <section aria-labelledby="now">
      <h2 id="now">Now</h2>
      <TrackRow track={hub.playback.item} current />
    </section>
  {/if}

  <section aria-labelledby="next">
    <h2 id="next">Up next</h2>
    <ol>
      {#each queue.upcoming as entry, i (i)}
        <li>
          <TrackRow track={entry.item}>
            {#snippet meta()}
              {#if entry.source !== "context"}<span class="badge">
                  {entry.source}
                </span>{/if}
              {#if entry.item?.duration_ms}{clock(entry.item.duration_ms)}{/if}
            {/snippet}
          </TrackRow>
        </li>
      {:else}
        <li class="muted">Nothing queued.</li>
      {/each}
    </ol>
  </section>
  <p class="faint">
    To reorder the queue, use a Spotify app. Soloist can't do it yet.
  </p>
</div>

<style>
  section {
    display: grid;
    gap: 8px;
    grid-template-columns: minmax(0, 1fr);
  }
  section :global(.row) {
    margin: 0 -8px;
  }
  summary {
    font-weight: 600;
    cursor: pointer;
  }
  details[open] summary {
    margin-bottom: 8px;
  }
</style>
