/**
 * Overview's projects table and Working now: each project with its agents,
 * worktrees, what runs and where, and each coding agent at work, what it's
 * changing now, and for how long.
 *
 * @module
 */
import type { Status } from "../api/gen/controller";
import type { Info } from "../api/gen/daemon";
import { liveText } from "../search/items";
import { thisMac } from "../shell/side";
import { paths } from "../shell/views";
import { agentMark, type AgentMark } from "./agents";
import { duration } from "./format";
import { up } from "./tiles";

/** tableRows is how many projects the table shows; the rest are Quiet, or behind "N more". */
export const tableRows = 7;

/** ProjectRow is one project as Overview's table shows it. */
export interface ProjectRow {
  name: string;
  /** The instance its row opens: the base, else its first worktree. */
  id: string;
  /** The link to its map. */
  href: string;
  agents: AgentMark[];
  /** Live says a service of its own is busy. */
  live: boolean;
  /** The number of worktrees up, of total. */
  active: number;
  total: number;
  running: number;
  hosts: { name: string; host: string }[];
  pinned: boolean;
}

/** projectRows is each project as a row: the ones with agents working first, then by how many services run. */
export function projectRows(info: Info, statuses: Record<string, Status>, pins: string[]): ProjectRow[] {
  const hostOf = new Map<string, string>([[info.node, info.host ?? "apple"]]);
  for (const a of info.agents ?? []) hostOf.set(a.name, a.host ?? "");
  const agents = info.codingAgents ?? [];
  const groups = new Map<string, Info["projects"]>();
  for (const p of info.projects ?? []) groups.set(p.project, [...(groups.get(p.project) ?? []), p]);

  const out: ProjectRow[] = [];
  for (const [name, mine] of groups) {
    const id = (mine.find((p) => p.instance === "base") ?? mine[0])!.name;
    const row: ProjectRow = {
      name,
      id,
      href: paths.map(id),
      agents: [],
      live: false,
      active: 0,
      total: 0,
      running: 0,
      hosts: [],
      pinned: pins.includes(name),
    };
    const seen = new Set<string>();
    for (const p of mine) {
      const overlay = p.instance !== "base";
      row.agents.push(...agents.filter((a) => a.instance === p.name).map(agentMark));
      if (overlay) {
        row.total++;
        if (p.state === "up" || p.state === "") row.active++;
      }
      for (const s of statuses[p.name]?.services ?? []) {
        if (overlay && !s.forked) continue;
        if (s.busy) row.live = true;
        if (up(s)) row.running++;
        if (!seen.has(s.placement)) {
          seen.add(s.placement);
          row.hosts.push({
            name: s.placement === info.node ? thisMac : s.placement,
            host: hostOf.get(s.placement) ?? "",
          });
        }
      }
    }
    out.push(row);
  }
  return out.sort((a, b) => b.agents.length - a.agents.length || b.running - a.running);
}

/** WorkRow is the coding agents of one kind at work in one instance, as Working now shows them. */
export interface WorkRow {
  key: string;
  agent: AgentMark;
  /** How many agents the row stands for: several often share one checkout. */
  n: number;
  branch: string;
  /** What the instance is changing now, else what the row's agents last asked displacer for. */
  live: string;
  /** Whether live is the instance changing, which shows a trail. */
  busy: boolean;
  /** The screen's one moving trail: the newest live work. */
  anim: boolean;
  project: string;
  href: string;
  /** How long the row's first agent has been there. */
  since: string;
}

type workGroup = WorkRow & { oldest: number; newest: number; doing: string[] };

/**
 * workRows is the coding agents working in instances, one row per instance and kind of agent, in the table's
 * project order, newest first within one.
 */
export function workRows(info: Info, statuses: Record<string, Status>, order: ProjectRow[], now: number): WorkRow[] {
  const rank = new Map(order.map((p, i) => [p.name, i]));
  const rankOf = (p: string) => rank.get(p) ?? order.length;
  const byID = new Map((info.projects ?? []).map((p) => [p.name, p]));
  const groups = new Map<string, workGroup>();
  for (const a of info.codingAgents ?? []) {
    const p = a.instance ? byID.get(a.instance) : undefined;
    if (!p) continue;
    const mark = agentMark(a);
    const key = `${p.name} ${mark.slug} ${mark.name}`;
    const ms = Math.max(0, now - Date.parse(a.since));
    let g = groups.get(key);
    if (!g) {
      const live = liveText(statuses[p.name]);
      g = {
        key,
        agent: mark,
        n: 0,
        branch: p.instance === "base" ? "main" : p.branch || p.instance,
        live,
        busy: live !== "",
        anim: false,
        project: p.project,
        href: paths.activity(p.project),
        since: "",
        oldest: ms,
        newest: ms,
        doing: [],
      };
      groups.set(key, g);
    }
    g.n++;
    g.oldest = Math.max(g.oldest, ms);
    g.newest = Math.min(g.newest, ms);
    if (a.doing && !g.doing.includes(a.doing)) g.doing.push(a.doing);
  }
  const rows = [...groups.values()];
  for (const g of rows) {
    g.since = duration(g.oldest);
    if (!g.busy) g.live = g.doing.join(" · ");
  }
  rows.sort((a, b) => rankOf(a.project) - rankOf(b.project) || a.newest - b.newest);
  let newest: workGroup | undefined;
  for (const r of rows) if (r.busy && (!newest || r.newest < newest.newest)) newest = r;
  if (newest) newest.anim = true;
  return rows.map(({ oldest: _o, newest: _n, doing: _d, ...r }) => r);
}
