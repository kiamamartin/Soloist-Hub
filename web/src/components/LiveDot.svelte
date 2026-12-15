<script lang="ts">
  import { hub } from "../lib/hub.svelte";

  const state = $derived(
    !hub.live ? "reconnecting" : hub.connected ? "live" : "down",
  );
  const label = $derived(
    { live: "Live", reconnecting: "Reconnecting…", down: "Soloist is off" }[
      state
    ],
  );
</script>

<span class="live {state}" role="status">{label}</span>

<style>
  .live {
    display: inline-flex;
    align-items: center;
    gap: 8px;
    font-size: 13px;
    font-weight: 600;
    color: var(--fg-1);
  }
  .live::before {
    content: "";
    width: 8px;
    height: 8px;
    border-radius: 50%;
    background: var(--fg-2);
  }
  .live.live::before {
    background: var(--accent);
    box-shadow: 0 0 8px var(--accent);
  }
  .reconnecting::before {
    background: var(--spotlight);
  }
</style>
