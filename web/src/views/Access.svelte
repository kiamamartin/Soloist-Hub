<script lang="ts">
  import { onMount } from "svelte";
  import QR from "../components/QR.svelte";
  import {
    api,
    explain,
    type AuditEntry,
    type ClientCert,
    type PairingCode,
    type SessionInfo,
    type Token,
  } from "../lib/api";
  import { ago, dateTime } from "../lib/format";
  import { hub } from "../lib/hub.svelte";
  import { toasts } from "../lib/toast.svelte";

  const scopes = {
    read: "See playback, history and stats",
    control: "Play, pause, skip, seek, queue",
    volume: "Change the volume, up to the ceiling",
    search: "Search Spotify from the hub",
    admin: "Manage access; other devices also need a client certificate",
  };

  let tokens = $state.raw<Token[]>([]);
  let sessions = $state.raw<SessionInfo[]>([]);
  let certs = $state.raw<ClientCert[]>([]);
  let audit = $state.raw<AuditEntry[]>([]);
  let filter = $state("");

  let kind = $state<"pair" | "token">("pair");
  let name = $state("");
  let picked = $state<string[]>(["read", "control"]);
  let expires = $state(0);
  let busy = $state(false);
  let pairing = $state.raw<PairingCode | null>(null);
  let secret = $state("");
  let host = $state("");
  let clock = $state(Date.now());
  let dialog: HTMLDialogElement;

  const admin = $derived(hub.can("admin"));
  const left = $derived(
    pairing ? Math.max(0, Date.parse(pairing.expires_at) - clock) : 0,
  );
  const link = $derived(
    pairing && host
      ? `https://${host.includes(":") ? `[${host}]` : host}:${location.port || 443}/#/pair/${pairing.code}`
      : "",
  );
  const shownAudit = $derived(
    audit.filter((e) =>
      [e.actor, e.action, e.target, e.result, e.ip]
        .join(" ")
        .toLowerCase()
        .includes(filter.trim().toLowerCase()),
    ),
  );

  async function load() {
    try {
      const [t, s, c, a] = await Promise.all([
        api.get<{ tokens: Token[] }>("/admin/tokens"),
        api.get<{ sessions: SessionInfo[] }>("/admin/sessions"),
        api.get<{ certs: ClientCert[] }>("/admin/certs"),
        api.get<{ entries: AuditEntry[] }>("/admin/audit?limit=200"),
      ]);
      tokens = t.tokens.filter((x) => !x.revoked_at);
      sessions = s.sessions;
      certs = c.certs.filter((x) => !x.revoked_at);
      audit = a.entries;
    } catch (err) {
      toasts.show(explain(err), true);
    }
  }

  onMount(() => {
    if (admin) void load();
    const timer = setInterval(() => (clock = Date.now()), 1000);
    return () => clearInterval(timer);
  });

  async function create(e: SubmitEvent) {
    e.preventDefault();
    busy = true;
    try {
      const body = { name: name.trim(), scopes: picked.join(",") };
      if (kind === "pair") {
        pairing = await api.post<PairingCode>("/admin/pairing-codes", body);
        host = pairing.hosts[0] ?? "";
        clock = Date.now();
      } else {
        const t = await api.post<Token>("/admin/tokens", {
          ...body,
          expires_in_days: expires,
        });
        secret = t.secret ?? "";
        tokens = [...tokens, { ...t, secret: "" }];
      }
      dialog.showModal();
    } catch (err) {
      toasts.show(explain(err), true);
    } finally {
      busy = false;
    }
  }

  function closed() {
    secret = "";
    pairing = null;
    name = "";
  }

  // Lists are updated here rather than reloaded, to stay well within the
  // admin rate limit.
  async function revoke(t: Token) {
    if (!confirm(`Revoke "${t.name}"? Everything using it is logged out.`))
      return;
    if (!(await remove(`/admin/tokens/${t.id}`))) return;
    tokens = tokens.filter((x) => x.id !== t.id);
    sessions = sessions.filter((x) => x.token_id !== t.id);
  }

  async function logOut(s: SessionInfo) {
    if (!confirm(`Log out "${s.name}"?`)) return;
    if (await remove(`/admin/sessions/${s.id}`))
      sessions = sessions.filter((x) => x.id !== s.id);
  }

  async function revokeCert(c: ClientCert) {
    if (!confirm(`Revoke the certificate "${c.name}"?`)) return;
    if (await remove(`/admin/certs/${c.id}`))
      certs = certs.filter((x) => x.id !== c.id);
  }

  async function remove(path: string): Promise<boolean> {
    try {
      await api.delete(path);
      return true;
    } catch (err) {
      toasts.show(explain(err), true);
      return false;
    }
  }

  async function copy(text: string) {
    await navigator.clipboard.writeText(text);
    toasts.show("Copied.");
  }
</script>

<div class="page">
  <div class="page-head">
    <h1>Access</h1>
    {#if admin}<button class="btn small" onclick={load}>Refresh</button>{/if}
  </div>
  {#if !admin}
    <p class="muted">
      Managing access needs a key with the <code>admin</code> scope, and on any other
      machine than the hub's also a client certificate.
    </p>
  {:else}
    <form class="card" onsubmit={create}>
      <h2>Let something in</h2>
      <fieldset class="segmented">
        <legend class="sr-only">Kind of access</legend>
        <label>
          <input type="radio" name="kind" value="pair" bind:group={kind} />Phone
          or browser
        </label>
        <label>
          <input
            type="radio"
            name="kind"
            value="token"
            bind:group={kind}
          />Script
        </label>
      </fieldset>
      <p class="faint">
        {kind === "pair"
          ? "Makes a code that works once, for 5 minutes."
          : "Makes an API token. You see it once."}
      </p>
      <label class="field">
        Name
        <input
          required
          maxlength="64"
          placeholder={kind === "pair" ? "My phone" : "Backup script"}
          autocomplete="off"
          bind:value={name}
        />
      </label>
      <fieldset class="scopes">
        <legend>May</legend>
        {#each Object.entries(scopes) as [scope, what] (scope)}
          <label>
            <input type="checkbox" value={scope} bind:group={picked} />
            <span>
              <strong>{scope}</strong> <span class="faint">{what}</span>
            </span>
          </label>
        {/each}
      </fieldset>
      {#if kind === "token"}
        <label class="field">
          Expires
          <select bind:value={expires}>
            <option value={0}>Never</option>
            <option value={30}>In 30 days</option>
            <option value={365}>In a year</option>
          </select>
        </label>
      {/if}
      <button class="btn primary" disabled={busy || !picked.length}>
        {kind === "pair" ? "Create code" : "Create token"}
      </button>
    </form>

    <section class="card">
      <h2>Keys</h2>
      <div class="table-wrap">
        <table class="data">
          <thead>
            <tr>
              <th>Name</th><th>Scopes</th><th>Last used</th><th>Expires</th><th>
                <span class="sr-only">Actions</span>
              </th>
            </tr>
          </thead>
          <tbody>
            {#each tokens as t (t.id)}
              <tr>
                <td><strong>{t.name}</strong></td>
                <td>
                  {#each t.scopes.split(/[ ,]+/) as s (s)}<span class="badge">
                      {s}
                    </span>
                  {/each}
                </td>
                <td>{t.last_used_at ? ago(t.last_used_at) : "Never"}</td>
                <td>{t.expires_at ? dateTime(t.expires_at) : "Never"}</td>
                <td>
                  <button
                    class="btn small danger"
                    aria-label="Revoke {t.name}"
                    onclick={() => revoke(t)}
                  >
                    Revoke
                  </button>
                </td>
              </tr>
            {/each}
          </tbody>
        </table>
      </div>
    </section>

    <section class="card">
      <h2>Logged-in browsers</h2>
      <div class="table-wrap">
        <table class="data">
          <thead>
            <tr>
              <th>Key</th><th>Browser</th><th>Address</th><th>Last seen</th><th>
                <span class="sr-only">Actions</span>
              </th>
            </tr>
          </thead>
          <tbody>
            {#each sessions as s (s.id)}
              <tr>
                <td><strong>{s.name}</strong></td>
                <td class="agent truncate" title={s.user_agent}>
                  {s.user_agent}
                </td>
                <td class="mono">{s.ip}</td>
                <td>{ago(s.last_seen_at)}</td>
                <td>
                  {#if s.current}<span class="badge">This one</span>
                  {:else}<button
                      class="btn small danger"
                      aria-label="Log out {s.name}"
                      onclick={() => logOut(s)}
                    >
                      Log out
                    </button>{/if}
                </td>
              </tr>
            {/each}
          </tbody>
        </table>
      </div>
    </section>

    <section class="card">
      <h2>Client certificates</h2>
      <p class="muted">
        Another device needs one, besides its key, to use <code>admin</code>.
        Make it on the hub's machine:
        <code>soloist-hub cert issue --name phone</code>
      </p>
      {#if certs.length}
        <div class="table-wrap">
          <table class="data">
            <thead>
              <tr>
                <th>Name</th><th>Made</th><th>Expires</th><th>
                  <span class="sr-only">Actions</span>
                </th>
              </tr>
            </thead>
            <tbody>
              {#each certs as c (c.id)}
                <tr>
                  <td><strong>{c.name}</strong></td>
                  <td>{dateTime(c.created_at)}</td>
                  <td>{dateTime(c.expires_at)}</td>
                  <td>
                    <button
                      class="btn small danger"
                      aria-label="Revoke certificate {c.name}"
                      onclick={() => revokeCert(c)}
                    >
                      Revoke
                    </button>
                  </td>
                </tr>
              {/each}
            </tbody>
          </table>
        </div>
      {/if}
    </section>

    <section class="card">
      <div class="page-head">
        <h2>Audit log</h2>
        <input
          class="filter"
          type="search"
          placeholder="Filter"
          aria-label="Filter the audit log"
          bind:value={filter}
        />
      </div>
      <!-- svelte-ignore a11y_no_noninteractive_tabindex (scrolls by keyboard) -->
      <div
        class="table-wrap audit"
        tabindex="0"
        role="region"
        aria-label="Audit log entries"
      >
        <table class="data">
          <thead>
            <tr>
              <th>Time</th><th>Who</th><th>Action</th><th>Result</th><th>
                Address
              </th>
            </tr>
          </thead>
          <tbody class="mono">
            {#each shownAudit as e (e.id)}
              <tr>
                <td class="nowrap">{dateTime(e.at)}</td>
                <td>{e.actor || e.actor_kind}</td>
                <td>{e.action} {e.target} {e.args === "null" ? "" : e.args}</td>
                <td class:refused={e.result !== "ok"}>{e.result}</td>
                <td>{e.ip}</td>
              </tr>
            {/each}
          </tbody>
        </table>
      </div>
      <p class="faint">The latest {audit.length} entries.</p>
    </section>
  {/if}
</div>

<dialog bind:this={dialog} onclose={closed} aria-labelledby="made">
  {#if secret}
    <h2 id="made">Your token</h2>
    <p class="muted">Copy it now. The hub can't show it again.</p>
    <code class="mono secret">{secret}</code>
    <button class="btn" onclick={() => copy(secret)}>Copy</button>
  {:else if pairing}
    <h2 id="made">Pairing code</h2>
    <p class="code mono">{pairing.code}</p>
    <p class="muted tabular" role="timer">
      {left > 0
        ? `Works once, for another ${Math.floor(left / 60000)}:${String(Math.floor(left / 1000) % 60).padStart(2, "0")}`
        : "Expired. Create a new one."}
    </p>
    {#if link}
      {#if pairing.hosts.length > 1}
        <label class="field">
          Address the phone uses
          <select bind:value={host}>
            {#each pairing.hosts as h (h)}<option>{h}</option>{/each}
          </select>
        </label>
      {/if}
      <QR text={link} label="QR code that opens the pairing page" />
      <p class="faint">
        Scan it, or open the dashboard and type the code. The phone needs the
        hub's CA certificate installed first.
      </p>
    {:else}
      <p class="faint">
        Type it on the login page. The hub has no address other devices can use
        yet; set <code>listen</code> and <code>allowed_hosts</code> in its config
        first.
      </p>
    {/if}
  {/if}
  <button class="btn primary" onclick={() => dialog.close()}>Done</button>
</dialog>

<style>
  form,
  section {
    display: grid;
    gap: 14px;
    grid-template-columns: minmax(0, 1fr);
    justify-items: start;
  }
  .table-wrap {
    width: 100%;
  }
  .field {
    display: grid;
    gap: 6px;
    width: 100%;
    max-width: 360px;
    font-weight: 600;
  }
  .scopes {
    border: 0;
    margin: 0;
    padding: 0;
    display: grid;
    gap: 2px;
  }
  .scopes legend {
    font-weight: 600;
    padding: 0 0 4px;
  }
  .scopes label {
    display: flex;
    align-items: center;
    gap: 12px;
    min-height: 40px;
  }
  .scopes input {
    flex: none;
  }
  .agent {
    max-width: 220px;
  }
  .filter {
    max-width: 220px;
  }
  section .page-head {
    width: 100%;
  }
  .audit {
    max-height: 420px;
    overflow: auto;
  }
  .audit td {
    font-size: 12px;
    overflow-wrap: anywhere;
  }
  .nowrap {
    white-space: nowrap;
  }
  .refused {
    color: var(--danger);
  }
  dialog {
    width: min(420px, calc(100vw - 32px));
    padding: 24px;
    border: 1px solid var(--hairline);
    border-radius: 24px;
    background: var(--bg-2);
    color: var(--fg-0);
    text-align: center;
  }
  dialog[open] {
    display: grid;
    gap: 14px;
    justify-items: center;
  }
  dialog::backdrop {
    background: rgb(0 0 0 / 0.6);
  }
  dialog .btn.primary {
    width: 100%;
  }
  .secret {
    padding: 12px;
    border-radius: var(--radius-input);
    background: var(--bg-0);
    overflow-wrap: anywhere;
    user-select: all;
  }
  .code {
    font-size: 32px;
    letter-spacing: 0.06em;
    user-select: all;
  }
</style>
