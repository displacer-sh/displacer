/**
 * What the Map says in words, and the small decisions about its data that
 * don't draw anything: how long a machine has been down, a worktree row's
 * second line, which worktree to show first, which containers just landed.
 *
 * @module
 */
import type { HomeResult, PlaceResult, SyncResult } from "../api/gen/controller";
import type { MapHost, MapView, MapWorktree } from "../api/gen/daemon";

/** downFor is how long since iso, roughly: 40 s, 12 min, 5 h 20 min, 3 days. */
export function downFor(iso: string | undefined, now = Date.now()): string {
  const t = iso ? Date.parse(iso) : NaN;
  if (Number.isNaN(t)) return "";
  const s = Math.max(0, Math.floor((now - t) / 1000));
  if (s < 60) return `${s} s`;
  const m = Math.floor(s / 60);
  if (m < 60) return `${m} min`;
  const h = Math.floor(m / 60);
  if (h < 48) return m % 60 ? `${h} h ${m % 60} min` : `${h} h`;
  return `${Math.floor(h / 24)} days`;
}

/** count is "1 container", "3 containers". */
export const count = (n: number, one: string, many = one + "s"): string => `${n} ${n === 1 ? one : many}`;

/** base is a path's last part. */
export function base(dir: string | undefined): string {
  const parts = (dir ?? "").split("/").filter(Boolean);
  return parts[parts.length - 1] ?? "";
}

/**
 * second is a worktree row's second line, saying what it is: its branch when
 * that differs from the row's name, or else its checkout's directory.
 */
export function second(w: MapWorktree): string {
  if (w.branch && w.branch !== w.key) return `worktree · branch ${w.branch}`;
  const d = base(w.dir);
  return d ? `worktree · ${d}` : "worktree";
}

/**
 * shown is the worktree to show first: the one the map's ID named, or else
 * the one shown here last, or else main.
 */
export function shown(d: Pick<MapView, "worktrees" | "shown">, last: string | null): string {
  const has = (k: string | null | undefined) => !!k && (d.worktrees ?? []).some((w) => w.key === k);
  if (has(d.shown)) return d.shown!;
  if (has(last)) return last!;
  return "main";
}

/** movingTo is the machine a container's busy says it is moving to. */
export function movingTo(busy: string | undefined): string | null {
  const m = /^moving to (\S+)/.exec(busy ?? "");
  return m ? m[1]! : null;
}

type Placed = Pick<MapView, "layout" | "containers">;

const hostIn = (d: Placed, id: string) => d.layout.containers?.find((c) => c.id === id)?.host;

/**
 * landings are the containers that landed between two maps. Each now stands
 * on a machine and serves there, no longer moving, where before it stood
 * elsewhere or was still on its way.
 */
export function landings(prev: Placed, next: Placed): string[] {
  const out: string[] = [];
  for (const c of next.layout.containers ?? []) {
    const now = next.containers?.[c.id];
    if (movingTo(now?.busy)) continue;
    const was = hostIn(prev, c.id);
    if (was === undefined) continue;
    if (was !== c.host || movingTo(prev.containers?.[c.id]?.busy) === c.host) out.push(c.id);
  }
  return out;
}

/** elsewhere are the machines the map names but doesn't draw: a move can still go there. */
export function elsewhere(d: Pick<MapView, "hosts" | "layout">): MapHost[] {
  const on = new Set((d.layout.hosts ?? []).map((h) => h.id));
  return Object.values(d.hosts ?? {}).filter((h) => !on.has(h.id));
}

/** placed says what a move did, as the CLI does. */
export function placed(r: PlaceResult, verb: string): string {
  let msg =
    r.from && verb !== "forked" ? `${r.service}: ${verb} ${r.from} → ${r.to}` : `${r.service}: ${verb} on ${r.to}`;
  if (r.duration) msg += " in " + r.duration;
  return msg;
}

/** synced says what a sync did. */
export function synced(r: SyncResult): string {
  const parts: string[] = [];
  if (r.forked?.length) parts.push("forked " + r.forked.join(", "));
  if (r.redeployed?.length) parts.push("redeployed " + r.redeployed.join(", "));
  if (!parts.length) parts.push("nothing to do");
  return "sync: " + parts.join("; ") + (r.duration ? " in " + r.duration : "");
}

/** homed says what bringing a project here did, and what didn't go. */
export function homed(rs: HomeResult[] | null): { text: string; notes: string[] } {
  let moved = 0;
  const notes: string[] = [];
  for (const h of rs ?? []) {
    moved += h.moved?.length ?? 0;
    if (h.unreachable?.length) notes.push(`${h.instance}: not answering: ${h.unreachable.join(", ")}`);
    for (const f of h.failed ?? []) notes.push(`${h.instance}${f.service ? " " + f.service : ""}: ${f.error}`);
  }
  return { text: moved ? `${count(moved, "service")} brought to this machine` : "Nothing to bring here", notes };
}

/** returned says what going back online did, and what didn't go. */
export function returned(rs: HomeResult[] | null): { text: string; notes: string[] } {
  let moved = 0;
  const notes: string[] = [];
  for (const h of rs ?? []) {
    moved += h.moved?.length ?? 0;
    for (const f of h.failed ?? []) notes.push(`${h.instance}${f.service ? " " + f.service : ""}: ${f.error}`);
  }
  return { text: moved ? `${count(moved, "service")} sent back to their servers` : "Nothing to send back", notes };
}
