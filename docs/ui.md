# soloist-hub — UI

> Feels like Spotify at a glance — dark, cover-art-led, green for "go" — but it's a **control
> room**, not a music app. The Soloist touch: one spotlight, one performer, everything else
> in the wings.

## 1. Principles

1. **Now Playing is the stage.** Cover art and the current track dominate; everything else is secondary.
2. **Live, never stale.** Every value on screen comes from the SSE stream; show "reconnecting" rather than lying.
3. **Security is visible.** Who is connected, which token did what, how long until the Soloist build expires.
4. **Thumb-first.** Usable one-handed on a 360 px phone; desktop gets the extra panels.
5. **No brand impersonation.** Spotify-_esque_ styling, but no Spotify logo/wordmark as our identity, no "Spotify" in the product name. Follow Spotify's developer design & attribution guidelines for cover art and metadata (show artwork unaltered, attribute content to Spotify, link back where required).

## 2. Visual language

### Colour tokens

| Token                       | Value           | Use                                                                                   |
| --------------------------- | --------------- | ------------------------------------------------------------------------------------- |
| `--bg-0`                    | `#0B0B0C`       | app background ("the dark hall")                                                      |
| `--bg-1`                    | `#141416`       | panels when transparency is off                                                       |
| `--bg-2`                    | `#1F1F22`       | menus, dialogs, cover placeholders                                                    |
| `--glass`, `--glass-strong` | white 6 %, 12 % | frosted panels; hover, inputs                                                         |
| `--fg-0`                    | `#FFFFFF`       | primary text                                                                          |
| `--fg-1`                    | `#C4C4CA`       | secondary text                                                                        |
| `--fg-2`                    | `#A9A9B1`       | tertiary text                                                                         |
| `--accent`                  | `#1ED760`       | play, active, success (Spotify-esque green)                                           |
| `--spotlight`               | `#F5C451`       | **Soloist touch**: the spotlight — focus rings, "live" indicator, highlights in stats |
| `--warn`                    | `#FFB020`       | expiry ≤ 14 days, rate-limit                                                          |
| `--danger`                  | `#FF7A86`       | expired, auth failures, revoke                                                        |
| `--info`                    | `#7DBBFF`       | links, neutral info                                                                   |

Contrast: all text pairs ≥ 4.5:1 on their background; the green and spotlight are used for fills/icons with dark text on top, or as text only at ≥ 18 px bold.

### Dynamic theming

Each quadrant of the cover gives one colour (sampled on a small canvas). They become large, slowly drifting blobs of light behind every view, darkened until white text keeps its contrast. `prefers-reduced-motion` stops the drift; `prefers-contrast` and `prefers-reduced-transparency` replace the frosted panels with solid ones.

The artwork-led backdrop, frosted panels with hairline borders, floating player pill, filled transport icons and thick progress bar are inspired by [BitChord](https://github.com/kushagrasinghx/BitChord). Ideas only: it is GPLv3, so no code or assets were taken.

### The spotlight motif (Soloist identity)

- A soft radial glow (`--spotlight` at 8–12 % alpha) sits _above_ the cover art, as if a stage light is on the performer.
- When playback pauses, the light dims; when Soloist is disconnected, it goes out. The cover stays as it is, because artwork must be shown unaltered.
- Logo idea: a single filled circle (the spot) over a thin horizontal line (the stage). Original mark — no Spotify waves.
- Empty states use the dark stage with the light off: "The stage is empty. Start something from any Spotify app."

### Typography

- **Figtree** (self-hosted via `@fontsource/figtree`, OFL) — geometric and friendly, close in spirit to Spotify's typeface without copying it.
- **JetBrains Mono** for tokens, URIs, audit log, JSON.
- Scale: 12 / 14 / 16 / 20 / 24 / 32 / 48. Track title 24–32 bold; meta 14 regular `--fg-1`.

### Shape & motion

- Radius: 18 px cards, 10 px covers and inputs, full-round buttons and player pill.
- Motion: 150–200 ms ease-out; progress bar interpolates at 60 fps via `requestAnimationFrame` from `position_sync` anchors (no polling).
- Icons: Lucide (`@lucide/svelte`); transport icons are filled.

## 3. Layout

### Desktop (≥ 1024 px) — three-zone like Spotify

```
┌──────────┬─────────────────────────────────────────┬──────────────┐
│ Sidebar  │  Main view                              │ Right panel  │
│ ● Stage  │                                         │ Up next      │
│ ☰ Queue  │   (Now Playing / Stats / History …)     │ (queue, 10)  │
│ ▤ Stats  │                                         │              │
│ ⟲ History│                                         │ Live events  │
│ ⌂ Device │                                         │ (mini trace) │
│ 🔒 Access│                                         │              │
│ ⚙ Settings                                         │              │
├──────────┴─────────────────────────────────────────┴──────────────┤
│ Player bar: cover · title/artist · ⏮ ⏯ ⏭ · progress · 🔀 🔁 · 🔊 · device ●│
└────────────────────────────────────────────────────────────────────┘
```

### Mobile (< 768 px)

- Full-screen Now Playing (big cover, gradient, controls), bottom tab bar: Stage · Queue · Stats · More.
- The player pill floats above the tab bar on other tabs.

## 4. Views

### 4.1 Stage (Now Playing)

- Cover (xlarge), title, creators (links open in Spotify via `open.spotify.com/...`), album/show, explicit badge.
- Progress (interpolated), elapsed/total; seek by drag (sends `seek` on release only).
- Controls: prev, play/pause, next, shuffle, repeat (off/context/track cycle), volume slider (debounced 150 ms, capped by server ceiling — show the ceiling as a tick on the slider).
- Context chip: "Playing from _Playlist name_" / "Autoplay".
- Spotlight state + "live" dot (green = connected, spotlight-amber = reconnecting, grey = down).
- `Ctrl+K` / `/` opens search and commands (§4.8).

### 4.2 Queue

- Previous (collapsed) · **Now** · Up next (up to 80, fetched with `get_queue`), each row with source tag: `context` / `queue` / `autoplay`.
- Add to the queue from search (§4.8). Reorder/jump not available (Soloist limitation, upstream #37) — show a subtle tooltip instead of a dead button.

### 4.3 Stats (from the logger)

- Period: week, month or year. Tiles: time listened, plays, share played to the end, skip rate.
- Top tracks and albums (cover shelf), top artists (ranked).
- Listening heatmap: day-of-week × hour (spotlight-amber scale).
- Listening per day as bars, the highest one highlighted.
- Charts are plain HTML. The daily chart has a value readout on hover, and a table view.

### 4.4 History

- Plays grouped by day, 50 at a time: cover, title, listened/duration, time, badges (skipped, completed, autoplay). Search by track or artist; filter skipped.

### 4.5 Device & Health

- Device name, active/inactive, logged-in state, Soloist version & build date, **expiry countdown** (ring gauge: green > 14 d, warn ≤ 14, danger ≤ 3, expired).
- Connection count, events received and unreadable, hub version and uptime.
- Raw inspector: collapsible JSON of last `playback_state` (mono, copy button) — redacted where needed.

### 4.6 Access (admin)

- Tokens table: name, scopes (chips), last used, expiry, revoke.
- Create a token: the secret is shown once.
- Create a pairing code: shown with its countdown and a QR code of the login link.
- Client certificates (M6): issue, download `.p12`, revoke.
- Audit log: time, who, action, result, address; text filter.
- Active sessions: device/UA, IP, last seen, kill session.

### 4.7 Settings

- Own scopes, volume ceiling, shortcuts, log out. Search: connection state, the date Spotify ends it, and for admins connect/disconnect. Hub settings live in `config.toml`, so a stolen login can't change them.

### 4.8 Search and commands

- A native dialog, opened with `/`, `Ctrl+K` or the Search button in the navigation.
- Enter sends the line to `/api/v1/intent`; there is no search-as-you-type, which would spend Spotify's quota.
- A command closes the dialog and confirms in a toast. Errors and answers stay in it. Search results list the best match first, each with play and, for tracks, queue.
- Without a Spotify connection or the `search` scope, it says so and offers the commands that still work.

## 5. States & feedback

| State                   | UI                                                                                                                        |
| ----------------------- | ------------------------------------------------------------------------------------------------------------------------- |
| Upstream down           | Spotlight off, banner "Soloist isn't reachable — is the service running?" + `systemctl --user status soloist` copy button |
| Not logged in (Soloist) | Stage shows "Select _<device name>_ in any Spotify app to wake it up"                                                     |
| Build ≤ 14 d            | Persistent warn banner with link to official downloads page                                                               |
| Expired (exit 10)       | Danger banner on every view, with a link to the official page                                                             |
| 401                     | Redirect to pairing screen                                                                                                |
| 403                     | Toast "Your access key can't do that" (no detail leak)                                                                    |
| 429                     | Toast                                                                                                                     |
| Command pending         | Optimistic UI only for play/pause; the rest follows the confirming event. Commands pressed meanwhile are sent in order    |

## 6. Accessibility

- Full keyboard: `Space` play/pause, `←/→` seek 10 s, `Shift+←/→` prev/next, `↑/↓` volume, `S` shuffle, `R` repeat, `/` command bar.
- ARIA live region announces track changes (politely, debounced).
- Focus ring = 2 px `--spotlight` outline (the Soloist touch doubles as a11y).
- Hit targets ≥ 44 px on touch.

## 7. Tech notes

- Svelte 5 runes for stores: `playback`, `queue`, `health`, `session`; one SSE client module feeds them.
- No external fonts/CDNs at runtime; only images from `i.scdn.co` allowed by CSP.
- Built assets fingerprinted; served with long cache + `index.html` no-cache.
- No component kit: native elements, including `<dialog>`.

## 8. Not built

| Planned                                                 | Status                                                                |
| ------------------------------------------------------- | --------------------------------------------------------------------- |
| Client certificates                                     | M6                                                                    |
| CSV download in the browser                             | use `soloist-hub data export`                                         |
| Date picker, top source, completion chart, audit export | left out; add when missed                                             |
| "Dim stage" theme                                       | the browser's contrast and transparency settings are followed instead |
| Swipe up for the queue                                  | left out; the Queue tab is one tap away                               |
| Editing settings                                        | left out on purpose, see §4.7                                         |
