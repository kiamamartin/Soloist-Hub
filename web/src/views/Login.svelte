<script lang="ts">
  import Mark from "../components/Mark.svelte";
  import { ApiError, explain } from "../lib/api";
  import { hub } from "../lib/hub.svelte";
  import { route } from "../lib/route.svelte";

  let credential = $state(route.pairingCode);
  let error = $state("");
  let busy = $state(false);

  async function submit(e: SubmitEvent) {
    e.preventDefault();
    busy = true;
    error = "";
    try {
      await hub.login(credential.trim());
      route.pairingCode = "";
    } catch (err) {
      error =
        err instanceof ApiError && err.status === 401
          ? "That code or token isn't valid. Codes work once, for 5 minutes."
          : explain(err);
    } finally {
      busy = false;
    }
  }
</script>

<main>
  <div class="spotlight" aria-hidden="true"></div>
  <form class="card" onsubmit={submit}>
    <Mark size={44} />
    <h1>soloist-hub</h1>
    <label for="credential">Pairing code or token</label>
    <input
      id="credential"
      class="mono"
      required
      autocomplete="off"
      autocapitalize="off"
      spellcheck="false"
      aria-describedby="help"
      aria-invalid={error !== ""}
      bind:value={credential}
    />
    {#if error}<p class="error" role="alert">{error}</p>{/if}
    <button class="btn primary" disabled={busy}>Log in</button>
    <div id="help" class="faint">
      <p>Get a code on the machine the hub runs on:</p>
      <code class="mono">
        soloist-hub pair --name phone --scopes read,control,volume
      </code>
    </div>
  </form>
</main>

<style>
  main {
    position: relative;
    display: grid;
    place-items: center;
    min-height: 100dvh;
    padding: 16px;
    overflow: hidden;
  }
  .spotlight {
    position: absolute;
    top: -260px;
    width: 900px;
    height: 640px;
    background: radial-gradient(closest-side, var(--spotlight), transparent);
    opacity: 0.16;
  }
  form {
    position: relative;
    display: grid;
    gap: 12px;
    width: min(400px, 100%);
    padding: 28px;
    border-radius: 28px;
    backdrop-filter: var(--blur);
  }
  label {
    margin-top: 8px;
    font-weight: 600;
  }
  .error {
    color: var(--danger);
  }
  code {
    display: block;
    margin-top: 6px;
    overflow-wrap: anywhere;
    color: var(--fg-1);
  }
</style>
