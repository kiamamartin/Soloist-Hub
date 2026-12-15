<script lang="ts">
  import { onMount } from "svelte";
  import { daysLeft, span } from "../lib/format";
  import { hub } from "../lib/hub.svelte";
  import { toasts } from "../lib/toast.svelte";

  onMount(() => {
    void hub.refreshStatus();
    const timer = setInterval(() => void hub.refreshStatus(), 30_000);
    return () => clearInterval(timer);
  });

  const status = $derived(hub.status);
  const build = $derived(status?.soloist.build);
  const days = $derived(build ? Math.max(0, daysLeft(build.expires_at)) : 0);
  const around = 2 * Math.PI * 42;

  const raw = $derived(
    JSON.stringify(
      { device: hub.device, playback: hub.playback, queue: hub.queue },
      null,
      2,
    ),
  );
  async function copy() {
    await navigator.clipboard.writeText(raw);
    toasts.show("Copied.");
  }
  const yes = (v: boolean | undefined) => (v ? "Yes" : "No");
</script>

<div class="page">
  <h1>Device</h1>
  <div class="grid">
    <section class="card">
      <h2>{hub.device?.name ?? "Soloist"}</h2>
      <dl>
        <dt>Connected to the hub</dt>
        <dd>{yes(hub.connected)}</dd>
        <dt>Logged in to Spotify</dt>
        <dd>{yes(hub.device?.logged_in)}</dd>
        <dt>Active device</dt>
        <dd>{yes(hub.device?.is_active)}</dd>
        <dt>Connections since start</dt>
        <dd>{status?.soloist.connections ?? "–"}</dd>
        <dt>Events received</dt>
        <dd>{status?.soloist.frames ?? "–"}</dd>
        <dt>Unknown or unreadable</dt>
        <dd>
          {status
            ? status.soloist.unknown_events + status.soloist.decode_errors
            : "–"}
        </dd>
      </dl>
      {#if hub.can("admin") && hub.device}
        <button
          class="btn"
          disabled={!hub.usable || hub.pending !== null}
          onclick={() =>
            hub.command(hub.device?.is_active ? "deactivate" : "activate")}
        >
          {hub.device.is_active ? "Stop playing here" : "Play here"}
        </button>
      {/if}
    </section>

    <section class="card">
      <h2>Soloist build</h2>
      {#if build}
        <div class="build">
          <svg
            class={build.level}
            viewBox="0 0 100 100"
            role="img"
            aria-label="{days} of 90 days left"
          >
            <circle cx="50" cy="50" r="42" />
            <circle
              class="left"
              cx="50"
              cy="50"
              r="42"
              stroke-dasharray="{(Math.min(days, 90) / 90) * around} {around}"
            />
            <text x="50" y="50">{days}</text>
            <text class="unit" x="50" y="66">days left</text>
          </svg>
          <dl>
            <dt>Version</dt>
            <dd>{build.version}</dd>
            <dt>Built</dt>
            <dd>{new Date(build.built_at).toLocaleDateString()}</dd>
            <dt>Expires</dt>
            <dd>{new Date(build.expires_at).toLocaleDateString()}</dd>
          </dl>
        </div>
      {:else}
        <p class="muted">The hub couldn't read the installed build.</p>
      {/if}
    </section>

    <section class="card">
      <h2>Hub</h2>
      <dl>
        <dt>Version</dt>
        <dd>{status?.version ?? "–"}</dd>
        <dt>Running for</dt>
        <dd>
          {status
            ? span(status.server_time_ms - Date.parse(status.started_at))
            : "–"}
        </dd>
        <dt>Event stream</dt>
        <dd>{hub.live ? "Live" : "Reconnecting"}</dd>
      </dl>
    </section>
  </div>

  <details class="card">
    <summary>Raw state</summary>
    <button class="btn small" onclick={copy}>Copy</button>
    <!-- svelte-ignore a11y_no_noninteractive_tabindex (scrolls by keyboard) -->
    <pre
      class="mono"
      tabindex="0"
      role="region"
      aria-label="Raw state">{raw}</pre>
  </details>
</div>

<style>
  .grid {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(min(100%, 280px), 1fr));
    gap: 16px;
    align-items: start;
  }
  section {
    display: grid;
    gap: 14px;
  }
  dl {
    display: grid;
    grid-template-columns: 1fr auto;
    gap: 8px 16px;
    align-content: center;
  }
  dt {
    color: var(--fg-1);
  }
  dd {
    font-weight: 600;
    text-align: right;
  }
  .build {
    display: grid;
    grid-template-columns: 110px 1fr;
    gap: 18px;
  }
  circle {
    fill: none;
    stroke: var(--glass-strong);
    stroke-width: 7;
  }
  .left {
    stroke: var(--accent);
    stroke-linecap: round;
    transform: rotate(-90deg);
    transform-origin: center;
  }
  .warning .left {
    stroke: var(--warn);
  }
  .critical .left,
  .expired .left {
    stroke: var(--danger);
  }
  text {
    fill: var(--fg-0);
    font-size: 24px;
    font-weight: 700;
    text-anchor: middle;
  }
  .unit {
    fill: var(--fg-1);
    font-size: 10px;
    font-weight: 600;
  }
  summary {
    font-weight: 600;
    cursor: pointer;
  }
  details .btn {
    margin: 12px 0;
  }
  pre {
    margin: 0;
    overflow: auto;
    max-height: 420px;
    font-size: 12px;
  }
</style>
