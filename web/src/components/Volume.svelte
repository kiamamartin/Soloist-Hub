<script lang="ts">
  import Volume1 from "@lucide/svelte/icons/volume-1";
  import Volume2 from "@lucide/svelte/icons/volume-2";
  import { hub } from "../lib/hub.svelte";
  import Slider from "./Slider.svelte";

  let dragging = $state<number | null>(null);
  let timer: ReturnType<typeof setTimeout> | undefined;

  const volume = $derived(dragging ?? hub.playback?.volume ?? 0);

  function change(v: number) {
    dragging = v;
    clearTimeout(timer);
    timer = setTimeout(async () => {
      await hub.setVolume(v);
      if (dragging === v) dragging = null;
    }, 150);
  }
</script>

<div class="volume">
  <Volume1 size={18} aria-hidden="true" />
  <Slider
    value={volume}
    max={100}
    label="Volume"
    text="{volume}%"
    tick={hub.status?.max_volume}
    disabled={!hub.usable || !hub.can("volume")}
    oninput={change}
  />
  <Volume2 size={18} aria-hidden="true" />
</div>

<style>
  .volume {
    display: flex;
    align-items: center;
    gap: 12px;
    color: var(--fg-1);
  }
</style>
