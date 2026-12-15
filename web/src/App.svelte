<script lang="ts">
  import Backdrop from "./components/Backdrop.svelte";
  import CommandBar from "./components/CommandBar.svelte";
  import Banner from "./components/Banner.svelte";
  import Nav from "./components/Nav.svelte";
  import PlayerPill from "./components/PlayerPill.svelte";
  import Toasts from "./components/Toasts.svelte";
  import { bar } from "./lib/bar.svelte";
  import { creators } from "./lib/format";
  import { hub } from "./lib/hub.svelte";
  import { route, views } from "./lib/route.svelte";
  import { opensBar, shortcut } from "./lib/shortcuts";
  import Access from "./views/Access.svelte";
  import Device from "./views/Device.svelte";
  import History from "./views/History.svelte";
  import Login from "./views/Login.svelte";
  import Queue from "./views/Queue.svelte";
  import Settings from "./views/Settings.svelte";
  import Stage from "./views/Stage.svelte";
  import Stats from "./views/Stats.svelte";

  const view = $derived(route.current.view);
  const track = $derived(hub.playback?.item);
  const playing = $derived(
    track ? `${track.name} by ${creators(track.creators)}` : "",
  );

  // Skipping through tracks shouldn't read every one of them out.
  let announced = $state("");
  $effect(() => {
    const text = playing;
    const timer = setTimeout(() => (announced = text), 1000);
    return () => clearTimeout(timer);
  });

  $effect(() => {
    document.title =
      hub.session && playing && hub.playing
        ? `${playing} · soloist-hub`
        : "soloist-hub";
  });
  $effect(() => {
    void view;
    window.scrollTo(0, 0);
  });
</script>

<svelte:window
  onkeydown={(e) => {
    if (!hub.session) return;
    if (opensBar(e)) {
      e.preventDefault();
      bar.open = true;
    } else shortcut(e, hub, view === "stage");
  }}
/>

<Toasts />
{#if hub.session === null}
  <Login />
{:else if hub.session}
  <Backdrop strong={view === "stage"} />
  <Nav />
  <CommandBar />
  <main class:stage={view === "stage"} aria-label={views[view]}>
    {#if !hub.can("read")}
      <div class="page">
        <h1>No read access</h1>
        <p class="muted">
          This key can't see playback, and the dashboard needs that. Log in with
          a key that has the <code>read</code> scope.
        </p>
        <div>
          <button class="btn" onclick={() => hub.logout()}>Log out</button>
        </div>
      </div>
    {:else}
      <Banner />
      {#if view === "queue"}<Queue />
      {:else if view === "stats"}<Stats />
      {:else if view === "history"}<History />
      {:else if view === "device"}<Device />
      {:else if view === "access"}<Access />
      {:else if view === "settings"}<Settings />
      {:else if view === "more"}
        <div class="page">
          <h1>More</h1>
          <Nav list />
        </div>
      {:else}<Stage />{/if}
    {/if}
  </main>
  {#if view !== "stage" && hub.can("read")}<PlayerPill />{/if}
  <p class="sr-only" aria-live="polite">{announced}</p>
{:else}
  <main class="loading" aria-busy="true">
    <p class="muted" role="status">Connecting to the hub…</p>
  </main>
{/if}

<style>
  main {
    padding: calc(20px + env(safe-area-inset-top)) var(--gutter)
      calc(160px + env(safe-area-inset-bottom));
    max-width: 1280px;
    overflow-x: clip; /* the stage light is wider than a phone */
  }
  main.stage {
    padding-bottom: calc(96px + env(safe-area-inset-bottom));
  }
  .loading {
    display: grid;
    place-items: center;
    min-height: 100dvh;
    max-width: none;
  }
  @media (min-width: 1024px) {
    main:not(.loading) {
      margin-left: var(--sidebar);
      padding-top: 32px;
      padding-bottom: 120px;
    }
    main.stage {
      padding-bottom: 32px;
    }
  }
</style>
