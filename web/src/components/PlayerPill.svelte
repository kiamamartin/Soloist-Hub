<script lang="ts">
  // The floating player on every view but the Stage.
  import { creators } from "../lib/format";
  import { hub } from "../lib/hub.svelte";
  import Cover from "./Cover.svelte";
  import Modes from "./Modes.svelte";
  import Progress from "./Progress.svelte";
  import Transport from "./Transport.svelte";
  import Volume from "./Volume.svelte";

  const track = $derived(hub.playback?.item);
</script>

<section class="pill" aria-label="Player">
  <div class="transport"><Transport size={18} /></div>
  <a class="now" href="#/stage">
    <span class="sr-only">Open the Stage:</span>
    <span class="art"><Cover covers={track?.covers} /></span>
    <span class="text">
      <span class="name truncate">{track?.name ?? "Nothing playing"}</span>
      <span class="faint truncate">{creators(track?.creators ?? [])}</span>
    </span>
  </a>
  <div class="wide progress"><Progress inline /></div>
  <div class="wide"><Modes /></div>
  <div class="wide volume"><Volume /></div>
</section>

<style>
  .pill {
    position: fixed;
    z-index: 5;
    left: 12px;
    right: 12px;
    bottom: calc(76px + env(safe-area-inset-bottom));
    display: flex;
    align-items: center;
    gap: 12px;
    padding: 6px 10px 6px 8px;
    border: 1px solid var(--hairline);
    border-radius: var(--radius-pill);
    background: var(--chrome);
    backdrop-filter: var(--blur);
    box-shadow: 0 8px 32px rgb(0 0 0 / 0.4);
  }
  .now {
    order: -1;
    display: flex;
    align-items: center;
    gap: 10px;
    flex: 1;
    min-width: 0;
    padding: 2px;
    border-radius: var(--radius-pill);
  }
  .now:hover {
    text-decoration: none;
  }
  .art {
    width: 42px;
    flex: none;
    border-radius: 8px;
    margin-left: 8px;
  }
  .text {
    display: grid;
    min-width: 0;
  }
  .name {
    font-weight: 600;
    font-size: 14px;
  }
  .text .faint {
    font-size: 12px;
  }
  .wide {
    display: none;
  }
  @media (min-width: 1024px) {
    .pill {
      left: calc(var(--sidebar) + var(--gutter));
      right: var(--gutter);
      bottom: 20px;
      padding: 6px 22px 6px 14px;
    }
    .now {
      order: 0;
      flex: 0 1 220px;
    }
    .wide {
      display: block;
    }
    .progress {
      flex: 1 1 200px;
    }
    .volume {
      flex: 0 1 160px;
    }
  }
</style>
