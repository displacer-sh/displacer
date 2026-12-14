/**
 * A session as Activity's list and panel show it: its rows' words, its
 * changes as chips (before, the change, after), its calls folded, and the
 * properties the filters and the histogram read.
 *
 * @module
 */
import type { Status } from "../api/gen/controller";
import type { Info } from "../api/gen/daemon";
import type { Mark } from "../api/gen/marks";
import { thisMac } from "../shell/side";
import { paths } from "../shell/views";
import type { Change, ChangeKind, ChangeState, Outcome, Session } from "./sessions";
import { callsOf, changeWord, clock, day, doneWord, dur, glyphs, ko, net, when, type CallRow, type Fold } from "./view";

/** Host is a machine as a change's before or after shows it. */
export interface Host {
  name: string;
  /** Its vendor mark's key; "" for none. */
  host: string;
  /** Mains marks main's copy: what an own copy was borrowed from. */
  mains?: boolean;
  /** Nil marks no machine at all, as before a new service. */
  nil?: boolean;
}

/** Chip is one change in a session as its row and panel show it: before, the change, after. */
export interface Chip {
  svc: string;
  mark?: Mark;
  kind: ChangeKind;
  state: ChangeState;
  word: string;
  glyph: string;
  /** From is the machine a move left, by its display name; "" for other changes. */
  from: string;
  /** To is the machine a move went to, by its display name; "" for other changes. */
  to: string;
  before: Host;
  after: Host;
}

/** Item is one session as Activity's list, panel, filters and histogram read it. */
export interface Item {
  s: Session;
  id: string;
  project: string;
  /** The branch, or "main". */
  wt: string;
  /** The agent's shown name, or "you". */
  agent: string;
  /** The agent's mark; undefined for the person. */
  agentMark?: Mark;
  out: Outcome;
  /** Open sessions run to now, so their duration ticks. */
  open: boolean;
  chips: Chip[];
  /** The number of events. */
  n: number;
  start: string;
  when: string;
  net: string;
  fail?: { svc: string; step: string; err: string; logs: string };
  calls: (CallRow | Fold)[];
  ncalls: number;
  events: { id: string; time: string; msg: string; ko: boolean }[];
  day: { key: string; name: string; date: string };
  machines: string[];
  services: string[];
  kinds: string[];
  /** All the session's words in lower case, for free-text search. */
  text: string;
  /** Each event's time and state: 0 ok, 1 failed, 2 live. */
  ev: [number, 0 | 1 | 2][];
}

/** Fleet is what the model reads about machines and services. */
export interface Fleet {
  info?: Info;
  statuses: Record<string, Status>;
  agents: Record<string, Mark>;
  services: Record<string, Mark>;
}

const add = (xs: string[], x: string) => {
  if (!xs.includes(x)) xs.push(x);
};

/** machineName is a machine as people know it: this one is This Mac. */
export const machineName = (f: Fleet, n: string): string => (n && n === f.info?.node ? thisMac : n);

/** hostOf is a machine's vendor mark key. */
export function hostOf(f: Fleet, n: string): string {
  if (n === f.info?.node) return f.info?.host ?? "";
  return f.info?.agents?.find((a) => a.name === n)?.host ?? "";
}

/** agentOf is a session's agent as shown: its mark and name, or the person. */
export function agentOf(f: Fleet, name: string): { name: string; mark?: Mark } {
  if (!name) return { name: "you" };
  const m = f.agents[name] ?? { cat: "agent", title: name };
  return { name: m.title || name, mark: m };
}

/** itemOf is session s as the page shows it. */
export function itemOf(s: Session, f: Fleet, now: number): Item {
  const open = s.open || s.outcome === "live";
  const agent = agentOf(f, s.agent);
  const it: Item = {
    s,
    id: s.id,
    project: s.project,
    wt: s.branch || "main",
    agent: agent.name,
    agentMark: agent.mark,
    out: s.outcome,
    open,
    chips: s.changes.map((c) => chipOf(s, c, f)),
    n: s.events.length,
    start: clock(s.t0),
    when: when(s, open, now),
    net: net(s.changes),
    calls: callsOf(s),
    ncalls: s.calls.length,
    events: [],
    day: day(s.t0, now),
    machines: [],
    services: [],
    kinds: [],
    text: "",
    ev: [],
  };
  if (s.fail) it.fail = { ...s.fail, logs: s.fail.svc ? paths.logs(s.inst, s.fail.svc) : "" };
  const words = [it.wt, it.agent, s.project];
  for (const c of s.changes) {
    add(it.services, c.svc);
    add(it.kinds, doneWord(c.kind));
    for (const h of [c.from, c.to]) if (h) add(it.machines, machineName(f, h));
    words.push(c.svc);
  }
  let liveFrom = 0;
  for (const c of s.changes) if (c.state === "live" && (!liveFrom || c.at < liveFrom)) liveFrom = c.at;
  s.events.forEach((e, i) => {
    const bad = ko(e);
    const t = Date.parse(e.time);
    if (!e.call) it.events.push({ id: `${s.id}#${i}`, time: clock(t, true), msg: e.message, ko: bad });
    it.ev.push([t, bad ? 1 : liveFrom && t >= liveFrom ? 2 : 0]);
    words.push(e.message);
  });
  it.text = words.join(" ").toLowerCase();
  return it;
}

function chipOf(s: Session, c: Change, f: Fleet): Chip {
  const ch: Chip = {
    svc: c.svc,
    mark: f.services[`${s.inst}/${c.svc}`],
    kind: c.kind,
    state: c.state,
    word: changeWord(c),
    glyph: glyphs[c.kind],
    from: c.kind === "move" && c.from ? machineName(f, c.from) : "",
    to: c.kind === "move" ? machineName(f, c.to) : "",
    before: none,
    after: none,
  };
  const host = (n: string, mains = false): Host => (n ? { name: machineName(f, n), host: hostOf(f, n), mains } : none);
  const to = host(c.to);
  const main = host(baseNode(f, s.project, c.svc, c.to), true);
  switch (c.kind) {
    case "move":
      [ch.before, ch.after] = [c.from ? host(c.from) : none, to];
      break;
    case "fork":
      [ch.before, ch.after] = [main, to];
      break;
    case "new":
    case "build":
    case "start":
      [ch.before, ch.after] = [{ name: "none", host: "", nil: true }, to];
      break;
    case "remove":
      [ch.before, ch.after] = [to, main];
      break;
    default:
      [ch.before, ch.after] = [to, to];
  }
  return ch;
}

const none: Host = { name: "unknown", host: "", nil: true };

/** baseNode is where the project's base runs svc: what an own copy is of. */
function baseNode(f: Fleet, project: string, svc: string, fallback: string): string {
  const st = f.statuses[project]?.services?.find((x) => x.service === svc);
  return st?.node || st?.placement || fallback;
}
