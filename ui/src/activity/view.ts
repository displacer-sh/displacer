/**
 * What Activity shows of a session, in words, and the small decisions about
 * them: a change's word and glyph, a session's net change, durations, days,
 * the calls folded, and each session's properties for the filters.
 *
 * @module
 */
import type { Event } from "../api/gen/controller";
import type { Change, ChangeKind, Session } from "./sessions";
import { liveWords } from "./sessions";

/** MIN is a minute in milliseconds. */
export const MIN = 60_000;

const doneWords: Record<ChangeKind, string> = {
  fork: "own copy",
  new: "new",
  build: "built",
  rebuild: "rebuilt",
  remove: "removed",
  restart: "restarted",
  move: "moved",
  start: "started",
};
const koWords: Record<ChangeKind, string> = {
  fork: "copy",
  new: "start",
  build: "build",
  rebuild: "rebuild",
  move: "move",
  start: "start",
  restart: "restart",
  remove: "remove",
};
/** glyphs are each change's icon. */
export const glyphs: Record<ChangeKind, string> = {
  fork: "own-copy",
  new: "new",
  build: "rebuild",
  rebuild: "rebuild",
  remove: "remove",
  restart: "restart",
  move: "move",
  start: "play",
};

/** doneWord is a kind's word once done: the Change filter's values. */
export const doneWord = (k: ChangeKind): string => doneWords[k];

/** changeWord is a change's word in its state. */
export function changeWord(c: Change): string {
  if (c.state === "live") return liveWords[c.kind];
  if (c.state === "ko") return koWords[c.kind];
  return doneWords[c.kind];
}

const plural = (n: number, word: string) => (n === 1 ? `1 ${word}` : `${n} ${word}s`);

/** net is what a session changed, in a few words: "2 own copies · 1 move". */
export function net(cs: Change[]): string {
  const n = new Map<ChangeKind, number>();
  for (const c of cs) if (c.state !== "ko") n.set(c.kind, (n.get(c.kind) ?? 0) + 1);
  const parts = [...n].map(([k, v]) => {
    if (k === "fork") return v === 1 ? "1 own copy" : `${v} own copies`;
    if (k === "move") return plural(v, "move");
    return `${v} ${doneWords[k]}`;
  });
  return parts.length ? parts.join(" · ") : "no change";
}

/** dur is a session's length as the list shows it: <1 min, 12 min, 1 h 05. */
export function dur(ms: number): string {
  const m = Math.floor(ms / MIN);
  if (m < 1) return "<1 min";
  if (m < 60) return `${m} min`;
  return `${Math.floor(m / 60)} h ${String(m % 60).padStart(2, "0")}`;
}

/** hm is a time as 9:05 (the histogram, the range). */
export const hm = (ms: number): string => {
  const d = new Date(ms);
  return `${d.getHours()}:${String(d.getMinutes()).padStart(2, "0")}`;
};

/** clock is a time as 09:05, or 09:05:12 with seconds. */
export function clock(ms: number, seconds = false): string {
  const d = new Date(ms);
  const p = (n: number) => String(n).padStart(2, "0");
  return `${p(d.getHours())}:${p(d.getMinutes())}${seconds ? ":" + p(d.getSeconds()) : ""}`;
}

/** dayShort is a day's short name: Mon. */
export const dayShort = (ms: number): string => new Date(ms).toLocaleDateString("en-GB", { weekday: "short" });

/** day is t's local day as a key, a name (Today, Yesterday, Monday) and a date (Sat 12 Dec). */
export function day(t: number, now: number): { key: string; name: string; date: string } {
  const d = new Date(t);
  const start = (x: Date) => new Date(x.getFullYear(), x.getMonth(), x.getDate()).getTime();
  const days = Math.round((start(new Date(now)) - start(d)) / 86_400_000);
  const name = days === 0 ? "Today" : days === 1 ? "Yesterday" : d.toLocaleDateString("en-GB", { weekday: "long" });
  const p = (n: number) => String(n).padStart(2, "0");
  return {
    key: `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}`,
    name,
    date: d.toLocaleDateString("en-GB", { weekday: "short", day: "numeric", month: "short" }).replace(",", ""),
  };
}

/** when is a session's span as its panel says it: "Today 13:31 – 13:52", "… – now". */
export function when(s: Session, open: boolean, now: number): string {
  const start = clock(s.t0);
  let w = `${day(s.t0, now).name} ${start}`;
  const end = clock(s.t1);
  if (open) w += " – now";
  else if (end !== start) w += ` – ${end}`;
  return w;
}

/** readOnly are the tools that change nothing: a run of them folds. */
const readOnly = new Set(["displacer_status", "displacer_logs", "displacer_advice"]);
/** foldRun is the shortest run of read-only calls that folds. */
const foldRun = 3;
/** keyArgs are the arguments a call's row shows. */
const keyArgs = ["service", "placement", "intent"];

/** CallRow is one coding agent's tool call as its row shows it. */
export interface CallRow {
  id: string;
  time: string;
  tool: string;
  key: string;
  args: [string, string][];
  result: string;
  err: string;
  dur: string;
}

/** Fold is a run of read-only calls folded into one row. */
export interface Fold {
  id: string;
  time: string;
  until: string;
  tally: string;
  kids: CallRow[];
}

/** callDur is a call's duration: 0.2 s, 34.0 s, 1:12. */
export function callDur(ms: number): string {
  if (ms < MIN) return `${(ms / 1000).toFixed(1)} s`;
  const s = Math.floor(ms / 1000);
  return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, "0")}`;
}

function callRow(e: Event, id: string): CallRow {
  const c = e.call!;
  const args = c.args ?? {};
  return {
    id,
    time: clock(Date.parse(e.time)),
    tool: c.tool,
    key: keyArgs
      .filter((k) => k in args)
      .map((k) => String(args[k]))
      .join(" "),
    args: Object.keys(args)
      .sort()
      .map((k) => [k, String(args[k])]),
    result: c.result ?? "",
    err: c.error ?? "",
    dur: callDur(c.ms),
  };
}

/** tally is a folded run in a few words: "logs ×5 · status ×4 · +1". */
export function tally(run: CallRow[]): string {
  const n = new Map<string, number>();
  for (const c of run) n.set(c.tool, (n.get(c.tool) ?? 0) + 1);
  const order = [...n.keys()].sort((a, b) => n.get(b)! - n.get(a)!);
  const parts = order.slice(0, 2).map((t) => `${t.replace(/^displacer_/, "")} ×${n.get(t)}`);
  const rest = order.slice(2).reduce((a, t) => a + n.get(t)!, 0);
  if (rest) parts.push(`+${rest}`);
  return parts.join(" · ");
}

/** callsOf is a session's calls as rows, folding runs of read-only ones. */
export function callsOf(s: Session): (CallRow | Fold)[] {
  const out: (CallRow | Fold)[] = [];
  let run: CallRow[] = [];
  const flush = () => {
    if (run.length >= foldRun)
      out.push({
        id: run[0]!.id + "-f",
        time: run[0]!.time,
        until: run[run.length - 1]!.time,
        tally: tally(run),
        kids: run,
      });
    else out.push(...run);
    run = [];
  };
  s.calls.forEach((e, i) => {
    const c = callRow(e, `${s.id}-${i}`);
    if (readOnly.has(c.tool) && !c.err) {
      run.push(c);
      return;
    }
    flush();
    out.push(c);
  });
  flush();
  return out;
}

/** isFold says a call row is a fold. */
export const isFold = (r: CallRow | Fold): r is Fold => "kids" in r;

/** ko is whether an event reports a problem. */
export const ko = (e: Event): boolean => e.outcome === "failed" || e.state === "failed" || !!e.call?.error;
