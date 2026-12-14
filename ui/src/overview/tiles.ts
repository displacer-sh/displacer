/**
 * Overview's stat tiles: Machines, Containers, Worktrees, and Links when
 * there are servers to link to.
 *
 * @module
 */
import type { ServiceStatus, Status } from "../api/gen/controller";
import type { Info } from "../api/gen/daemon";
import { paths } from "../shell/views";
import { plural } from "./format";
import type { Machine } from "./machines";

/** Seg is a part of a tile's bar: its share, and ok, ko, mid (relayed), tr (idle) or "" (filled). */
export interface Seg {
  flex: number;
  cls: string;
}

/**
 * Cap is a part of a tile's caption: plain text, a problem (ko, with the
 * alert), work on its way (go, with the trail), or text after an icon or
 * a host's mark. wide is said only where there's room.
 */
export interface Cap {
  text: string;
  tone?: "ko" | "go";
  icon?: string;
  host?: string;
  wide?: string;
}

/** Tile is one stat tile: its label, figure, bar and caption, and where it leads. */
export interface Tile {
  label: string;
  num: number;
  of?: number;
  href?: string;
  bar: Seg[];
  cap: Cap[];
}

/** up says a service is running, or has run to completion. */
export const up = (s: ServiceStatus): boolean => s.state === "running" || s.state === "done";

/** own is each instance's services of its own: a base's, and a worktree's own copies. */
export function* own(info: Info, statuses: Record<string, Status>): Generator<ServiceStatus> {
  for (const p of info.projects ?? []) {
    for (const s of statuses[p.name]?.services ?? []) {
      if (p.instance !== "base" && !s.forked) continue;
      yield s;
    }
  }
}

/** stopped counts the services of their own that should run and don't, and aren't on their way. */
export function stopped(info: Info, statuses: Record<string, Status>): number {
  let n = 0;
  for (const s of own(info, statuses)) if (!s.busy && !up(s) && s.state !== "waiting") n++;
  return n;
}

/**
 * tiles is Overview's stat tiles. With this Mac alone, the Machines tile
 * names it rather than counting one.
 */
export function tiles(info: Info, statuses: Record<string, Status>, ms: Machine[]): Tile[] {
  const down = ms.filter((m) => m.down).map((m) => m.name);
  const machines: Tile = {
    label: "Machines",
    num: ms.length - down.length,
    of: ms.length,
    href: paths.machines,
    bar: ms.map((m) => ({ flex: 1, cls: m.down ? "ko" : "ok" })),
    cap: down.length ? [{ text: down.join(", "), tone: "ko", icon: "alert" }] : [{ text: "all up" }],
  };
  if (ms.length === 1 && ms[0]) {
    machines.of = undefined;
    machines.cap = [{ text: ms[0].name, host: ms[0].host }];
  }

  let running = 0;
  let changing = 0;
  for (const s of own(info, statuses)) {
    if (s.busy) changing++;
    if (up(s)) running++;
  }
  const n = stopped(info, statuses);
  const containers: Tile = {
    label: "Containers",
    num: running,
    bar: ms.filter((m) => m.services > 0).map((m) => ({ flex: m.services, cls: m.down ? "ko" : "" })),
    cap: n
      ? [{ text: `${n} stopped`, tone: "ko", icon: "alert" }]
      : changing
        ? [{ text: `${changing} changing`, tone: "go" }]
        : [{ text: plural(ms.length, "machine") }],
  };

  let active = 0;
  let total = 0;
  let forks = 0;
  for (const p of info.projects ?? []) {
    if (p.instance === "base") continue;
    total++;
    if (p.state === "up" || p.state === "") active++;
    forks += (statuses[p.name]?.services ?? []).filter((s) => s.forked).length;
  }
  const worktrees: Tile = {
    label: "Worktrees",
    num: active,
    of: total,
    bar: [
      { flex: active, cls: "" },
      { flex: total - active, cls: "tr" },
    ],
    cap: forks
      ? [{ text: forks === 1 ? "1 own copy" : `${forks} own copies`, icon: "own-copy" }]
      : [{ text: "main running" }],
  };

  const out = [machines, containers, worktrees];
  if (ms.length > 1) out.push(links(ms));
  return out;
}

/** links is the Links tile: how the servers are reached, p2p, direct, relayed or not at all. */
export function links(ms: Machine[]): Tile {
  const kinds = { p2p: 0, direct: 0, relay: 0, broken: 0 };
  const bar: Seg[] = [];
  let n = 0;
  for (const m of ms) {
    if (m.local) continue;
    n++;
    const k = !m.connected ? "broken" : m.link === "relayed" ? "relay" : m.link === "p2p" ? "p2p" : "direct";
    kinds[k]++;
    bar.push({ flex: 1, cls: k === "relay" ? "mid" : k === "broken" ? "ko" : "" });
  }
  const words = { p2p: "p2p", direct: "direct", relay: "relayed" } as const;
  const parts = (["p2p", "direct", "relay"] as const).filter((k) => kinds[k] > 0).map((k) => `${kinds[k]} ${words[k]}`);
  const cap: Cap[] = [];
  if (parts.length && !kinds.broken) {
    const last = parts.pop()!;
    cap.push({ text: last, wide: parts.length ? parts.join(" · ") + " · " : "" });
  }
  if (kinds.broken) cap.push({ text: `${kinds.broken} no link`, tone: "ko", icon: "alert" });
  return { label: "Links", num: n - kinds.broken, of: n, href: paths.machines, bar, cap };
}
