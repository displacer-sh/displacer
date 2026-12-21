/**
 * A machine's page laid out: what it is and how it's reached, its CPU,
 * memory and disk, what of yours runs there by project and worktree, the
 * link, and what happened there lately. When it's down, the page says since
 * when and why, and what's stranded there. When it's empty, it offers to
 * move a service there.
 *
 * @module
 */
import type { Event } from "../api/gen/controller";
import type { CodingAgent } from "../api/gen/daemon";
import type { Mark } from "../api/gen/marks";
import { agentMark, type AgentMark } from "../overview/agents";
import { clock, num } from "../overview/format";
import { downFor } from "../map/format";
import { accountName } from "../shell/side";
import { coresText, isHub, ownServices, type Card, type In } from "./model";
import { gbPerCell, glyphCells } from "./glyph";

const GB = 1 << 30;

/** Attempt is one way the daemon tried to reach a machine that's down. */
export interface Attempt {
  /** The way: "direct" or "relayed". */
  way: string;
  addr: string;
  err: string;
}

/** Unreach is why a machine is down: since when, what was tried, why it failed and what to do. */
export interface Unreach {
  /** The time it went down, like "15:04". */
  since: string;
  /** How long it's been down, like "14 min". */
  for: string;
  attempts: Attempt[];
  why: string;
  fix: string;
}

/** StatCard is one of a machine's CPU, memory and disk cards. */
export interface StatCard {
  label: string;
  free: string;
  of: string;
  unit: string;
  /** The bar's fill in percent. */
  fill: number;
  trace: number[];
  cap: string;
  known: boolean;
}

/** Row is one service on the machine. */
export interface Row {
  mark: Mark;
  name: string;
  port: string;
  own: boolean;
  busy: string;
  search: string;
}

/** Instance is a project's base or one worktree, with its services on the machine. */
export interface Instance {
  label: string;
  id: string;
  base: boolean;
  /** The number of a worktree's own copies here. */
  own: number;
  agent?: AgentMark;
  rows: Row[];
}

/** Block is one project's part of the machine, by instance. */
export interface Block {
  project: string;
  id: string;
  worktrees: number;
  agents: AgentMark[];
  live: boolean;
  /** The service marks shown while the block is folded. */
  marks: Mark[];
  n: number;
  instances: Instance[];
}

/** MoveItem is a service of yours on another machine that could move here. */
export interface MoveItem {
  id: string;
  service: string;
  where: string;
}

/** Detail is everything a machine's page draws. */
export interface Detail {
  card: Card;
  kind: string;
  person: string;
  /** The services' heading: "Running", or "Stranded" while it's down. */
  label: string;
  unreach?: Unreach;
  stats: StatCard[];
  projects: Block[];
  /** The cells its memory gives, for the empty glyph. */
  slots: number;
  cores: number;
  moveHere: MoveItem[];
  moveTo: { node: string; name: string }[];
  canRemove: boolean;
  /** The link; why and fix warn that its address may not last (the daemon's addrWhy). */
  link?: { path: string; addr: string; via: string; print: string; why: string; fix: string };
  recent: { time: string; message: string; project: string }[];
}

/** shortPrint is a certificate fingerprint's start, in groups of four: enough to tell two apart. */
export function shortPrint(fp: string): string {
  const s = fp.replaceAll(":", "").toLowerCase().slice(0, 16);
  return (s.match(/.{1,4}/g) ?? []).join(" ");
}

/** statCards are CPU, memory and disk from a machine's samples. */
export function statCards(c: Card): StatCard[] {
  const s = c.sample;
  const none = (label: string, unit: string, cap = ""): StatCard => ({
    label,
    free: "—",
    of: "",
    unit,
    fill: 0,
    trace: [],
    cap,
    known: false,
  });
  if (!s)
    return [none("CPU", "cores free"), none("Memory", "GB free"), none("Disk", "GB used", "images, volumes, cache")];
  const pct = (u: number, t: number) => (t > 0 ? (100 * u) / t : 0);
  const disk: StatCard = s.diskTotal
    ? {
        label: "Disk",
        free: num((s.diskTotal - Math.min(s.diskUsed, s.diskTotal)) / GB),
        of: num(s.diskTotal / GB),
        unit: "GB free",
        fill: pct(s.diskUsed, s.diskTotal),
        trace: [],
        cap: "images, volumes, cache",
        known: true,
      }
    : { ...none("Disk", "GB used", "images, volumes, cache"), free: num(s.diskUsed / GB), known: true };
  return [
    {
      label: "CPU",
      free: num(s.cpus * (1 - s.cpuPercent / 100)),
      of: String(s.cpus),
      unit: "cores free",
      fill: s.cpuPercent,
      trace: c.cpuTrace,
      cap: "",
      known: true,
    },
    {
      label: "Memory",
      free: num((s.memTotal - Math.min(s.memUsed, s.memTotal)) / GB),
      of: num(s.memTotal / GB),
      unit: "GB free",
      fill: pct(s.memUsed, s.memTotal),
      trace: c.memTrace,
      cap: "",
      known: true,
    },
    disk,
  ];
}

function agentsBy(agents: CodingAgent[] | undefined): Map<string, AgentMark> {
  return new Map((agents ?? []).filter((a) => a.instance).map((a) => [a.instance!, agentMark(a)]));
}

/** projectBlocks are what runs on machine by project, then worktree (main first); the biggest first. */
export function projectBlocks(x: In, machine: string): Block[] {
  const agents = agentsBy(x.info.codingAgents);
  const out: Block[] = [];
  for (const p of x.info.projects ?? []) {
    const st = x.statuses[p.name];
    if (!st) continue;
    const base = !st.base;
    const ib: Instance = { label: base ? "main" : st.branch || st.instance, id: st.id, base, own: 0, rows: [] };
    for (const svc of st.services ?? []) {
      if (svc.placement !== machine || (!base && !svc.forked)) continue;
      ib.rows.push({
        mark: x.marks[st.id]?.[svc.service] ?? { cat: "container", title: svc.service },
        name: svc.service,
        port: svc.ports?.length ? `:${svc.ports[0]}` : "",
        own: svc.forked,
        busy: svc.busy ?? "",
        search: `${svc.service} ${st.project} ${ib.label}`.toLowerCase(),
      });
    }
    if (!ib.rows.length) continue;
    if (!base) ib.own = ib.rows.length;
    ib.agent = agents.get(st.id);
    let b = out.find((b) => b.project === st.project);
    if (!b) {
      b = {
        project: st.project,
        id: st.base || st.id,
        worktrees: 0,
        agents: [],
        live: false,
        marks: [],
        n: 0,
        instances: [],
      };
      out.push(b);
    }
    b.worktrees++;
    b.n += ib.rows.length;
    if (ib.agent) b.agents.push(ib.agent);
    for (const r of ib.rows) {
      if (r.busy) b.live = true;
      const known = b.instances.some((i) => i.rows.some((y) => y.name === r.name));
      if (b.marks.length < 6 && !known && !b.marks.includes(r.mark)) b.marks.push(r.mark);
    }
    if (base) b.instances.unshift(ib);
    else b.instances.push(ib);
  }
  return out.sort((a, b) => b.n - a.n);
}

/** movable are services of yours on other machines that could move here: a dozen at most. */
export function movable(x: In, machine: string): MoveItem[] {
  const out: MoveItem[] = [];
  ownServices(x.info, x.statuses, (st, svc) => {
    if (svc.placement === machine || out.length >= 12 || svc.busy) return;
    const where = st.branch && st.base ? `${st.project} · ${st.branch}` : st.project;
    out.push({ id: st.id, service: svc.service, where });
  });
  return out;
}

/** recentOn is the latest events that name this machine, newest first: six at most. */
export function recentOn(events: Event[], c: Card): Detail["recent"] {
  const out: Detail["recent"] = [];
  for (let i = events.length - 1; i >= 0 && out.length < 6; i--) {
    const e = events[i]!;
    if (e.message.includes(c.id) || (c.name !== c.id && e.message.includes(c.name)))
      out.push({ time: clock(e.time), message: e.message, project: e.project ?? "" });
  }
  return out;
}

/** detail is a machine's page, or undefined when there's no such machine. */
export function detail(x: In, cs: Card[], name: string, events: Event[], now = Date.now()): Detail | undefined {
  const c = cs.find((c) => c.id === name);
  if (!c) return undefined;
  const a = (x.info.agents ?? []).find((a) => a.name === name && !isHub(a.name));
  const rec = (x.records ?? []).find((r) => r.name === name);
  const s = c.sample;
  let kind = c.kind;
  if (s?.cpus && rec?.tags?.length) kind += ` · ${coresText(s.cpus)} · ${num(s.memTotal / GB)} GB`;
  const d: Detail = {
    card: c,
    kind,
    person: c.local ? accountName(x.team?.identity ?? "") : "",
    label: c.down ? "Stranded" : "Running",
    stats: statCards(c),
    projects: projectBlocks(x, name),
    slots: s ? Math.min(glyphCells, Math.floor(s.memTotal / GB / gbPerCell)) : 0,
    cores: s?.cpus ?? 0,
    moveHere: [],
    moveTo: cs.filter((o) => o.id !== name && !o.down && !o.wait).map((o) => ({ node: o.id, name: o.name })),
    canRemove: !c.local && !!rec,
    recent: recentOn(events, c),
  };
  if (c.down && a) {
    d.unreach = {
      since: clock(a.downSince),
      for: downFor(a.downSince, now),
      attempts: ((a.attempts ?? []) as { addr?: string; via?: string; err: string }[]).map((t) =>
        t.via
          ? { way: "relayed", addr: `via ${t.via}`, err: t.err }
          : { way: "direct", addr: t.addr ?? "", err: t.err },
      ),
      why: a.why ?? rec?.why ?? "",
      fix: a.fix ?? rec?.fix ?? "",
    };
  }
  if (c.containers === 0 && !c.down) d.moveHere = movable(x, name);
  if (a && !c.down && !c.wait)
    d.link = {
      path: c.link,
      addr: a.addr,
      via: a.via ?? "",
      print: shortPrint(a.fingerprint ?? ""),
      why: a.addrWhy ?? "",
      fix: a.addrFix ?? "",
    };
  return d;
}
