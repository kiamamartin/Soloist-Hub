<script lang="ts">
  import type { Snippet } from "svelte";
  import type { Track } from "../lib/api";
  import { creators, spotifyLink } from "../lib/format";
  import Cover from "./Cover.svelte";

  let {
    track,
    current = false,
    meta,
  }: { track: Track | null; current?: boolean; meta?: Snippet } = $props();

  const link = $derived(spotifyLink(track?.uri));
</script>

<div class="row" class:current>
  <div class="art"><Cover covers={track?.covers} /></div>
  <div class="text">
    <div class="name truncate">
      {#if link}
        <a href={link} target="_blank" rel="noreferrer">{track?.name}</a>
      {:else}
        {track?.name ?? "Unknown"}
      {/if}
    </div>
    <div class="faint truncate">
      {#if track?.explicit}<span class="badge" title="Explicit">E</span>{/if}
      {creators(track?.creators ?? [])}
    </div>
  </div>
  {#if meta}<div class="meta faint tabular">{@render meta()}</div>{/if}
</div>

<style>
  .row {
    display: flex;
    align-items: center;
    gap: 12px;
    padding: 8px;
    border-radius: 12px;
  }
  .current {
    background: var(--glass);
  }
  @media (hover: hover) {
    .row:hover {
      background: var(--glass);
    }
  }
  .art {
    width: 44px;
    flex: none;
    border-radius: 6px;
  }
  .text {
    flex: 1;
    min-width: 0;
  }
  .name {
    font-weight: 600;
  }
  .current .name {
    color: var(--accent);
  }
  .meta {
    display: flex;
    flex-wrap: wrap;
    justify-content: flex-end;
    align-items: center;
    gap: 4px 8px;
    flex: none;
    max-width: 45%;
  }
  .text .badge {
    padding: 0 5px;
    border-radius: 4px;
    font-size: 10px;
  }
</style>
