/**
 * The Projects page's presentation: which rows a filter keeps, their order,
 * and how their figures read. What a row says (health, counts, figures)
 * comes from the daemon's /app/v1/projects.
 *
 * @module
 */
import type { ProjectRow } from "../api/gen/daemon";

/** Filter is a total the list can be narrowed to. */
export type Filter = "" | "running" | "worktrees" | "failed" | "advice";

/** keeps says whether a filter keeps a row. */
export function keeps(f: Filter, r: ProjectRow): boolean {
  switch (f) {
    case "running":
      return r.servicesUp > 0;
    case "worktrees":
      return r.worktreesUp > 0;
    case "failed":
      return r.failed > 0;
    case "advice":
      return r.advice > 0;
    default:
      return true;
  }
}

/** attention ranks a row: a problem first, then advice waiting, then the rest. */
export function attention(r: ProjectRow): number {
  if (r.health === "problem") return 0;
  if (r.advice > 0) return 1;
  return 2;
}

const when = (r: ProjectRow) => (r.last ? Date.parse(r.last) : 0);

/** sorted is rows by attention, then the most recent first, then by name. */
export function sorted(rows: ProjectRow[]): ProjectRow[] {
  return [...rows].sort((a, b) => attention(a) - attention(b) || when(b) - when(a) || a.name.localeCompare(b.name));
}

/** cpus reads CPUs busy: "0.42", "3.1", "12". */
export function cpus(n: number): string {
  if (n <= 0) return "0";
  if (n < 1) return n.toFixed(2);
  if (n < 10) return n.toFixed(1);
  return Math.round(n).toString();
}

/** bytes reads memory: "640 MB", "6.3 GB", "41 GB". */
export function bytes(n: number): string {
  const mb = n / (1 << 20);
  if (mb < 1000) return `${Math.round(mb)} MB`;
  const gb = n / (1 << 30);
  return gb < 10 ? `${gb.toFixed(1)} GB` : `${Math.round(gb)} GB`;
}

/** since is how long ago a time was, short: "40s", "12m", "3h", "2d". */
export function since(iso: string | undefined, now: number): string {
  if (!iso) return "";
  const s = Math.max(0, Math.round((now - Date.parse(iso)) / 1000));
  if (s < 60) return `${s}s`;
  if (s < 3600) return `${Math.floor(s / 60)}m`;
  if (s < 86400) return `${Math.floor(s / 3600)}h`;
  return `${Math.floor(s / 86400)}d`;
}

/** share is a figure as a percentage of the largest, for a meter's fill. */
export function share(v: number, most: number): number {
  return most > 0 ? Math.min(100, (v / most) * 100) : 0;
}
