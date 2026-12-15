<script lang="ts">
  import Music from "@lucide/svelte/icons/music";
  import type { Cover } from "../lib/api";
  import { coverURL } from "../lib/format";

  let {
    covers,
    size = "small",
    alt = "",
  }: { covers: Cover[] | undefined; size?: string; alt?: string } = $props();

  const url = $derived(coverURL(covers, size));
  let failed = $state<string | null>(null);
</script>

<!-- Shown whole and unaltered, as Spotify's guidelines ask -->
<div class="cover">
  {#if url && failed !== url}
    <img
      src={url}
      {alt}
      loading="lazy"
      decoding="async"
      onerror={() => (failed = url)}
    />
  {:else}
    <Music aria-hidden="true" />
  {/if}
</div>

<style>
  .cover {
    aspect-ratio: 1;
    width: 100%;
    display: grid;
    place-items: center;
    overflow: hidden;
    border-radius: inherit;
    background: var(--bg-2);
    color: var(--fg-2);
  }
  img {
    width: 100%;
    height: 100%;
    object-fit: contain;
    display: block;
  }
</style>
