<script lang="ts">
  import { hub } from "../lib/hub.svelte";

  const keys = [
    ["Space", "Play or pause"],
    ["← →", "Back or forward 10 seconds"],
    ["Shift + ← →", "Previous or next track"],
    ["↑ ↓", "Volume, on the Stage"],
    ["S", "Shuffle"],
    ["R", "Repeat"],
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
  kbd {
    font: 600 13px var(--font-mono);
  }
</style>
