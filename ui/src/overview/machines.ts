/**
 * Overview's machines: this Mac and its servers with the services each runs
 * and its last stats sample, the Machines card's rows, and Capacity: the CPU
 * and memory free across them.
 *
 * @module
 */
import type { Status } from "../api/gen/controller";
import type { Info, Stats } from "../api/gen/daemon";
import type { MachineStats } from "../api/gen/wire";
import { machineItems } from "../search/items";
import { paths } from "../shell/views";
import { num, ratio } from "./format";

const GB = 1 << 30;

/** Machine is a machine as Overview counts it. */
export interface Machine {
  /** The machine's node name, for its page. */
  node: string;
  /** The name as shown: This Mac for this one. */
  name: string;
  host: string;
  local: boolean;
  /** Connected says it's up now. A machine just added is neither connected nor down. */
  connected: boolean;
  down: boolean;
  /** The link: "local", "connecting", "unreachable", "relayed", "p2p" or "direct". */
  link: string;
  /** Services of their own running there, across every instance. */
  services: number;
  /** The last stats sample, while it's up. */
  sample?: MachineStats;
}

/** machines is this Mac then its servers (the hub isn't one), in the daemon's order. */
export function machines(info: Info, statuses: Record<string, Status>, stats?: Stats): Machine[] {
  const order = [info.node, ...(info.agents ?? []).map((a) => a.name)];
  const last = new Map((stats?.machines ?? []).map((m) => [m.name, (m.samples ?? []).at(-1)]));
  const services = servicesOn(info, statuses);
  return machineItems(info, stats)
    .sort((a, b) => order.indexOf(a.node) - order.indexOf(b.node))
    .map((m) => {
      const connected = !m.down && m.link !== "connecting";
      return {
        node: m.node,
        name: m.name,
        host: m.host,
        local: m.local,
        connected,
        down: m.down,
        link: m.link,
        services: services.get(m.node) ?? 0,
        sample: connected ? last.get(m.node) : undefined,
      };
    });
}

/** servicesOn counts each machine's services of their own: a base's, and a worktree's own copies. */
function servicesOn(info: Info, statuses: Record<string, Status>): Map<string, number> {
  const out = new Map<string, number>();
  for (const p of info.projects ?? []) {
    const st = statuses[p.name];
    for (const s of st?.services ?? []) {
      if (st?.base && !s.forked) continue;
      out.set(s.placement, (out.get(s.placement) ?? 0) + 1);
    }
  }
  return out;
}

/** linkWord is a machine's link in a word: this Mac, p2p, direct, relayed. */
export const linkWord = (m: Machine): string => (m.local ? "this Mac" : m.link);

/** MachineRow is one row of Overview's Machines card. */
export interface MachineRow {
  node: string;
  name: string;
  host: string;
  href: string;
  link: string;
  down: boolean;
  /** Cores and memory, like "8 · 12 GB". */
  cores: string;
  containers: number;
}

/** machineRows is the machines as the Machines card's rows. */
export function machineRows(ms: Machine[]): MachineRow[] {
  return ms.map((m) => ({
    node: m.node,
    name: m.name,
    host: m.host,
    href: paths.machine(m.node),
    link: linkWord(m),
    down: m.down,
    cores: m.sample ? `${m.sample.cpus} · ${num(m.sample.memTotal / GB)} GB` : "",
    containers: Math.max(m.services, m.sample?.containers ?? 0),
  }));
}

/** CapRow is one machine's part of a Capacity resource. */
export interface CapRow {
  node: string;
  name: string;
  host: string;
  href: string;
  containers: number;
  /** The share in use, in percent. */
  used: number;
  free: number;
  total: number;
}

/** Resource is CPU or memory across the machines, as Capacity shows it. */
export interface Resource {
  key: "cpu" | "mem";
  label: string;
  unit: string;
  free: number;
  total: number;
  /** The share in use, in percent. */
  used: number;
  /** Each machine's row, most free first. */
  rows: CapRow[];
}

/** capacity is the CPU and memory free across the machines with a sample; none without one. */
export function capacity(ms: Machine[]): Resource[] {
  const cpu: Resource = { key: "cpu", label: "CPU", unit: "cores", free: 0, total: 0, used: 0, rows: [] };
  const mem: Resource = { key: "mem", label: "Memory", unit: "GB", free: 0, total: 0, used: 0, rows: [] };
  const add = (r: Resource, m: Machine, total: number, free: number, containers: number) => {
    r.rows.push({
      node: m.node,
      name: m.name,
      host: m.host,
      href: paths.machine(m.node),
      containers,
      used: ratio(total - free, total),
      free,
      total,
    });
    r.free += free;
    r.total += total;
  };
  for (const m of ms) {
    const s = m.sample;
    if (!s) continue;
    add(cpu, m, s.cpus, s.cpus - (s.cpus * s.cpuPercent) / 100, s.containers);
    add(mem, m, s.memTotal / GB, (s.memTotal - s.memUsed) / GB, s.containers);
  }
  if (!cpu.rows.length) return [];
  for (const r of [cpu, mem]) {
    r.used = ratio(r.total - r.free, r.total);
    r.rows.sort((a, b) => b.free - a.free);
  }
  return [cpu, mem];
}
