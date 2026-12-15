<script lang="ts">
  import { clock } from "../lib/format";
  import { hub } from "../lib/hub.svelte";
  import Slider from "./Slider.svelte";

  let { inline = false }: { inline?: boolean } = $props();

  let now = $state(0);
  let dragging = $state<number | null>(null);

  const total = $derived(hub.playback?.item?.duration_ms ?? 0);
  const shown = $derived(dragging ?? now);

  // Interpolated between Soloist's position anchors; nothing is polled.
  $effect(() => {
    now = hub.position();
    if (!hub.playing || !hub.usable) return;
    let frame = requestAnimationFrame(function tick() {
      now = hub.position();
      frame = requestAnimationFrame(tick);
    });
    return () => cancelAnimationFrame(frame);
  });

  async function seek(ms: number) {
    dragging = ms; // hold the bar until Soloist answers
    await hub.seek(ms);
    dragging = null;
  }
</script>

<div class="progress tabular" class:inline>
  <Slider
    value={shown}
    max={total}
    step={1000}
    label="Position"
    text="{clock(shown)} of {clock(total)}"
    disabled={!hub.usable || !total || !hub.can("control")}
    oninput={(v) => (dragging = v)}
    onchange={seek}
  />
  <span class="time">{clock(shown)}</span>
  <span class="time left">-{clock(total - shown)}</span>
</div>

<style>
  .progress {
    display: grid;
    grid-template-columns: 1fr 1fr;
  }
  .progress :global(.slider) {
    grid-column: 1 / -1;
  }
  .time {
    font-size: 12px;
    font-weight: 600;
    color: var(--fg-1);
  }
  .left {
    text-align: right;
  }
  .inline {
    grid-template-columns: 44px 1fr 48px;
    align-items: center;
    gap: 8px;
  }
  .inline :global(.slider) {
    grid-column: 2;
    grid-row: 1;
  }
  .inline .time {
    grid-row: 1;
    text-align: right;
  }
  .inline .left {
    grid-column: 3;
    text-align: left;
  }
</style>
