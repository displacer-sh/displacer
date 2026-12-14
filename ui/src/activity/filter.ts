/**
 * Activity's filters: property tokens (`project: shop`), free text, and a
 * time range (a preset, or a range brushed on the histogram). Also the
 * histogram's bins over the range.
 *
 * @module
 */
import type { Item } from "./model";
import { MIN } from "./view";

/** Group is how the list groups its sessions. */
export type Group = "day" | "wt" | "none";

/** Prop is a property a filter token can name. */
export type Prop = "project" | "worktree" | "agent" | "outcome" | "machine" | "service" | "change";

/** props are the filter's properties, in its menu's order, with their icons. */
export const props: { key: Prop; label: string; icon: string }[] = [
  { key: "project", label: "Project", icon: "project" },
  { key: "worktree", label: "Worktree", icon: "worktree" },
  { key: "agent", label: "Agent", icon: "agent" },
  { key: "outcome", label: "Outcome", icon: "alert" },
  { key: "machine", label: "Machine", icon: "machines" },
  { key: "service", label: "Service", icon: "box" },
  { key: "change", label: "Change", icon: "rebuild" },
];

/** valuesOf is a session's values of a property. */
export function valuesOf(it: Item, p: Prop): string[] {
  switch (p) {
    case "project":
      return [it.project];
    case "worktree":
      return [it.wt];
    case "agent":
      return [it.agent];
    case "outcome":
      return [it.out];
    case "machine":
      return it.machines;
    case "service":
      return it.services;
    case "change":
      return it.kinds;
  }
}

/** Token is one property filter: property p has value v. */
export interface Token {
  p: Prop;
  v: string;
}

/** matchTokens says every property the tokens name has one of the tokens' values. */
export function matchTokens(it: Item, tokens: Token[]): boolean {
  const by = new Map<Prop, string[]>();
  for (const t of tokens) by.set(t.p, [...(by.get(t.p) ?? []), t.v]);
  return [...by].every(([p, vs]) => valuesOf(it, p).some((v) => vs.includes(v)));
}

/** matchText says every word of text is in the session's text. */
export const matchText = (it: Item, text: string): boolean =>
  !text ||
  text
    .toLowerCase()
    .split(/\s+/)
    .every((w) => it.text.includes(w));

/** Preset is a time range the menu offers. */
export type Preset = "look" | "1h" | "3h" | "24h" | "7d";

/** presets are the ranges the menu offers: how far back, the histogram's bin in minutes, the label. */
export const presets: Record<Preset, { back: number; step: number; label: string }> = {
  look: { back: 0, step: 5, label: "Since you looked" },
  "1h": { back: 60 * MIN, step: 5, label: "Last hour" },
  "3h": { back: 180 * MIN, step: 10, label: "Last 3 hours" },
  "24h": { back: 1440 * MIN, step: 30, label: "Last 24 hours" },
  "7d": { back: 7 * 1440 * MIN, step: 360, label: "Last 7 days" },
};

/** rangeStart is where a preset's range starts. */
export const rangeStart = (p: Preset, now: number, look: number): number =>
  p === "look" ? look : now - presets[p].back;

/** inRange says the session overlaps [a, z]. */
export const inRange = (it: Item, a: number, z: number): boolean => it.s.t1 >= a && it.s.t0 <= z;

/** Bin is one histogram bar: its start time and its events ok, failed (ko) and live (go). */
export interface Bin {
  t: number;
  ok: number;
  ko: number;
  go: number;
}

/** binsOf counts the items' events into bins of step minutes from start to now. w is the bins' span. */
export function binsOf(items: Item[], start: number, now: number, step: number): { bins: Bin[]; w: [number, number] } {
  const ms = step * MIN;
  const a = Math.floor(start / ms) * ms;
  const n = Math.max(1, Math.ceil((now - a) / ms));
  const bins: Bin[] = Array.from({ length: n }, (_, i) => ({ t: a + i * ms, ok: 0, ko: 0, go: 0 }));
  for (const it of items)
    for (const [t, f] of it.ev) {
      const b = bins[Math.floor((t - a) / ms)];
      if (b) b[f === 1 ? "ko" : f === 2 ? "go" : "ok"]++;
    }
  return { bins, w: [a, a + n * ms] };
}
