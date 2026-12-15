/**
 * Sessions: Activity's grouping of events. Each instance's events, in time
 * order, are cut into sessions where they pause for {@link sessionGap}, and
 * wherever a coding agent connects or disconnects. An agent's session runs
 * from its connect to its disconnect, however quiet. A session takes the
 * agent that connected in it, or the one attached to its instance now; one
 * without an agent is the person's. Its changes come from the events' own
 * fields (kind, service, from, to, outcome), which the daemon fills in for
 * old logs too.
 *
 * @module
 */
import type { Event } from "../api/gen/controller";
import type { CodingAgent, ProjectInfo } from "../api/gen/daemon";

/** sessionGap is the pause that ends a session no agent holds open. */
export const sessionGap = 30 * 60_000;

/** liveFor is how long a change in progress counts as live with no word since. */
export const liveFor = 15 * 60_000;

/** ChangeKind is what a change did to a service. */
export type ChangeKind = "fork" | "new" | "build" | "rebuild" | "remove" | "restart" | "move" | "start";
/** ChangeState is a change's state: done (""), in progress or failed. */
export type ChangeState = "" | "live" | "ko";

/** Outcome is how a session went as a whole. */
export type Outcome = "done" | "live" | "failed";

/** Change is one service's change in a session: before, then after. */
export interface Change {
  kind: ChangeKind;
  svc: string;
  /** From is the machine a move left; "" for other changes. */
  from: string;
  /** To is the machine the service runs on after the change. */
  to: string;
  state: ChangeState;
  at: number;
}

/** Failure is what went wrong: the service, the step when known, and the error. */
export interface Failure {
  svc: string;
  step: string;
  err: string;
}

/** Session is one stretch of work in one instance. */
export interface Session {
  /** ID is stable and unique: the instance and its first event's time. */
  id: string;
  /** The instance ID, like shop or shop.feat-billing. */
  inst: string;
  project: string;
  /** The branch; "" for a project's base. */
  branch: string;
  /** The coding agent's name as events give it; "" is the person. */
  agent: string;
  t0: number;
  t1: number;
  /** Open says an agent still holds the session, so it runs to now. */
  open: boolean;
  /** Its events, calls included, in order. */
  events: Event[];
  changes: Change[];
  outcome: Outcome;
  fail?: Failure;
  /** What the live change is doing: "moving", "copying" and so on. */
  liveStep: string;
  /** The agent's tool calls, in order. */
  calls: Event[];
}

/** liveWords says what each kind of change in progress is doing. */
export const liveWords: Record<ChangeKind, string> = {
  fork: "copying",
  new: "starting",
  build: "building",
  rebuild: "rebuilding",
  move: "moving",
  start: "starting",
  restart: "restarting",
  remove: "removing",
};

const at = (e: Event) => Date.parse(e.time);

/**
 * sessionsOf cuts events (calls among them, in any order) into sessions,
 * newest first. agents are the coding agents attached now; projects name
 * each instance's project and branch.
 */
export function sessionsOf(events: Event[], agents: CodingAgent[], projects: ProjectInfo[], now: number): Session[] {
  const byInst = new Map<string, Event[]>();
  for (const e of events) {
    if (!e.project) continue;
    let es = byInst.get(e.project);
    if (!es) byInst.set(e.project, (es = []));
    es.push(e);
  }
  const out: Session[] = [];
  for (const [inst, es] of byInst) {
    es.sort((a, b) => at(a) - at(b));
    const ss = cut(inst, es);
    attachNow(ss, inst, agents);
    const [project, branch] = instanceName(inst, projects);
    const where = new Map<string, string>();
    for (const s of ss) {
      s.project = project;
      s.branch = branch;
      read(s, now, where);
    }
    out.push(...ss);
  }
  return out.sort((a, b) => b.t0 - a.t0);
}

/**
 * cut splits one instance's events, in time order, into sessions. `held`
 * says an agent's connect opened the current session and no disconnect has
 * closed it yet, so no pause ends it. A disconnect closes it, and the next
 * event starts a new one.
 */
function cut(inst: string, es: Event[]): Session[] {
  const out: Session[] = [];
  let cur: Session | null = null;
  let held = false;
  const ids = new Map<string, number>();
  const start = (e: Event): Session => {
    const s: Session = {
      id: idOf(inst, at(e), ids),
      inst,
      project: "",
      branch: "",
      agent: "",
      t0: at(e),
      t1: at(e),
      open: false,
      events: [],
      changes: [],
      outcome: "done",
      liveStep: "",
      calls: [],
    };
    out.push(s);
    held = false;
    return s;
  };
  for (const e of es) {
    const t = at(e);
    if (e.kind === "coding") {
      if (e.outcome === "started") {
        if (!cur || held || cur.agent || t - cur.t1 > sessionGap) cur = start(e);
        cur.agent = e.agent ?? "";
        held = true;
      } else if (cur && held) {
        cur.events.push(e);
        cur.t1 = t;
        held = false;
        cur = null;
        continue;
      }
    }
    if (!cur || (!held && t - cur.t1 > sessionGap)) cur = start(e);
    cur.events.push(e);
    cur.t1 = t;
  }
  if (cur && held) cur.open = true;
  return out;
}

/**
 * idOf is a session's ID: its instance and its first event's time. Agents
 * that connect in the same millisecond, as they all do when the daemon
 * restarts, start sessions at one time, so a later one takes "#2", "#3".
 */
function idOf(inst: string, t: number, seen: Map<string, number>): string {
  const id = `${inst}@${new Date(t).toISOString()}`;
  const n = (seen.get(id) ?? 0) + 1;
  seen.set(id, n);
  return n === 1 ? id : `${id}#${n}`;
}

/**
 * quiet says a session did nothing to show: it's over, changed no service,
 * made no calls and didn't fail. An agent that connected and left is one,
 * and so is a project starting again when the daemon restarts.
 */
export function quiet(s: Session): boolean {
  return !s.open && !s.changes.length && !s.calls.length && !s.fail && s.outcome !== "failed";
}

/** attachNow gives the instance's newest session the agent attached to it now, if the events lost its connect. */
function attachNow(ss: Session[], inst: string, agents: CodingAgent[]): void {
  const last = ss[ss.length - 1];
  if (!last) return;
  for (const a of agents) {
    if (a.instance !== inst || Date.parse(a.since) > last.t1 + sessionGap) continue;
    const name = a.title || a.client;
    if (!last.agent || last.agent === name) {
      last.agent = name;
      last.open = true;
    }
    return;
  }
}

/** instanceName is an instance's project and branch: from the daemon's projects, or from its ID when it is gone. */
export function instanceName(inst: string, projects: ProjectInfo[]): [string, string] {
  const p = projects.find((p) => p.name === inst);
  if (p) {
    if (!p.branch && p.instance && p.name !== p.project) return [p.project, p.instance];
    return [p.project, p.branch ?? ""];
  }
  const i = inst.indexOf(".");
  return i < 0 ? [inst, ""] : [inst.slice(0, i), inst.slice(i + 1)];
}

/**
 * read fills in a session's changes, outcome and live step from its events.
 * `where` carries where each service runs from one session to the next. A
 * change still in progress with no word for {@link liveFor} is shown as
 * settled, since nothing says whether it finished.
 */
function read(s: Session, now: number, where: Map<string, string>): void {
  const r = new Reader(s, where);
  for (const e of s.events) r.event(e);
  let live = false;
  for (const c of s.changes) {
    if (c.state !== "live") continue;
    if (now - s.t1 > liveFor) {
      c.state = "";
      continue;
    }
    live = true;
    s.liveStep = liveWords[c.kind];
  }
  s.outcome = s.fail ? "failed" : live ? "live" : "done";
  if (s.open || live) s.t1 = now;
}

const changeKinds: Record<string, ChangeKind> = { move: "move", rebuild: "rebuild", fork: "fork", unfork: "remove" };

/** Reader reads a session's events into its changes, carrying where each service runs. */
class Reader {
  /** Services asked for by displacer_need: a start of one is a new service. */
  private needed = new Set<string>();

  constructor(
    private s: Session,
    private where: Map<string, string>,
  ) {}

  event(e: Event): void {
    const svc = e.service ?? "";
    if (e.call) {
      this.s.calls.push(e);
      return;
    }
    const kind = changeKinds[e.kind ?? ""];
    if (kind && svc) {
      this.change(e, kind, svc);
      return;
    }
    if (e.state === "failed") {
      this.s.fail = { svc: "", step: "", err: e.message };
      return;
    }
    if (e.outcome === "failed" && svc) {
      this.fail(e, undefined, svc, e.step ?? "", e.error || e.message);
      return;
    }
    if (!svc) return;
    switch (e.kind) {
      case "need":
        if (e.outcome !== "done") this.needed.add(svc);
        return;
      case "build":
        if (!this.find(svc)) this.set(e, this.started(svc, "build"), svc, "", e.to ?? "", "live");
        return;
      case "running": {
        this.where.set(svc, e.to ?? "");
        const c = this.find(svc);
        if (c) {
          if (c.state === "live") c.state = "";
        } else this.set(e, this.started(svc, "start"), svc, "", e.to ?? "", "");
        return;
      }
    }
  }

  private change(e: Event, kind: ChangeKind, svc: string): void {
    const from = e.from || this.where.get(svc) || "";
    const to = e.to ?? "";
    switch (e.outcome) {
      case "started":
        this.set(e, kind, svc, from, to, "live");
        return;
      case "done":
        if (kind === "remove") this.set(e, kind, svc, "", to || this.forkedOn(svc), "");
        else this.finish(e, svc, to, kind);
        return;
      case "failed":
        this.fail(e, kind, svc, e.step ?? "", e.error || e.message, to);
    }
  }

  private started(svc: string, kind: ChangeKind): ChangeKind {
    return this.needed.has(svc) ? "new" : kind;
  }

  /** set records a change, replacing the service's last change of that kind (or a start, or one in progress). */
  private set(e: Event, kind: ChangeKind, svc: string, from: string, to: string, state: ChangeState): void {
    if (kind === "move" && from === to) from = "";
    const cs = this.s.changes;
    for (let i = cs.length - 1; i >= 0; i--) {
      const c = cs[i]!;
      if (
        c.svc === svc &&
        (c.kind === kind || c.kind === "start" || c.kind === "build" || (c.state === "live" && kind !== "move"))
      ) {
        cs[i] = { kind, svc, from: from || c.from, to, state, at: at(e) };
        this.settle(svc, state);
        return;
      }
    }
    cs.push({ kind, svc, from, to, state, at: at(e) });
    this.settle(svc, state);
    if (to && state !== "ko") this.where.set(svc, to);
  }

  /** settle clears a failure the service got over. */
  private settle(svc: string, state: ChangeState): void {
    if (state !== "ko" && this.s.fail?.svc === svc) this.s.fail = undefined;
  }

  /** finish marks the service's change in progress done, or records one. */
  private finish(e: Event, svc: string, on: string, kind: ChangeKind): void {
    const c = this.find(svc);
    if (c && c.state === "live") {
      c.state = "";
      if (on) c.to = on;
      this.where.set(svc, c.to);
      this.settle(svc, "");
      return;
    }
    this.set(e, kind, svc, this.where.get(svc) ?? "", on, "");
  }

  /** fail marks the service's change failed (or records a failed one of kind) and remembers why. */
  private fail(e: Event, kind: ChangeKind | undefined, svc: string, step: string, err: string, to = ""): void {
    const c = this.find(svc);
    if (c && (!kind || c.kind === kind)) c.state = "ko";
    else {
      const here = this.where.get(svc) ?? "";
      this.s.changes.push({ kind: kind ?? "rebuild", svc, from: here, to: to || here, state: "ko", at: at(e) });
    }
    this.s.fail = { svc, step, err };
  }

  private find(svc: string): Change | undefined {
    for (let i = this.s.changes.length - 1; i >= 0; i--) if (this.s.changes[i]!.svc === svc) return this.s.changes[i];
    return undefined;
  }

  private forkedOn(svc: string): string {
    for (let i = this.s.changes.length - 1; i >= 0; i--) {
      const c = this.s.changes[i]!;
      if (c.svc === svc && c.kind === "fork") return c.to;
    }
    return this.where.get(svc) ?? "";
  }
}
