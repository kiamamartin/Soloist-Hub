<script lang="ts">
  import ChartColumn from "@lucide/svelte/icons/chart-column";
  import Ellipsis from "@lucide/svelte/icons/ellipsis";
  import History from "@lucide/svelte/icons/history";
  import KeyRound from "@lucide/svelte/icons/key-round";
  import ListMusic from "@lucide/svelte/icons/list-music";
  import Search from "@lucide/svelte/icons/search";
  import Settings from "@lucide/svelte/icons/settings";
  import Speaker from "@lucide/svelte/icons/speaker";
  import Theater from "@lucide/svelte/icons/theater";
  import type { Component } from "svelte";
  import { bar } from "../lib/bar.svelte";
  import { hub } from "../lib/hub.svelte";
  import { route, views, type View } from "../lib/route.svelte";
  import LiveDot from "./LiveDot.svelte";
  import Mark from "./Mark.svelte";

  type Item = { view: View; icon: Component<{ size?: number }> };
  const main: Item[] = [
    { view: "stage", icon: Theater },
    { view: "queue", icon: ListMusic },
    { view: "stats", icon: ChartColumn },
  ];
  const rest: Item[] = [
    { view: "history", icon: History },
    { view: "device", icon: Speaker },
    { view: "access", icon: KeyRound },
    { view: "settings", icon: Settings },
  ];
  let { list = false }: { list?: boolean } = $props();

  const extra = $derived(
    rest.filter((i) => i.view !== "access" || hub.can("admin")),
  );
  const inMore = $derived(
    [...rest.map((i) => i.view), "more"].includes(route.current.view),
  );
</script>

{#snippet link(item: Item, className: string)}
  <a
    href="#/{item.view}"
    class={className}
    aria-current={route.current.view === item.view ? "page" : undefined}
  >
    <item.icon size={20} />
    <span>{views[item.view]}</span>
  </a>
{/snippet}

{#if list}
  <!-- The phone's More page -->
  <nav class="list card" aria-label="More views">
    {#each extra as item (item.view)}{@render link(item, "")}{/each}
  </nav>
{:else}
  <nav class="main" aria-label="Views">
    <div class="brand"><Mark /> soloist-hub</div>
    {#each main as item (item.view)}{@render link(item, "")}{/each}
    <button onclick={() => (bar.open = true)} aria-keyshortcuts="/ Control+K">
      <Search size={20} /><span>Search</span>
    </button>
    {#each extra as item (item.view)}{@render link(item, "wide")}{/each}
    <a href="#/more" class="narrow" aria-current={inMore ? "page" : undefined}>
      <Ellipsis size={20} /><span>More</span>
    </a>
    <div class="status"><LiveDot /></div>
  </nav>
{/if}

<style>
  a,
  button {
    display: flex;
    align-items: center;
    gap: 12px;
    color: var(--fg-1);
    font-weight: 600;
  }
  a:hover,
  button:hover {
    text-decoration: none;
    color: var(--fg-0);
  }
  a[aria-current] {
    color: var(--fg-0);
  }
  .main {
    position: fixed;
    z-index: 6;
    left: 0;
    right: 0;
    bottom: 0;
    display: flex;
    justify-content: space-around;
    padding: 6px 8px calc(6px + env(safe-area-inset-bottom));
    background: var(--chrome);
    backdrop-filter: var(--blur);
    border-top: 1px solid var(--hairline);
  }
  .main a,
  .main button {
    flex-direction: column;
    justify-content: center;
    gap: 3px;
    flex: 1;
    min-height: 52px;
    border-radius: 14px;
    font-size: 11px;
  }
  .main a[aria-current] {
    background: var(--glass-strong);
  }
  .brand,
  .status,
  .main a.wide {
    display: none;
  }
  .list {
    display: grid;
    padding: 6px;
  }
  .list a {
    min-height: 52px;
    padding: 0 12px;
    border-radius: 12px;
  }
  @media (min-width: 1024px) {
    .main {
      top: 0;
      right: auto;
      width: var(--sidebar);
      flex-direction: column;
      justify-content: flex-start;
      gap: 2px;
      padding: 22px 12px;
      background: rgb(0 0 0 / 0.25);
      border-top: 0;
      border-right: 1px solid var(--hairline);
    }
    .main a,
    .main button,
    .main a.wide {
      display: flex;
      flex-direction: row;
      justify-content: flex-start;
      flex: none;
      gap: 12px;
      min-height: 44px;
      padding: 0 12px;
      font-size: 15px;
    }
    .main a.narrow {
      display: none;
    }
    .brand {
      display: flex;
      align-items: center;
      gap: 10px;
      padding: 0 12px 18px;
      font-weight: 700;
      font-size: 17px;
    }
    .status {
      display: block;
      margin-top: auto;
      padding: 0 12px;
    }
  }
</style>
