<script lang="ts">
  import ListPlus from "@lucide/svelte/icons/list-plus";
  import Play from "@lucide/svelte/icons/play";
  import {
    explain,
    type Intent,
    type SearchResults,
    type Track,
  } from "../lib/api";
  import { bar } from "../lib/bar.svelte";
  import { hub } from "../lib/hub.svelte";
  import { toasts } from "../lib/toast.svelte";
  import TrackRow from "./TrackRow.svelte";

  let dialog: HTMLDialogElement;
  let input: HTMLInputElement;
  let text = $state("");
  let busy = $state(false);
  let message = $state("");
  let results = $state.raw<SearchResults | null>(null);

  $effect(() => {
    if (!bar.open) return dialog.close();
    dialog.showModal();
    input.select();
  });

  const tracks = $derived.by(() => {
    if (!results) return [];
    const { best, items } = results;
    return best ? [best, ...items.filter((t) => t.uri !== best.uri)] : items;
  });
  const canSearch = $derived(
    hub.can("search") && (hub.status?.search.connected ?? false),
  );

  async function run(e: SubmitEvent) {
    e.preventDefault();
    if (busy || !text.trim()) return;
    busy = true;
    message = "";
    try {
      show(await hub.ask(text));
    } catch (err) {
      results = null;
      message = explain(err);
    } finally {
      busy = false;
    }
  }

  function show(answer: Intent) {
    results = answer.results ?? null;
    if (answer.results) {
      message = tracks.length ? "" : "Spotify found nothing for that.";
      return;
    }
    if (answer.action === "now") {
      const t = answer.item;
      message = t
        ? `${t.name} by ${t.creators.map((c) => c.name).join(", ")}`
        : "Nothing is playing.";
      return;
    }
    text = "";
    bar.open = false; // a toast would be hidden behind the dialog
    if (!answer.command?.confirmed)
      toasts.show("Soloist didn't confirm that. It may not have worked.");
    else if (answer.item)
      toasts.show(
        `${answer.action === "queue" ? "Queued" : "Playing"} ${answer.item.name}`,
      );
  }

  async function play(t: Track) {
    bar.open = false;
    await hub.command("play", { uri: t.uri });
  }

  async function queue(t: Track) {
    if (await hub.command("add_to_queue", { uri: t.uri }))
      message = `Queued ${t.name}`;
    else bar.open = false; // the command explained itself in a toast
  }
</script>

<dialog
  bind:this={dialog}
  onclose={() => {
    // This event arrives late; by then the bar may be open again.
    if (!dialog.open) bar.open = false;
  }}
  onclick={(e) => {
    if (e.target === dialog) bar.open = false;
  }}
  aria-label="Search and commands"
>
  <div class="body">
    <form onsubmit={run}>
      <!-- 16 px, or phones zoom in -->
      <input
        bind:this={input}
        bind:value={text}
        aria-label="Search or type a command"
        placeholder={canSearch ? "Play, queue or search…" : "next, volume 30…"}
        maxlength="200"
        autocomplete="off"
        autocapitalize="off"
        spellcheck="false"
        enterkeyhint="go"
      />
      <button class="btn" type="button" onclick={() => (bar.open = false)}>
        Close
      </button>
    </form>
    <p class="muted message" role="status">{busy ? "Working…" : message}</p>

    {#if tracks.length}
      <ul aria-label="Results">
        {#each tracks as t (t.uri)}
          <li>
            <TrackRow track={t}>
              {#snippet meta()}
                {#if t.entity_type !== "track"}<span class="badge type">
                    {t.entity_type}
                  </span>{/if}
                {#if hub.can("control")}
                  {#if t.entity_type === "track"}
                    <button
                      class="icon"
                      aria-label="Add {t.name} to the queue"
                      disabled={!hub.usable}
                      onclick={() => queue(t)}
                    >
                      <ListPlus size={20} />
                    </button>
                  {/if}
                  <button
                    class="icon"
                    aria-label="Play {t.name}"
                    disabled={!hub.usable}
                    onclick={() => play(t)}
                  >
                    <Play size={20} fill="currentColor" />
                  </button>
                {/if}
              {/snippet}
            </TrackRow>
          </li>
        {/each}
      </ul>
    {:else if !message && !busy}
      <p class="faint">
        {#if canSearch}
          Try <kbd>play album …</kbd>, <kbd>queue …</kbd>, or just a name to
          search.
        {:else if hub.can("search")}
          To search, connect Spotify under
          <a href="#/settings" onclick={() => (bar.open = false)}>Settings</a>.
        {:else}
          Your access key can't search, but commands work.
        {/if}
        Commands: <kbd>next</kbd>, <kbd>back</kbd>, <kbd>pause</kbd>,
        <kbd>volume 30</kbd>, <kbd>shuffle on</kbd>, <kbd>repeat off</kbd>,
        <kbd>what's playing</kbd>.
      </p>
    {/if}
  </div>
</dialog>

<style>
  dialog {
    width: min(640px, calc(100vw - 24px));
    max-height: min(680px, calc(100dvh - 24px));
    margin: 12px auto auto;
    padding: 0;
    border: 1px solid var(--hairline);
    border-radius: 24px;
    background: var(--bg-2);
    color: var(--fg-0);
  }
  dialog::backdrop {
    background: rgb(0 0 0 / 0.6);
  }
  .body {
    display: grid;
    gap: 10px;
    padding: 16px;
    grid-template-columns: minmax(0, 1fr);
  }
  form {
    display: flex;
    gap: 8px;
  }
  input {
    font-size: 16px;
  }
  .message:empty {
    display: none;
  }
  .type {
    text-transform: capitalize;
  }
  .faint {
    line-height: 1.9;
  }
  .faint a {
    text-decoration: underline;
  }
  kbd {
    padding: 2px 6px;
    border-radius: 6px;
    background: var(--glass-strong);
    font: 12px var(--font-mono);
    color: var(--fg-0);
    white-space: nowrap;
  }
  @media (min-width: 1024px) {
    dialog {
      margin-top: 12vh;
      max-height: 70vh;
    }
  }
</style>
