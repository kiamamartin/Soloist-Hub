<script lang="ts">
  import ExternalLink from "@lucide/svelte/icons/external-link";
  import Cover from "../components/Cover.svelte";
  import LiveDot from "../components/LiveDot.svelte";
  import Modes from "../components/Modes.svelte";
  import Progress from "../components/Progress.svelte";
  import TrackRow from "../components/TrackRow.svelte";
  import Transport from "../components/Transport.svelte";
  import Volume from "../components/Volume.svelte";
  import { spotifyLink } from "../lib/format";
  import { hub } from "../lib/hub.svelte";

  const playback = $derived(hub.playback);
  const track = $derived(playback?.item);
  const context = $derived(playback?.context);
  const light = $derived(!hub.usable ? "off" : hub.playing ? "on" : "dim");
  const asleep = $derived(hub.connected && hub.device && !hub.device.is_active);
</script>

<div class="layout">
  <section class="stage" aria-label="Now playing">
    <div class="spotlight {light}" aria-hidden="true"></div>
    <header>
      <div class="phone"><LiveDot /></div>
      {#if context?.name}
        <p class="from truncate">
          Playing from
          {#if spotifyLink(context.uri)}
            <a href={spotifyLink(context.uri)} target="_blank" rel="noreferrer">
              <strong>{context.name}</strong>
            </a>
          {:else}<strong>{context.name}</strong>{/if}
        </p>
      {/if}
    </header>

    {#if track}
      <div class="art">
        <Cover
          covers={track.covers}
          size="xlarge"
          alt="Cover of {track.album ?? track.name}"
        />
      </div>

      <div class="head">
        <div class="title">
          <h1>{track.name}</h1>
          <p class="by">
            {#if track.explicit}<span class="badge" title="Explicit">
                E
              </span>{/if}
            {#each track.creators as c, i (c.uri + i)}{#if i},&nbsp;{/if}{#if spotifyLink(c.uri)}<a
                  href={spotifyLink(c.uri)}
                  target="_blank"
                  rel="noreferrer"
                >
                  {c.name}
                </a>{:else}{c.name}{/if}{/each}
          </p>
        </div>
        <Modes glass />
      </div>

      <Progress />
      <Transport size={34} />
      <Volume />
      {#if spotifyLink(track.uri)}
        <a
          class="open faint"
          href={spotifyLink(track.uri)}
          target="_blank"
          rel="noreferrer"
        >
          Open in Spotify <ExternalLink size={13} />
        </a>
      {/if}
      {#if asleep}
        <p class="hint">
          Select <strong>{hub.device?.name}</strong> in any Spotify app to play here.
        </p>
      {/if}
    {:else}
      <div class="empty">
        {#if hub.device && !hub.device.logged_in}
          <h1>Soloist is asleep</h1>
          <p class="muted">
            Select <strong>{hub.device.name}</strong> in any Spotify app to wake it
            up.
          </p>
        {:else}
          <h1>The stage is empty</h1>
          <p class="muted">Start something from any Spotify app.</p>
        {/if}
      </div>
    {/if}
  </section>

  <aside>
    <section class="card" aria-labelledby="next">
      <h2 id="next">Up next</h2>
      <ol>
        {#each hub.queue.upcoming.slice(0, 6) as entry, i (i)}
          <li><TrackRow track={entry.item} /></li>
        {:else}
          <li class="faint">Nothing queued.</li>
        {/each}
      </ol>
    </section>
    <section class="card" aria-labelledby="events">
      <h2 id="events">Live events</h2>
      <ul class="mono faint events">
        {#each hub.log.slice(0, 6) as e (e.id)}
          <li class="truncate">
            {new Date(e.at).toLocaleTimeString()}&ensp;{e.text}
          </li>
        {:else}
          <li>Waiting for something to happen…</li>
        {/each}
      </ul>
    </section>
  </aside>
</div>

<style>
  .layout {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: 32px;
  }
  .stage {
    position: relative;
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: 14px;
    width: 100%;
    max-width: 460px;
    margin: 0 auto;
  }
  /* A stage light above the cover, never over it */
  .spotlight {
    position: absolute;
    z-index: -1;
    top: -140px;
    left: 50%;
    width: 130%;
    height: 420px;
    translate: -50% 0;
    background: radial-gradient(closest-side, var(--spotlight), transparent);
    transition: opacity 0.4s var(--ease);
  }
  .on {
    opacity: 0.12;
  }
  .dim {
    opacity: 0.04;
  }
  .off {
    opacity: 0;
  }
  header {
    display: flex;
    justify-content: space-between;
    align-items: center;
    gap: 16px;
    min-height: 24px;
  }
  .from {
    font-size: 13px;
    color: var(--fg-1);
  }
  .art {
    width: 100%;
    /* Keep the controls on screen on short displays */
    max-width: min(100%, 52vh);
    min-width: 200px;
    margin: 0 auto 6px;
    border-radius: var(--radius-art);
    box-shadow: 0 18px 60px rgb(0 0 0 / 0.55);
  }
  .head {
    display: flex;
    align-items: center;
    gap: 16px;
  }
  .title {
    flex: 1;
    min-width: 0;
  }
  h1 {
    font-size: clamp(22px, 6vw, 28px);
    overflow-wrap: anywhere;
    display: -webkit-box;
    line-clamp: 2;
    -webkit-line-clamp: 2;
    -webkit-box-orient: vertical;
    overflow: hidden;
  }
  .by {
    margin-top: 2px;
    font-size: 17px;
    color: var(--fg-1);
  }
  .badge {
    padding: 0 6px;
    border-radius: 4px;
    font-size: 11px;
    vertical-align: 2px;
  }
  .open {
    justify-self: center;
    display: inline-flex;
    align-items: center;
    gap: 6px;
    min-height: 32px;
  }
  .hint {
    text-align: center;
    color: var(--fg-1);
  }
  .empty {
    display: grid;
    gap: 8px;
    place-content: center;
    text-align: center;
    min-height: 50vh;
  }
  aside {
    display: none;
  }
  aside .card {
    display: grid;
    gap: 10px;
    grid-template-columns: minmax(0, 1fr);
  }
  aside :global(.row) {
    margin: 0 -8px;
  }
  .events {
    display: grid;
    gap: 6px;
    font-size: 12px;
  }
  @media (min-width: 1024px) {
    .phone {
      display: none;
    }
    .layout {
      grid-template-columns: minmax(0, 1fr) 320px;
    }
    aside {
      display: grid;
      align-content: start;
      gap: 16px;
      grid-template-columns: minmax(0, 1fr);
    }
  }
</style>
