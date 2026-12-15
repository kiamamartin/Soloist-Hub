import { afterEach, describe, expect, it, vi } from "vitest";
import type { Playback } from "./api";
import { Hub } from "./hub.svelte";
import { toasts } from "./toast.svelte";

const playback: Playback = {
  status: "playing",
  item: {
    uri: "spotify:track:a",
    entity_type: "track",
    name: "A",
    creators: [],
    covers: [],
    duration_ms: 100_000,
    explicit: false,
  },
  context: null,
  position: { position_ms: 1000, timestamp_ms: 0, speed: 0 },
  volume: 40,
  is_active: true,
  shuffle: false,
  repeat: "off",
  available_actions: [],
};

function setup(
  scopes: string[],
  answer: (path: string) => [status: number, body: unknown],
) {
  const hub = new Hub();
  hub.session = { name: "t", scopes };
  hub.apply("snapshot", {
    connected: true,
    server_time_ms: Date.now(),
    device: null,
    playback,
    queue: { previous: [], upcoming: [] },
  });
  const sent: unknown[] = [];
  vi.stubGlobal("fetch", async (path: string, init: RequestInit) => {
    sent.push(init.body ? JSON.parse(init.body as string) : path);
    const [status, data] = answer(path);
    return new Response(JSON.stringify(data), { status });
  });
  return { hub, sent };
}
const ok = (): [number, unknown] => [202, { confirmed: true }];

afterEach(() => {
  vi.unstubAllGlobals();
  toasts.list = [];
});

describe("Hub", () => {
  it("folds stream events into the state", () => {
    const { hub } = setup(["read"], ok);
    hub.apply("volume", { volume: 55 });
    expect(hub.playback?.volume).toBe(55);
    hub.apply("connection", { connected: false });
    expect(hub.connected).toBe(false);
    hub.apply("playback", { ...playback, status: "paused" });
    expect(hub.playing).toBe(false);
    expect(hub.log[0]?.text).toBe("paused");
  });

  it("shows play/pause at once and takes it back if refused", async () => {
    const { hub } = setup(["control"], () => [502, { error: { code: "x" } }]);
    const done = hub.togglePlay();
    expect(hub.playing).toBe(false);
    await done;
    expect(hub.playing).toBe(true);
    expect(toasts.list).toHaveLength(1);
  });

  it("keeps newer state when a refused command comes back late", async () => {
    const { hub } = setup(["control"], () => [502, {}]);
    const done = hub.togglePlay();
    hub.apply("playback", { ...playback, volume: 7, status: "paused" });
    await done;
    expect(hub.playback?.volume).toBe(7);
  });

  it("limits volume steps unless admin, and never passes the ceiling", async () => {
    const volume = (v: number) => ({
      command: "set_volume",
      args: { volume: v },
    });
    const guest = setup(["volume"], ok);
    guest.hub.status = { max_volume: 80 } as never;
    await guest.hub.setVolume(100);
    expect(guest.sent).toEqual([volume(60)]);
    const admin = setup(["volume", "admin"], ok);
    admin.hub.status = { max_volume: 80 } as never;
    await admin.hub.setVolume(100);
    expect(admin.sent).toEqual([volume(80)]);
  });

  it("cycles repeat off → all → track → off", async () => {
    const { hub, sent } = setup(["control"], ok);
    for (const repeat of ["off", "context", "track"]) {
      hub.apply("playback", { ...playback, repeat });
      await hub.cycleRepeat();
    }
    expect(sent).toEqual([
      { command: "set_repeat_context", args: { enabled: true } },
      { command: "set_repeat_track", args: { enabled: true } },
      { command: "set_repeat_track", args: { enabled: false } },
    ]);
  });

  it("gets a new CSRF token when another tab replaced the session", async () => {
    let tries = 0;
    const { hub, sent } = setup(["control"], (path) => {
      if (path.endsWith("/session"))
        return [200, { name: "t", scopes: ["control"], csrf_token: "new" }];
      return tries++ ? ok() : [403, { error: { code: "bad_csrf" } }];
    });
    expect(await hub.command("pause")).toBe(true);
    expect(sent).toHaveLength(3);
  });

  it("returns to the login page on 401", async () => {
    const { hub } = setup(["control"], () => [401, {}]);
    await hub.command("pause");
    expect(hub.session).toBeNull();
    expect(hub.playback).toBeNull();
  });

  it("sends quick commands in order instead of dropping them", async () => {
    const { hub, sent } = setup(["control"], ok);
    await Promise.all([hub.next(), hub.next(), hub.togglePlay()]);
    expect(sent.map((s) => (s as { command: string }).command)).toEqual([
      "skip_next",
      "skip_next",
      "pause",
    ]);
  });

  it("reopens a refused stream and takes the new snapshot", async () => {
    vi.useFakeTimers();
    const streams: FakeStream[] = [];
    class FakeStream extends EventTarget {
      static CLOSED = 2;
      readyState = 1;
      onerror = () => {};
      constructor() {
        super();
        streams.push(this);
      }
      close() {}
      send(name: string, data: unknown) {
        this.dispatchEvent(
          new MessageEvent(name, { data: JSON.stringify(data) }),
        );
      }
    }
    const { hub } = setup(["read"], () => [
      200,
      { name: "t", scopes: ["read"] },
    ]);
    vi.stubGlobal("EventSource", FakeStream);
    const snapshot = (volume: number) => ({
      connected: true,
      server_time_ms: Date.now(),
      device: null,
      playback: { ...playback, volume },
      queue: { previous: [], upcoming: [] },
    });
    await hub.start();
    streams[0]!.send("snapshot", snapshot(40));
    expect(hub.live).toBe(true);

    streams[0]!.readyState = FakeStream.CLOSED;
    streams[0]!.onerror();
    expect(hub.live).toBe(false);
    await vi.advanceTimersByTimeAsync(1000);
    expect(streams).toHaveLength(2);
    streams[1]!.send("snapshot", snapshot(12));
    expect(hub.live).toBe(true);
    expect(hub.playback?.volume).toBe(12);
    vi.useRealTimers();
  });

  it("keeps text in order with the commands before it", async () => {
    const { hub, sent } = setup(["control"], (path) =>
      path.endsWith("/intent")
        ? [404, { error: { code: "no_match", message: "Nothing." } }]
        : ok(),
    );
    const first = hub.next();
    const asked = hub.ask("play nothing");
    const last = hub.previous();
    await expect(asked).rejects.toThrow("Nothing.");
    await Promise.all([first, last]); // a failure doesn't block what follows
    expect(sent).toEqual([
      { command: "skip_next" },
      { text: "play nothing" },
      { command: "skip_prev" },
    ]);
  });

  it("says when Soloist didn't confirm", async () => {
    const { hub } = setup(["control"], () => [202, { confirmed: false }]);
    expect(await hub.command("pause")).toBe(false);
    expect(toasts.list[0]?.text).toContain("didn't confirm");
  });
});
