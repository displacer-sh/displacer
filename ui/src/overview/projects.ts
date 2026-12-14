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

/** WorkRow is one coding agent at work, as Working now shows it. */
export interface WorkRow {
  key: number;
  agent: AgentMark;
  branch: string;
  /** What it's changing now. */
  live: string;
  /** The screen's one moving trail: the newest live work. */
  anim: boolean;
  project: string;
  href: string;
  since: string;
}

/** workRows is each coding agent working in an instance, in the table's project order, newest first within one. */
export function workRows(info: Info, statuses: Record<string, Status>, order: ProjectRow[], now: number): WorkRow[] {
  const rank = new Map(order.map((p, i) => [p.name, i]));
  const rankOf = (p: string) => rank.get(p) ?? order.length;
  const byID = new Map((info.projects ?? []).map((p) => [p.name, p]));
  const rows: (WorkRow & { ms: number })[] = [];
  for (const a of info.codingAgents ?? []) {
    const p = a.instance ? byID.get(a.instance) : undefined;
    if (!p) continue;
    const ms = Math.max(0, now - Date.parse(a.since));
    rows.push({
      key: a.id,
      agent: agentMark(a),
      branch: p.instance === "base" ? "main" : p.branch || p.instance,
      live: liveText(statuses[p.name]),
      anim: false,
      project: p.project,
      href: paths.activity(p.project),
      since: duration(ms),
      ms,
    });
  }
  rows.sort((a, b) => rankOf(a.project) - rankOf(b.project) || a.ms - b.ms);
  let newest: (typeof rows)[number] | undefined;
  for (const r of rows) if (r.live && (!newest || r.ms < newest.ms)) newest = r;
  if (newest) newest.anim = true;
  return rows.map(({ ms: _, ...r }) => r);
}
