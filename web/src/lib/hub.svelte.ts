// The hub as this browser sees it: who is logged in, Soloist's live state
// from the event stream, and the commands that change it.

import {
  api,
  ApiError,
  explain,
  setCSRF,
  whenUnauthorized,
  type Device,
  type Intent,
  type Playback,
  type Queue,
  type Session,
  type Snapshot,
  type Status,
} from "./api";
import { positionAt } from "./format";
import { toasts } from "./toast.svelte";

const streamEvents = [
  "snapshot",
  "playback",
  "queue",
  "volume",
  "device",
  "connection",
] as const;
type StreamEvent = (typeof streamEvents)[number];

const emptyQueue: Queue = { previous: [], upcoming: [] };
const maxVolumeStep = 20; // enforced by the hub for everyone but admins

export class Hub {
  /** undefined = not known yet, null = logged out */
  session = $state.raw<Session | null | undefined>(undefined);
  status = $state.raw<Status | null>(null);

  /** The event stream to the hub */
  live = $state(false);
  /** The hub's connection to Soloist */
  connected = $state(false);
  device = $state.raw<Device | null>(null);
  playback = $state.raw<Playback | null>(null);
  queue = $state.raw<Queue>(emptyQueue);
  log = $state.raw<{ id: number; at: number; text: string }[]>([]);

  /** The command waiting for Soloist, if any */
  pending = $state<string | null>(null);

  #source: EventSource | null = null;
  #retry: ReturnType<typeof setTimeout> | undefined;
  #failures = 0;
  #clockOffset = 0; // hub clock − ours
  #events = 0;
  #last: Promise<unknown> = Promise.resolve();

  constructor() {
    whenUnauthorized(() => this.#loggedOut());
  }

  can(scope: string): boolean {
    return this.session?.scopes.includes(scope) ?? false;
  }

  get playing(): boolean {
    return this.playback?.status === "playing";
  }

  get usable(): boolean {
    return this.live && this.connected;
  }

  /** The playback position right now. */
  position(): number {
    const p = this.playback;
    if (!p) return 0;
    return positionAt(p.position, p.item, Date.now() + this.#clockOffset);
  }

  // --- session

  async start() {
    try {
      this.#loggedIn(await api.get<Session>("/session"));
    } catch (err) {
      if (err instanceof ApiError && err.status === 401) this.#loggedOut();
      else this.#retry = setTimeout(() => void this.start(), 3000);
    }
  }

  async login(credential: string) {
    this.#loggedIn(await api.post<Session>("/session", { credential }));
  }

  async logout() {
    try {
      await api.delete("/session");
    } catch (err) {
      if (!(err instanceof ApiError && err.status === 401)) {
        toasts.show(explain(err), true);
        return;
      }
    }
    this.#loggedOut();
  }

  #loggedIn(session: Session) {
    this.session = session;
    setCSRF(session.csrf_token);
    if (!this.can("read")) return;
    void this.refreshStatus();
    this.#connect();
  }

  #loggedOut() {
    this.#disconnect();
    setCSRF("");
    this.session = null;
    this.status = this.device = this.playback = null;
    this.queue = emptyQueue;
    this.connected = false;
    this.log = [];
  }

  async refreshStatus() {
    try {
      this.status = await api.get<Status>("/status");
    } catch {
      // The banner for a lost connection covers this.
    }
  }

  // --- event stream

  #connect() {
    this.#disconnect();
    const source = new EventSource("/api/v1/events");
    this.#source = source;
    for (const name of streamEvents)
      source.addEventListener(name, (e: MessageEvent<string>) => {
        this.live = true;
        this.#failures = 0;
        this.apply(name, JSON.parse(e.data));
      });
    source.onerror = () => {
      this.live = false;
      if (source.readyState !== EventSource.CLOSED) return; // it retries itself
      // The hub answered with an error: find out whether we're still logged in.
      this.#source = null;
      const wait = Math.min(30_000, 1000 * 2 ** this.#failures++);
      this.#retry = setTimeout(() => void this.start(), wait);
    };
  }

  #disconnect() {
    clearTimeout(this.#retry);
    this.#source?.close();
    this.#source = null;
    this.live = false;
  }

  apply(name: StreamEvent, data: unknown) {
    switch (name) {
      case "snapshot": {
        const s = data as Snapshot;
        this.#clockOffset = s.server_time_ms - Date.now();
        this.connected = s.connected;
        this.device = s.device;
        this.playback = s.playback;
        this.queue = s.queue;
        return; // repeated every 20 s, not worth a log line
      }
      case "playback": {
        const next = data as Playback;
        this.#note(describe(this.playback, next));
        this.playback = next;
        return;
      }
      case "queue":
        this.queue = data as Queue;
        break;
      case "volume": {
        const { volume } = data as { volume: number };
        if (this.playback) this.playback = { ...this.playback, volume };
        this.#note(`volume ${volume}`);
        return;
      }
      case "device":
        this.device = data as Device;
        break;
      case "connection":
        this.connected = (data as { connected: boolean }).connected;
        this.#note(this.connected ? "Soloist connected" : "Soloist lost");
        return;
    }
    this.#note(name);
  }

  #note(text: string) {
    this.log = [
      { id: this.#events++, at: Date.now(), text },
      ...this.log.slice(0, 19),
    ];
  }

  // --- commands

  /** Sends a command once the earlier ones are done, so none get lost. */
  command(name: string, args?: Record<string, unknown>): Promise<boolean> {
    const result = this.#last.then(() => this.#run(name, args));
    this.#last = result;
    return result;
  }

  async #run(name: string, args?: Record<string, unknown>): Promise<boolean> {
    this.pending = name;
    try {
      const res = await this.#post(name, args);
      if (!res.confirmed)
        toasts.show("Soloist didn't confirm that. It may not have worked.");
      return res.confirmed;
    } catch (err) {
      toasts.show(explain(err), true);
      return false;
    } finally {
      this.pending = null;
    }
  }

  #post(name: string, args?: Record<string, unknown>) {
    return this.#send<{ confirmed: boolean }>(
      "/commands",
      args ? { command: name, args } : { command: name },
    );
  }

  /** Runs a line of text, after the commands already sent. */
  ask(text: string): Promise<Intent> {
    const result = this.#last.then(() =>
      this.#send<Intent>("/intent", { text }),
    );
    this.#last = result.catch(() => {});
    return result;
  }

  async #send<T>(path: string, body: unknown): Promise<T> {
    const send = () => api.post<T>(path, body);
    try {
      return await send();
    } catch (err) {
      if (!(err instanceof ApiError && err.code === "bad_csrf")) throw err;
      // Another tab logged in again and replaced the session.
      const session = await api.get<Session>("/session");
      this.session = session;
      setCSRF(session.csrf_token);
      return await send();
    }
  }

  async togglePlay() {
    const before = this.playback;
    if (!before) return;
    const play = !this.playing;
    // The one optimistic update: it must feel instant.
    const optimistic: Playback = {
      ...before,
      status: play ? "playing" : "paused",
      position: {
        position_ms: this.position(),
        timestamp_ms: Date.now() + this.#clockOffset,
        speed: play ? 1 : 0,
      },
    };
    this.playback = optimistic;
    const ok = await this.command(play ? "play" : "pause");
    if (!ok && this.playback === optimistic) this.playback = before;
  }

  next = () => this.command("skip_next");
  previous = () => this.command("skip_prev");

  seek(ms: number) {
    const max = this.playback?.item?.duration_ms ?? 0;
    const position_ms = Math.round(Math.min(Math.max(0, ms), max));
    return this.command("seek", { position_ms });
  }

  toggleShuffle() {
    return this.command("set_shuffle", { enabled: !this.playback?.shuffle });
  }

  /** off → context → track → off */
  cycleRepeat() {
    switch (this.playback?.repeat) {
      case "context":
        return this.command("set_repeat_track", { enabled: true });
      case "track":
        return this.command("set_repeat_track", { enabled: false });
      default:
        return this.command("set_repeat_context", { enabled: true });
    }
  }

  get volumeCeiling(): number {
    return this.status?.max_volume ?? 100;
  }

  /** Sets the volume, or gets as close as the hub's limits allow. */
  setVolume(wanted: number) {
    const now = this.playback?.volume ?? 0;
    let volume = Math.max(0, Math.round(wanted));
    if (volume > this.volumeCeiling) volume = this.volumeCeiling;
    if (volume > now + maxVolumeStep && !this.can("admin")) {
      volume = now + maxVolumeStep;
      toasts.show(`Volume goes up ${maxVolumeStep} at a time.`);
    }
    if (volume === now) return Promise.resolve(true);
    return this.command("set_volume", { volume });
  }
}

function describe(prev: Playback | null, next: Playback): string {
  if (prev?.item?.uri !== next.item?.uri)
    return `now: ${next.item?.name ?? "nothing"}`;
  if (prev?.status !== next.status) return next.status;
  if (prev.shuffle !== next.shuffle)
    return `shuffle ${next.shuffle ? "on" : "off"}`;
  if (prev.repeat !== next.repeat) return `repeat ${next.repeat}`;
  return "position";
}

export const hub = new Hub();
