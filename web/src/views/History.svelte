<script lang="ts">
  import TrackRow from "../components/TrackRow.svelte";
  import { api, explain, type History, type Play } from "../lib/api";
  import { clock } from "../lib/format";

  let text = $state("");
  let skipped = $state(false);
  let plays = $state.raw<Play[]>([]);
  let cursor = $state<number | undefined>();
  let loading = $state(true);
  let error = $state("");
  let generation = 0; // ignores answers to an older search

  async function load(q: string, onlySkipped: boolean, before?: number) {
    const mine = ++generation;
    loading = true;
    const params = new URLSearchParams({ limit: "50" });
    if (q) params.set("q", q);
    if (onlySkipped) params.set("skipped", "true");
    if (before) params.set("before", String(before));
    try {
      const page = await api.get<History>(`/history?${params}`);
      if (mine !== generation) return;
      plays = before ? [...plays, ...page.plays] : page.plays;
      cursor = page.next_before;
      error = "";
    } catch (err) {
      if (mine === generation) error = explain(err);
    } finally {
      if (mine === generation) loading = false;
    }
  }

  $effect(() => {
    const q = text.trim();
    const s = skipped;
    const timer = setTimeout(() => void load(q, s), q ? 300 : 0);
    return () => clearTimeout(timer);
  });

  const groups = $derived(
    Object.entries(
      Object.groupBy(plays, (p) =>
        new Date(p.started_at).toLocaleDateString(undefined, {
          weekday: "long",
          day: "numeric",
          month: "long",
        }),
      ),
    ),
  );
  const time = (iso: string) =>
    new Date(iso).toLocaleTimeString(undefined, { timeStyle: "short" });
</script>

<div class="page">
  <h1>History</h1>
  <div class="filters">
    <input
      type="search"
      placeholder="Track or artist"
      aria-label="Search history"
      maxlength="60"
      bind:value={text}
    />
    <label><input type="checkbox" bind:checked={skipped} /> Skipped only</label>
  </div>
  {#if error}<p class="muted" role="alert">{error}</p>{/if}

  {#each groups as [day, list] (day)}
    <section>
      <h2>{day}</h2>
      <ol>
        {#each list ?? [] as p (p.started_at + p.track.uri)}
          <li>
            <TrackRow track={p.track}>
              {#snippet meta()}
                {#if p.skipped}<span class="badge">Skipped</span>
                {:else if p.completed}<span class="badge">Completed</span>{/if}
                {#if p.source === "autoplay"}<span class="badge">
                    Autoplay
                  </span>{/if}
                <span>
                  {clock(p.listened_ms)} / {clock(p.track.duration_ms)}
                </span>
                <time datetime={p.started_at}>{time(p.started_at)}</time>
              {/snippet}
            </TrackRow>
          </li>
        {/each}
      </ol>
    </section>
  {:else}
    {#if !loading && !error}
      <p class="muted">
        {text || skipped ? "No matches." : "Nothing recorded yet."}
      </p>
    {/if}
  {/each}

  {#if cursor}
    <button
      class="btn"
      disabled={loading}
      onclick={() => load(text.trim(), skipped, cursor)}
    >
      Load more
    </button>
  {/if}
</div>

<style>
  .filters {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 12px 20px;
  }
  .filters input[type="search"] {
    flex: 1 1 220px;
    max-width: 420px;
    border-radius: var(--radius-pill);
    padding: 0 18px;
  }
  label {
    display: flex;
    align-items: center;
    gap: 10px;
    min-height: 44px;
  }
  section {
    display: grid;
    gap: 4px;
    grid-template-columns: minmax(0, 1fr);
  }
  section :global(.row) {
    margin: 0 -8px;
  }
  .btn {
    justify-self: center;
  }
</style>
