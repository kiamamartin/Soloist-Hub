<script lang="ts">
  import Repeat from "@lucide/svelte/icons/repeat";
  import Repeat1 from "@lucide/svelte/icons/repeat-1";
  import Shuffle from "@lucide/svelte/icons/shuffle";
  import { hub } from "../lib/hub.svelte";

  let { glass = false }: { glass?: boolean } = $props();

  const off = $derived(!hub.usable || !hub.playback || !hub.can("control"));
  const repeat = $derived(hub.playback?.repeat || "off");
</script>

<div class="modes" class:glass>
  <button
    class="icon"
    class:on={hub.playback?.shuffle}
    aria-label="Shuffle"
    aria-pressed={hub.playback?.shuffle ?? false}
    disabled={off}
    onclick={() => hub.toggleShuffle()}
  >
    <Shuffle size={19} />
  </button>
  <button
    class="icon"
    class:on={repeat !== "off"}
    aria-label="Repeat: {repeat === 'context' ? 'all' : repeat}"
    disabled={off}
    onclick={() => hub.cycleRepeat()}
  >
    {#if repeat === "track"}<Repeat1 size={19} />{:else}<Repeat
        size={19}
      />{/if}
  </button>
</div>

<style>
  .modes {
    display: flex;
    gap: 4px;
  }
  .glass {
    gap: 10px;
  }
  .glass .icon {
    background: var(--glass-strong);
  }
  .on {
    color: var(--accent);
  }
  /* Not colour alone */
  .on::after {
    content: "";
    position: absolute;
    bottom: 5px;
    width: 4px;
    height: 4px;
    border-radius: 50%;
    background: currentColor;
  }
  .icon {
    position: relative;
  }
</style>
