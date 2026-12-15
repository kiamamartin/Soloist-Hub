<script lang="ts">
  // Soft light in the cover's colours behind the whole app.
  import { coverColors } from "../lib/color";
  import { coverURL } from "../lib/format";
  import { hub } from "../lib/hub.svelte";

  let { strong }: { strong: boolean } = $props();

  const none = Array<string>(4).fill("var(--bg-1)");
  let colors = $state.raw(none);
  const url = $derived(coverURL(hub.playback?.item?.covers, "small"));

  $effect(() => {
    let stale = false;
    const wanted = url;
    void (wanted ? coverColors(wanted) : Promise.resolve(null)).then((c) => {
      if (!stale) colors = c ?? none;
    });
    return () => (stale = true);
  });
</script>

<div class="backdrop" class:strong aria-hidden="true">
  {#each colors as color, i (i)}
    <div class="blob b{i}" style:--color={color}></div>
  {/each}
</div>

<style>
  .backdrop {
    position: fixed;
    inset: 0;
    z-index: -1;
    overflow: hidden;
    background: var(--bg-0);
  }
  .blob {
    position: absolute;
    width: 110vmax;
    height: 110vmax;
    border-radius: 50%;
    background: radial-gradient(closest-side, var(--color), transparent);
    opacity: 0.45;
    transition: opacity 0.6s var(--ease);
    animation: drift 40s ease-in-out infinite alternate;
  }
  .strong .blob {
    opacity: 1;
  }
  .b0 {
    top: -45vmax;
    left: -35vmax;
  }
  .b1 {
    top: -50vmax;
    right: -35vmax;
    animation-duration: 52s;
  }
  .b2 {
    bottom: -50vmax;
    left: -30vmax;
    animation-duration: 47s;
  }
  .b3 {
    bottom: -45vmax;
    right: -40vmax;
    animation-duration: 58s;
  }
  @keyframes drift {
    to {
      transform: translate3d(6vmax, 4vmax, 0) scale(1.12);
    }
  }
</style>
