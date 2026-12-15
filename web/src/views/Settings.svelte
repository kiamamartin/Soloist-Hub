<script lang="ts">
  import { api, explain } from "../lib/api";
  import { dateTime } from "../lib/format";
  import { hub } from "../lib/hub.svelte";
  import { route } from "../lib/route.svelte";
  import { toasts } from "../lib/toast.svelte";

  const search = $derived(hub.status?.search);
  let busy = $state(false);

  // Spotify's login sends the browser back here with the outcome.
  $effect(() => {
    const outcome = route.current.param;
    if (!outcome) return;
    if (outcome === "connected") toasts.show("Spotify connected.");
    if (outcome === "failed")
      toasts.show("Spotify didn't connect. Try again.", true);
    location.replace("#/settings");
  });

  async function connect() {
    busy = true;
    try {
      const { url } = await api.post<{ url: string }>(
        "/admin/spotify/login",
        undefined,
      );
      location.assign(url);
    } catch (err) {
      toasts.show(explain(err), true);
      busy = false;
    }
  }

  async function disconnect() {
    if (!confirm("Disconnect Spotify? Search stops working for everyone."))
      return;
    try {
      await api.delete("/admin/spotify");
    } catch (err) {
      toasts.show(explain(err), true);
    }
    await hub.refreshStatus();
  }

  const keys = [
    ["Space", "Play or pause"],
    ["← →", "Back or forward 10 seconds"],
    ["Shift + ← →", "Previous or next track"],
    ["↑ ↓", "Volume, on the Stage"],
    ["S", "Shuffle"],
    ["R", "Repeat"],
    ["/ or Ctrl + K", "Search and commands"],
  ];
</script>

<div class="page">
  <h1>Settings</h1>
  <section class="card">
    <h2>This browser</h2>
    <dl>
      <dt>Logged in as</dt>
      <dd>{hub.session?.name}</dd>
      <dt>May</dt>
      <dd>
        {#each hub.session?.scopes ?? [] as s (s)}<span class="badge">{s}</span>
        {/each}
      </dd>
    </dl>
    <button class="btn" onclick={() => hub.logout()}>Log out</button>
  </section>

  <section class="card">
    <h2>Search</h2>
    {#if !search}
      <p class="muted">Unknown while the hub isn't reachable.</p>
    {:else if !search.configured}
      <p class="muted">
        Not set up. Search needs a free app in Spotify's developer dashboard;
        put its client ID in <code>~/.config/soloist-hub/config.toml</code> as
        <code>spotify_client_id</code> and restart the hub.
      </p>
    {:else}
      <p class="muted">
        {search.connected && search.reconnect_by
          ? `Connected to Spotify. Spotify asks you to connect again by ${dateTime(search.reconnect_by)}.`
          : "Not connected to Spotify."}
      </p>
      {#if hub.can("admin")}
        <div class="buttons">
          <button class="btn" disabled={busy} onclick={connect}>
            {search.connected ? "Connect again" : "Connect Spotify"}
          </button>
          {#if search.connected}
            <button class="btn danger" onclick={disconnect}>Disconnect</button>
          {/if}
        </div>
      {:else if !search.connected}
        <p class="faint">Connecting needs the admin scope.</p>
      {/if}
    {/if}
  </section>

  <section class="card">
    <h2>Hub</h2>
    <dl>
      <dt>Volume ceiling</dt>
      <dd>{hub.status ? `${hub.status.max_volume}%` : "–"}</dd>
      <dt>Audit log kept for</dt>
      <dd>90 days</dd>
    </dl>
    <p class="faint">
      Change the ceiling with <code>max_volume</code> in
      <code>~/.config/soloist-hub/config.toml</code>, then restart the hub. It
      can't be changed from here, so a stolen login can't raise it.
    </p>
  </section>

  <section class="card">
    <h2>Keyboard</h2>
    <dl>
      {#each keys as [key, what] (key)}
        <dt><kbd>{key}</kbd></dt>
        <dd>{what}</dd>
      {/each}
    </dl>
  </section>
</div>

<style>
  section {
    display: grid;
    gap: 14px;
    justify-items: start;
    max-width: 560px;
  }
  dl {
    display: grid;
    grid-template-columns: auto 1fr;
    gap: 10px 24px;
  }
  dt {
    color: var(--fg-1);
  }
  .buttons {
    display: flex;
    flex-wrap: wrap;
    gap: 8px;
  }
  kbd {
    font: 600 13px var(--font-mono);
  }
</style>
