import { request } from "@playwright/test";
import { execFileSync, spawn, type ChildProcess } from "node:child_process";
import { mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { DatabaseSync } from "node:sqlite";

const bin = join(import.meta.dirname, "../../bin");
const hub = "https://localhost:18443";
const soloist = "127.0.0.1:19191";

/** Starts a throwaway hub and returns the function that removes it. */
export default async function setup() {
  const dir = mkdtempSync(join(tmpdir(), "soloist-hub-e2e-"));
  const db = join(dir, "hub.db");
  const config = join(dir, "config.toml");
  const flags = ["--db", db];
  const cli = (...args: string[]) =>
    execFileSync(join(bin, "soloist-hub"), args, { encoding: "utf8" });

  writeFileSync(
    config,
    'listen = "127.0.0.1:18443"\nallowed_hosts = ["hub.local"]\nmax_volume = 80\nspotify_client_id = "0123456789abcdef0123456789abcdef"\n',
  );
  cli("cert", "init", ...flags, "--config", config);
  const token = (name: string, scopes: string) => {
    const out = cli(
      "token",
      "create",
      "--name",
      name,
      "--scopes",
      scopes,
      ...flags,
    );
    return /shub_\S+/.exec(out)![0];
  };
  const admin = token("e2e admin", "read,control,volume,search,admin");
  const guest = token("e2e guest", "read");
  const phone = token("e2e phone", "read,control,volume");
  seed(db);

  const processes = new Map<string, ChildProcess>();
  let stopping = false;
  const start = (name: string, ...args: string[]) => {
    const p = spawn(join(bin, name), args, {
      stdio: process.env.E2E_VERBOSE ? "inherit" : "ignore",
    });
    processes.set(name, p);
    // Like systemd would, so a test can kill Soloist and see it come back.
    p.on("exit", () => {
      if (!stopping) setTimeout(() => stopping || start(name, ...args), 1500);
    });
  };
  const teardown = () => {
    stopping = true;
    for (const p of processes.values()) p.kill();
    rmSync(dir, { recursive: true, force: true });
  };
  const fixtures = join(import.meta.dirname, "fixtures");
  start("fake-soloist", "--addr", soloist, "--fixtures", fixtures);
  start("soloist-hub", "serve", "--ws", soloist, "--config", config, ...flags);

  try {
    // Sign in once per role; logins are rate limited.
    for (const [name, credential] of Object.entries({ admin, guest, phone })) {
      const ctx = await request.newContext({ ignoreHTTPSErrors: true });
      await waitFor(async () => (await ctx.get(`${hub}/api/v1/health`)).ok());
      const res = await ctx.post(`${hub}/api/v1/session`, {
        data: { credential },
      });
      if (!res.ok()) throw new Error(`login as ${name}: ${res.status()}`);
      // In the environment, not a file: these are live credentials.
      process.env[`E2E_${name.toUpperCase()}`] = JSON.stringify(
        await ctx.storageState(),
      );
      await ctx.dispose();
    }
  } catch (err) {
    teardown();
    throw err;
  }
  process.env.E2E_DB = db;
  process.env.E2E_SOLOIST_PID = String(processes.get("fake-soloist")!.pid);
  return teardown;
}

async function waitFor(ready: () => Promise<boolean>) {
  for (let i = 0; i < 100; i++) {
    if (await ready().catch(() => false)) return;
    await new Promise((r) => setTimeout(r, 100));
  }
  throw new Error("the hub did not start");
}

/** Two weeks of invented listening. */
function seed(path: string) {
  const db = new DatabaseSync(path);
  const songs = [
    ["Slow Tide", "Mira Vale", "Night Ferry", 251],
    ["Copper Wire", "The Understudies", "Second Act", 188],
    ["Glass Orchard", "Ansel Roe", "Glass Orchard", 305],
    ["Ember", "Juno Park", "Ember", 176],
    ["Field Notes", "Tove Lindqvist", "Field Notes", 190],
  ] as const;
  const id = (s: string) => s.replaceAll(" ", "");
  const track = db.prepare(
    `INSERT INTO tracks (uri, entity_type, name, album_uri, album_name, creators_json, cover_json,
      duration_ms, explicit, first_seen_at, last_seen_at) VALUES (?, 'track', ?, ?, ?, ?, ?, ?, 0, 0, 0)`,
  );
  for (const [name, artist, album, seconds] of songs)
    track.run(
      `spotify:track:${id(name)}`,
      name,
      `spotify:album:${id(album)}`,
      album,
      JSON.stringify([{ URI: `spotify:artist:${id(artist)}`, Name: artist }]),
      JSON.stringify([
        { URL: `https://i.scdn.co/image/${id(album)}-small`, Size: "small" },
      ]),
      seconds * 1000,
    );
  const play = db.prepare(
    `INSERT INTO plays (track_uri, started_at, ended_at, listened_ms, counted, completed, skipped,
      seeks, source, context_uri, device_name) VALUES (?, ?, ?, ?, ?, ?, ?, 0, 'context', '', 'e2e')`,
  );
  const hour = 3_600_000;
  for (let i = 0; i < 70; i++) {
    const [name, , , seconds] = songs[(i * 3) % songs.length]!;
    const skipped = i % 6 === 5;
    const listened = skipped ? 9000 : seconds * 1000;
    const started = Date.now() - hour * (2 + i * 4 + (i % 3));
    play.run(
      `spotify:track:${id(name)}`,
      started,
      started + listened,
      listened,
      Number(!skipped),
      Number(!skipped),
      Number(skipped),
    );
  }
  db.close();
}
