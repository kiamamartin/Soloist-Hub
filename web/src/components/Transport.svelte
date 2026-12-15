<script lang="ts">
  import FastForward from "@lucide/svelte/icons/fast-forward";
  import Pause from "@lucide/svelte/icons/pause";
  import Play from "@lucide/svelte/icons/play";
  import Rewind from "@lucide/svelte/icons/rewind";
  import { hub } from "../lib/hub.svelte";

  let { size = 22, skip = true }: { size?: number; skip?: boolean } = $props();

  const off = $derived(
    !hub.usable || !hub.playback?.item || !hub.can("control"),
  );
</script>

<div class="transport" style:--size="{size * 2}px">
  {#if skip}
    <button
      class="icon"
      class:waiting={hub.pending === "skip_prev"}
      aria-label="Previous"
      disabled={off}
      onclick={hub.previous}
    >
      <Rewind {size} fill="currentColor" strokeWidth={1.5} />
    </button>
  {/if}
  <button
    class="icon play"
    aria-label={hub.playing ? "Pause" : "Play"}
    disabled={off}
    onclick={() => hub.togglePlay()}
  >
    {#if hub.playing}
      <Pause size={size * 1.35} fill="currentColor" strokeWidth={1} />
    {:else}
      <Play size={size * 1.35} fill="currentColor" strokeWidth={1} />
    {/if}
  </button>
  {#if skip}
    <button
      class="icon"
      class:waiting={hub.pending === "skip_next"}
      aria-label="Next"
      disabled={off}
      onclick={hub.next}
    >
      <FastForward {size} fill="currentColor" strokeWidth={1.5} />
    </button>
  {/if}
</div>

<style>
  .transport {
    display: flex;
    align-items: center;
    justify-content: center;
    gap: calc(var(--size) / 4);
  }
  .icon {
    width: max(44px, var(--size));
    height: max(44px, var(--size));
  }
  .waiting {
    animation: pulse 0.7s ease-in-out infinite alternate;
  }
  @keyframes pulse {
    to {
      opacity: 0.35;
    }
  }
</style>
