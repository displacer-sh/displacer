/**
 * What search shows for a query. It answers in one of three modes:
 *
 * - `find`: with nothing typed, Recent, Suggested and Go to. With something
 *   typed, the matches by kind and the actions on the best service.
 * - `move`: for "move db to …", the machines it could go to, the best first.
 * - `none`: nothing matched, so it offers to look in Activity.
 *
 * The move's review (confirm) is the search panel's own state, not a mode.
 *
 * @module
 */
import type { Item, Items, MachineItem, ServiceItem } from "./items";

/** Mode is which of search's modes a result is in. */
export type Mode = "find" | "move" | "none";

/** Act is an action a row offers instead of opening an item. */
export type Act = "move" | "unfork" | "logs" | "look";

/** A row: an item to open, or an action on one. */
export type Row = { item: Item; act?: undefined } | { act: Act; item?: ServiceItem; query?: string };

/** Group is one titled section of search's results. */
export interface Group {
  title: string;
  /** The count shown beside the title, or 0 to show none. */
  count: number;
  rows: Row[];
}

/** Result is what search shows for a query. */
export interface Result {
  mode: Mode;
  groups: Group[];
  /** In `move` mode, the service that moves. */
  service?: ServiceItem;
  /** The word to underline in names. */
  mark: string;
}

/** PER is how many of a kind a query shows. */
export const PER = 5;

/** words splits a query into its lowercase words. */
export const words = (q: string) => q.toLowerCase().split(/\s+/).filter(Boolean);

const escRe = (s: string) => s.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");

/**
 * score ranks an item for the words typed: 0 when one is missing, else
 * higher the closer its name is to the first: equal, a prefix, the start
 * of a part ("feat-x" for "x"), inside, or only in its other words.
 */
export function score(item: { name: string; text: string }, ws: string[]): number {
  const name = item.name.toLowerCase();
  const all = name + " " + item.text.toLowerCase();
  if (!ws.every((w) => all.includes(w))) return 0;
  const w = ws[0];
  if (w === undefined) return 0;
  if (name === w) return 100;
  if (name.startsWith(w)) return 80;
  if (new RegExp("[-/ .]" + escRe(w)).test(name)) return 60;
  if (name.includes(w)) return 40;
  return 10;
}

/** ranked is the items that match, best first, in their own order otherwise. */
export function ranked<T extends { name: string; text: string }>(list: T[], ws: string[]): T[] {
  return list
    .map((it, i) => ({ it, s: score(it, ws), i }))
    .filter((x) => x.s > 0)
    .sort((a, b) => b.s - a.s || a.i - b.i)
    .map((x) => x.it);
}

const MOVE = /^move\s+(\S+)(?:\s+to\b\s*(.*))?$/i;

const rowsOf = (list: Item[]): Row[] => list.map((item) => ({ item }));

/**
 * find answers a query over the items. `recent` is the keys opened lately,
 * newest first. The kinds keep their order, except that the one with the
 * closest match comes first.
 */
export function find(q: string, x: Items, recent: string[]): Result {
  q = q.trim();
  const mv = MOVE.exec(q);
  const svc = mv ? ranked(x.services, [mv[1]!.toLowerCase()])[0] : undefined;
  if (svc) return { mode: "move", service: svc, groups: moveGroups(svc, x.machines, words(mv?.[2] ?? "")), mark: "" };
  const groups: Group[] = [];
  const add = (title: string, list: Item[], count = 0) => {
    if (list.length) groups.push({ title, count, rows: rowsOf(list) });
  };
  if (!q) {
    const every: Item[] = [...x.projects, ...x.services, ...x.machines, ...x.worktrees, ...x.suggested, ...x.goto];
    add(
      "Recent",
      recent.map((k) => every.find((i) => i.key === k)).filter((i): i is Item => !!i),
    );
    add("Suggested", x.suggested);
    add("Go to", x.goto);
    return { mode: "find", groups, mark: "" };
  }
  const ws = words(q);
  const kinds: [string, Item[], boolean][] = [
    ["Projects", x.projects, true],
    ["Services", x.services, true],
    ["Machines", x.machines, true],
    ["Worktrees", x.worktrees, true],
    ["Go to", x.goto, false],
  ];
  const found = kinds
    .map(([title, list, counted], i) => {
      const all = ranked(list, ws);
      return { title, all, counted, i, top: all[0] ? score(all[0], ws) : 0 };
    })
    .sort((a, b) => b.top - a.top || a.i - b.i);
  let n = 0;
  for (const g of found) {
    n += g.all.length;
    add(g.title, g.all.slice(0, PER), g.counted ? g.all.length : 0);
  }
  const best = ranked(x.services, ws)[0];
  if (best && score(best, ws) >= 40) {
    const acts: Act[] = best.forked ? ["move", "unfork", "logs"] : ["move", "logs"];
    groups.push({ title: "Actions", count: 0, rows: acts.map((act) => ({ act, item: best })) });
  }
  if (!n)
    return { mode: "none", groups: [{ title: "Look in", count: 0, rows: [{ act: "look", query: q }] }], mark: "" };
  return { mode: "find", groups, mark: ws[0] ?? "" };
}

/** moveGroups is the machines a service could move to, this person's then the team's. */
export function moveGroups(svc: ServiceItem, machines: MachineItem[], ws: string[]): Group[] {
  const fits = (m: MachineItem) => m.node !== svc.node && !m.down && (!ws.length || score(m, ws) > 0);
  const out: Group[] = [];
  const mine = machines.filter((m) => !m.team && fits(m));
  const team = machines.filter((m) => m.team && fits(m));
  if (mine.length) out.push({ title: "Your machines", count: 0, rows: rowsOf(mine) });
  if (team.length) out.push({ title: "Team servers", count: team.length, rows: rowsOf(team) });
  return out;
}

const RECENT = "displacer-search-recent";

/** recent is what search opened lately, kept in this web view. */
export function recent(): string[] {
  try {
    const v: unknown = JSON.parse(localStorage.getItem(RECENT) ?? "[]");
    return Array.isArray(v) ? v.filter((k): k is string => typeof k === "string") : [];
  } catch {
    return [];
  }
}

/** remember puts key at the front of {@link recent}, keeping the last six. */
export function remember(key: string): void {
  try {
    localStorage.setItem(RECENT, JSON.stringify([key, ...recent().filter((k) => k !== key)].slice(0, 6)));
  } catch {
    /* storage is unavailable: nothing is remembered */
  }
}
