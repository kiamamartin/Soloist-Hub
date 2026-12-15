import type { Cover, Creator, Position, Track } from "./api";

/** 3:05, or 1:02:09 */
export function clock(ms: number): string {
  const s = Math.max(0, Math.floor(ms / 1000));
  const h = Math.floor(s / 3600);
  const m = Math.floor((s % 3600) / 60);
  const sec = String(s % 60).padStart(2, "0");
  return h > 0 ? `${h}:${String(m).padStart(2, "0")}:${sec}` : `${m}:${sec}`;
}

/** 45 s, 12 min, 3 h 20 min */
export function duration(ms: number): string {
  const s = Math.round(ms / 1000);
  if (s < 60) return `${s} s`;
  const m = Math.round(s / 60);
  if (m < 60) return `${m} min`;
  const rest = m % 60;
  return `${Math.floor(m / 60)} h${rest ? ` ${rest} min` : ""}`;
}

export function ago(iso: string, now = Date.now()): string {
  const ms = now - Date.parse(iso);
  return ms < 60_000 ? "just now" : `${span(ms)} ago`;
}

/** The largest whole unit: 5 min, 3 h, 12 days */
export function span(ms: number): string {
  const m = Math.floor(ms / 60_000);
  if (m < 60) return `${m} min`;
  if (m < 48 * 60) return `${Math.floor(m / 60)} h`;
  return `${Math.floor(m / 1440)} days`;
}

export function dateTime(iso: string): string {
  return new Date(iso).toLocaleString(undefined, {
    dateStyle: "medium",
    timeStyle: "short",
  });
}

export function creators(list: Creator[]): string {
  return list.map((c) => c.name).join(", ");
}

/** The open.spotify.com page for a Spotify URI, or null. */
export function spotifyLink(uri: string | undefined): string | null {
  const m = /^spotify:(track|album|artist|playlist|episode|show):(\w+)$/.exec(
    uri ?? "",
  );
  return m ? `https://open.spotify.com/${m[1]}/${m[2]}` : null;
}

const sizes = ["small", "default", "large", "xlarge"];

/** The rendition closest to the wanted size. Only the cover CDN is allowed. */
export function coverURL(
  covers: Cover[] | undefined,
  want: string,
): string | null {
  const ok = (covers ?? []).filter((c) =>
    c.url.startsWith("https://i.scdn.co/"),
  );
  const rank = (c: Cover) =>
    Math.abs(sizes.indexOf(c.size) - sizes.indexOf(want));
  return ok.sort((a, b) => rank(a) - rank(b))[0]?.url ?? null;
}

/** position_ms + (now − timestamp_ms) × speed, within the track. */
export function positionAt(
  p: Position,
  track: Track | null,
  now: number,
): number {
  const at = p.position_ms + (now - p.timestamp_ms) * p.speed;
  return Math.min(Math.max(0, at), track?.duration_ms || Infinity);
}

/** Days until an ISO date, rounded down; negative once past. */
export function daysLeft(iso: string, now = Date.now()): number {
  return Math.floor((Date.parse(iso) - now) / 86_400_000);
}
