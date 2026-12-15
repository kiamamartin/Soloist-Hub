// Typed client for the hub's API. The types mirror internal/api/dto.go.

export interface Cover {
  url: string;
  size: string;
}
export interface Creator {
  uri: string;
  name: string;
}
export interface Track {
  uri: string;
  entity_type: string;
  name: string;
  album_uri?: string;
  album?: string;
  creators: Creator[];
  covers: Cover[];
  duration_ms: number;
  explicit: boolean;
}
export interface Position {
  position_ms: number;
  timestamp_ms: number;
  speed: number;
}
export interface Playback {
  status: string;
  item: Track | null;
  context: Track | null;
  position: Position;
  volume: number;
  is_active: boolean;
  shuffle: boolean;
  repeat: string;
  available_actions: string[];
}
export interface QueueEntry {
  source: string;
  item: Track | null;
}
export interface Queue {
  previous: QueueEntry[];
  upcoming: QueueEntry[];
}
export interface Device {
  name: string;
  logged_in: boolean;
  is_active: boolean;
}
export interface Snapshot {
  connected: boolean;
  server_time_ms: number;
  device: Device | null;
  playback: Playback | null;
  queue: Queue;
}
export interface Session {
  name: string;
  scopes: string[];
  csrf_token?: string;
}
export interface Build {
  version: string;
  built_at: string;
  expires_at: string;
  level: "ok" | "warning" | "critical" | "expired";
}
export interface Status {
  version: string;
  started_at: string;
  server_time_ms: number;
  max_volume: number;
  soloist: {
    connected: boolean;
    connections: number;
    frames: number;
    unknown_events: number;
    decode_errors: number;
    build: Build | null;
  };
  /** The hub's own Spotify login, which it needs for search */
  search: {
    configured: boolean;
    connected: boolean;
    reconnect_by: string | null;
  };
}
export interface SearchResults {
  best: Track | null;
  items: Track[];
}
/** What a line of text turned out to mean */
export interface Intent {
  action: string;
  item?: Track;
  command?: { command: string; confirmed: boolean };
  results?: SearchResults;
}
export interface Play {
  track: Track;
  started_at: string;
  ended_at: string;
  listened_ms: number;
  counted: boolean;
  completed: boolean;
  skipped: boolean;
  seeks: number;
  source: string;
  context_uri: string;
}
export interface History {
  plays: Play[];
  next_before?: number;
}
export interface Summary {
  entries: number;
  plays: number;
  completed: number;
  skipped: number;
  skip_rate: number;
  listened_ms: number;
}
export interface TopEntry {
  uri: string;
  name: string;
  creators: Creator[];
  covers: Cover[];
  plays: number;
  listened_ms: number;
}
export interface Day {
  date: string;
  listened_ms: number;
}
export interface Token {
  id: number;
  name: string;
  scopes: string;
  created_at: string;
  last_used_at: string | null;
  expires_at: string | null;
  revoked_at: string | null;
  secret?: string;
}
export interface ClientCert {
  id: number;
  name: string;
  created_at: string;
  expires_at: string;
  revoked_at: string | null;
}
export interface SessionInfo {
  id: number;
  token_id: number;
  name: string;
  created_at: string;
  last_seen_at: string;
  expires_at: string;
  user_agent: string;
  ip: string;
  current: boolean;
}
export interface AuditEntry {
  id: number;
  at: string;
  actor: string;
  actor_kind: string;
  action: string;
  target: string;
  args: string;
  result: string;
  ip: string;
}
export interface PairingCode {
  code: string;
  expires_at: string;
  hosts: string[];
}

export class ApiError extends Error {
  constructor(
    readonly status: number,
    readonly code: string,
    message: string,
    readonly retryAfter = 0, // seconds
  ) {
    super(message);
  }
}

let csrf = "";
export function setCSRF(token: string | undefined) {
  csrf = token ?? "";
}

let onUnauthorized = () => {};
export function whenUnauthorized(fn: () => void) {
  onUnauthorized = fn;
}

async function request<T>(
  method: string,
  path: string,
  body?: unknown,
): Promise<T> {
  const headers: Record<string, string> = {};
  if (method !== "GET") headers["X-CSRF-Token"] = csrf;
  if (body !== undefined) headers["Content-Type"] = "application/json";
  let res: Response;
  try {
    res = await fetch(`/api/v1${path}`, {
      method,
      headers,
      ...(body === undefined ? {} : { body: JSON.stringify(body) }),
    });
  } catch {
    throw new ApiError(0, "offline", "The hub isn't reachable.");
  }
  if (res.status === 204) return undefined as T;
  const data = await res.json().catch(() => null);
  if (res.ok && data !== null) return data as T;
  const error = new ApiError(
    res.status,
    data?.error?.code ?? "internal",
    data?.error?.message ?? "Something went wrong.",
    Number(res.headers.get("Retry-After") ?? 0),
  );
  if (error.status === 401 && path !== "/session") onUnauthorized();
  throw error;
}

export const api = {
  get: <T>(path: string) => request<T>("GET", path),
  post: <T>(path: string, body: unknown) => request<T>("POST", path, body),
  delete: (path: string) => request<void>("DELETE", path),
};

/** What to tell the person, without leaking detail. */
export function explain(err: unknown): string {
  if (!(err instanceof ApiError)) return "Something went wrong.";
  if (err.code === "forbidden") return "Your access key can't do that.";
  if (err.code === "rate_limited")
    return `Too many requests. Try again in ${Math.max(1, err.retryAfter)} s.`;
  return err.message;
}
