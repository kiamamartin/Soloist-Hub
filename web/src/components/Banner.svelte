<script lang="ts">
  import TriangleAlert from "@lucide/svelte/icons/triangle-alert";
  import { daysLeft } from "../lib/format";
  import { hub } from "../lib/hub.svelte";
  import { toasts } from "../lib/toast.svelte";

  const check = "systemctl --user status soloist";
  const build = $derived(hub.status?.soloist.build);
  const days = $derived(build ? daysLeft(build.expires_at) : 0);

  async function copy() {
    await navigator.clipboard.writeText(check);
    toasts.show("Copied.");
  }
</script>

{#if hub.live && !hub.connected}
  <div class="banner bad" role="alert">
    <TriangleAlert size={18} aria-hidden="true" />
    <p>Soloist isn't reachable. Is the service running?</p>
    <button class="btn small" onclick={copy}>Copy check command</button>
  </div>
{/if}
{#if build && build.level !== "ok"}
  <div class="banner" class:bad={build.level !== "warning"} role="status">
    <TriangleAlert size={18} aria-hidden="true" />
    <p>
      {build.level === "expired"
        ? "This Soloist build has expired and won't start again."
        : `This Soloist build expires in ${days} ${days === 1 ? "day" : "days"}.`}
    </p>
    <a
      class="btn small"
      href="https://developer.spotify.com/documentation/soloist"
      target="_blank"
      rel="noreferrer"
    >
      Get a new build
    </a>
  </div>
{/if}

<style>
  .banner {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 10px;
    padding: 10px 14px;
    margin-bottom: 16px;
    border-radius: var(--radius-card);
    border: 1px solid var(--warn);
    background: rgb(255 176 32 / 0.12);
  }
  .bad {
    border-color: var(--danger);
    background: rgb(255 77 94 / 0.14);
  }
  p {
    flex: 1 1 200px;
  }
</style>
