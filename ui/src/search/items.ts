/**
 * Search's candidates: every project, service, machine and worktree once,
 * built from what the shell already reads (info, the snapshot's statuses,
 * the last stats sample and the pins). Typing filters and ranks them
 * (`rank.ts`).
 *
 * @module
 */
import type { ServiceStatus, Status } from "../api/gen/controller";
import type { Info, Stats } from "../api/gen/daemon";
import { isHub, thisMac } from "../shell/side";
import { paths } from "../shell/views";

/** Kind is what sort of thing a search item is. */
export type Kind = "project" | "service" | "machine" | "worktree" | "suggest" | "goto";

interface Base {
  kind: Kind;
  /** What Recent remembers. */
  key: string;
  /** What a match is scored on first. */
  name: string;
  /** More words a match may use. */
  text: string;
  href?: string;
}

/** ProjectItem is a project, with its worktrees and where it runs. */
export interface ProjectItem extends Base {
  kind: "project";
  running: number;
  active: number;
  total: number;
  hosts: { name: string; host: string }[];
  liveBranch: string;
  live: string;
}

/** A worktree's own copy of a service, which a move of the base's leaves where it is. */
export interface Copy {
  branch: string;
  nodeName: string;
  host: string;
}

/** ServiceItem is a service of a base, or a worktree's own copy of one. */
export interface ServiceItem extends Base {
  kind: "service";
  svc: ServiceStatus;
  /** The instance it belongs to. */
  id: string;
  project: string;
  branch: string;
  node: string;
  nodeName: string;
  host: string;
  image: string;
  addr: string;
  forked: boolean;
  owners: string[];
  usedBy: string[];
  notMoved: Copy[];
}

/** MachineItem is a machine a service could run on. */
export interface MachineItem extends Base {
  kind: "machine";
  node: string;
  host: string;
  link: string;
  local: boolean;
  down: boolean;
  team: boolean;
  /** Free memory in GB. */
  memFree: number;
  /** Total memory in GB. */
  memTotal: number;
  cpuFree: number;
  cpuTotal: number;
  /** Under 2 GB of memory free. */
  low: boolean;
}

/** WorktreeItem is a worktree's instance of a project. */
export interface WorktreeItem extends Base {
  kind: "worktree";
  id: string;
  project: string;
  up: boolean;
  agents: string[];
  live: string;
}

/** SuggestItem is something search suggests before anything is typed. */
export interface SuggestItem extends Base {
  kind: "suggest";
  icon: string;
  sub: string;
  hint: string;
  fork?: { id: string; service: string };
}

/** GotoItem is a place in the app search can go to. */
export interface GotoItem extends Base {
  kind: "goto";
  icon: string;
  iso: boolean;
  keys: string;
}

/** Item is any search candidate. */
export type Item = ProjectItem | ServiceItem | MachineItem | WorktreeItem | SuggestItem | GotoItem;

/** Items is every search candidate, by kind. */
export interface Items {
  projects: ProjectItem[];
  services: ServiceItem[];
  machines: MachineItem[];
  worktrees: WorktreeItem[];
  suggested: SuggestItem[];
  goto: GotoItem[];
}

/** ItemsInput is what {@link items} builds the candidates from. */
export interface ItemsInput {
  info: Info;
  statuses: Record<string, Status>;
  stats?: Stats;
  pins: string[];
}

const up = (s: ServiceStatus) => s.state === "running" || s.state === "done";

/** imageName is an image's short name: "library/postgres:16" is postgres. */
export function imageName(image = ""): string {
  const last = image.slice(image.lastIndexOf("/") + 1);
  const i = last.indexOf(":");
  return i < 0 ? last : last.slice(0, i);
}

/** liveText says what live work an instance has: "moving db → do", "starting api". */
export function liveText(st: Status | undefined): string {
  for (const s of st?.services ?? []) {
    if (!s.busy) continue;
    if (s.busy.startsWith("moving to ")) return `moving ${s.service} → ${s.busy.slice("moving to ".length)}`;
    return `${s.busy.split(" ")[0]} ${s.service}`;
  }
  return "";
}

const pinRank = (pins: string[], name: string) => {
  const i = pins.indexOf(name);
  return i < 0 ? pins.length : i;
};

/**
 * items builds every search candidate from the shell's state. Go sends an
 * empty list as null whatever the types say, so every list read here is
 * guarded.
 */
export function items({ info, statuses, stats, pins }: ItemsInput): Items {
  const hostOf = new Map<string, string>([[info.node, info.host ?? "apple"]]);
  for (const a of info.agents ?? []) hostOf.set(a.name, a.host ?? "");
  const nodeName = (n: string) => (n === info.node ? thisMac : n);
  const host = (n: string) => hostOf.get(n) ?? "";
  const instances = info.projects ?? [];
  const overlays = instances.filter((p) => p.instance !== "base");

  const projects: ProjectItem[] = [];
  for (const name of [...new Set(instances.map((p) => p.project))].sort()) {
    const mine = instances.filter((p) => p.project === name);
    const hosts = new Set<string>();
    let running = 0;
    for (const p of mine) {
      for (const s of statuses[p.name]?.services ?? []) {
        if (p.instance !== "base" && !s.forked) continue;
        if (up(s)) running++;
        hosts.add(s.placement);
      }
    }
    const wts = mine.filter((p) => p.instance !== "base");
    const liveWt = wts.find((p) => liveText(statuses[p.name]));
    projects.push({
      kind: "project",
      key: "project:" + name,
      name,
      text: "",
      href: paths.project(mine.find((p) => p.instance === "base")?.name ?? mine[0]!.name),
      running,
      active: wts.filter((p) => p.state === "up" || p.state === "").length,
      total: wts.length,
      hosts: [...hosts].map((n) => ({ name: nodeName(n), host: host(n) })),
      liveBranch: liveWt ? liveWt.branch || liveWt.instance : "",
      live: liveWt ? liveText(statuses[liveWt.name]) : "",
    });
  }
  projects.sort((a, b) => pinRank(pins, a.name) - pinRank(pins, b.name));

  const services: ServiceItem[] = [];
  for (const p of instances) {
    const st = statuses[p.name];
    if (!st) continue;
    const overlay = p.instance !== "base";
    for (const s of st.services ?? []) {
      if (overlay && !s.forked) continue;
      const x: ServiceItem = {
        kind: "service",
        key: `service:${p.name}/${s.service}`,
        name: s.service,
        text: "",
        href: paths.map(p.name, s.service),
        svc: s,
        id: p.name,
        project: p.project,
        branch: p.branch || "main",
        node: s.placement,
        nodeName: nodeName(s.placement),
        host: host(s.placement),
        image: imageName(s.image),
        addr: s.ports?.length ? `${s.service}:${s.ports[0]}` : "",
        forked: overlay,
        owners: [],
        usedBy: [p.branch || "main"],
        notMoved: [],
      };
      if (!overlay) {
        for (const o of overlays.filter((o) => o.project === p.project)) {
          const branch = o.branch || o.instance;
          const c = (statuses[o.name]?.services ?? []).find((c) => c.service === s.service && c.forked);
          if (c) {
            x.owners.push(branch);
            x.notMoved.push({ branch, nodeName: nodeName(c.placement), host: host(c.placement) });
          } else x.usedBy.push(branch);
        }
      }
      x.text = [x.project, x.branch, x.image, x.nodeName].join(" ");
      services.push(x);
    }
  }
  services.sort((a, b) => pinRank(pins, a.project) - pinRank(pins, b.project) || Number(a.forked) - Number(b.forked));

  const machines = machineItems(info, stats);

  const worktrees: WorktreeItem[] = overlays.map((o) => ({
    kind: "worktree",
    key: "worktree:" + o.name,
    name: o.branch || o.instance,
    text: o.project,
    href: paths.map(o.name),
    id: o.name,
    project: o.project,
    up: o.state === "up" || o.state === "",
    agents: (info.codingAgents ?? []).filter((a) => a.instance === o.name).map((a) => a.title || a.client),
    live: liveText(statuses[o.name]),
  }));

  return {
    projects,
    services,
    machines,
    worktrees,
    suggested: suggestions(info, statuses, projects, pins),
    goto: gotoItems,
  };
}

const GB = 1 << 30;

/** machineItems is this laptop and its machines, where a service could go, most memory free first. */
export function machineItems(info: Info, stats?: Stats): MachineItem[] {
  const last = new Map((stats?.machines ?? []).map((m) => [m.name, (m.samples ?? []).at(-1)]));
  const all = [
    { name: info.node, host: info.host ?? "apple", local: true, connected: true, connecting: false, path: "" },
    ...(info.agents ?? [])
      .filter((a) => !isHub(a.name))
      .map((a) => ({ ...a, host: a.host ?? "", local: false, path: a.path ?? "" })),
  ];
  const out = all.map((m): MachineItem => {
    const down = !m.connected && !m.connecting;
    const link = m.local
      ? "local"
      : m.connecting
        ? "connecting"
        : down
          ? "unreachable"
          : m.path.startsWith("relay")
            ? "relayed"
            : m.path.startsWith("p2p")
              ? "p2p"
              : "direct";
    const s = last.get(m.name);
    const memTotal = s ? s.memTotal / GB : 0;
    const memFree = s ? (s.memTotal - Math.min(s.memUsed, s.memTotal)) / GB : 0;
    const cpuTotal = s?.cpus ?? 0;
    return {
      kind: "machine",
      key: "machine:" + m.name,
      name: m.local ? thisMac : m.name,
      text: `${m.name} ${link}`,
      href: paths.machine(m.name),
      node: m.name,
      host: m.host,
      link,
      local: m.local,
      down,
      team: false,
      memTotal,
      memFree,
      cpuTotal,
      cpuFree: s ? cpuTotal - (s.cpuPercent / 100) * cpuTotal : 0,
      low: memTotal > 0 && memFree < 2,
    };
  });
  return out.sort((a, b) => Number(a.down) - Number(b.down) || b.memFree - a.memFree);
}

/** suggestions is a worktree's changed service it has no copy of yet, the first pinned project's map, more room. */
function suggestions(
  info: Info,
  statuses: Record<string, Status>,
  projects: ProjectItem[],
  pins: string[],
): SuggestItem[] {
  const out: SuggestItem[] = [];
  for (const o of info.projects ?? []) {
    if (o.instance === "base" || out.length >= 2) continue;
    const st = statuses[o.name];
    const s = (st?.services ?? []).find((s) => !s.forked && (st?.suggestions?.fork?.[s.service] || s.changed));
    if (!s || !st) continue;
    out.push({
      kind: "suggest",
      key: `fork:${o.name}/${s.service}`,
      name: "Own copy of " + s.service,
      text: "",
      icon: "own-copy",
      sub: `${o.project} · ${o.branch || o.instance}`,
      hint: st.suggestions?.fork?.[s.service] || s.changed || "",
      fork: { id: o.name, service: s.service },
    });
  }
  const project = pins[0] ?? projects[0]?.name;
  if (project) {
    const base =
      (info.projects ?? []).find((p) => p.project === project && p.instance === "base") ??
      (info.projects ?? []).find((p) => p.project === project);
    out.push({
      kind: "suggest",
      key: "map:" + project,
      name: `Open ${project} map`,
      text: "",
      icon: "map",
      sub: "",
      hint: "⌘⇧M",
      href: paths.map(base?.name ?? project),
    });
  }
  out.push({
    kind: "suggest",
    key: "go:/machines/add",
    name: "Add a machine",
    text: "",
    icon: "new",
    sub: "",
    hint: "",
    href: paths.addMachine,
  });
  return out;
}

const gotoItems: GotoItem[] = [
  {
    kind: "goto",
    key: "go:/projects",
    name: "Projects",
    text: "",
    href: paths.projects,
    icon: "all-projects",
    iso: true,
    keys: "⌘3",
  },
  {
    kind: "goto",
    key: "go:/machines",
    name: "Machines",
    text: "",
    href: paths.machines,
    icon: "machines",
    iso: true,
    keys: "⌘2",
  },
  {
    kind: "goto",
    key: "go:/activity",
    name: "Activity",
    text: "",
    href: paths.activity(),
    icon: "activity",
    iso: false,
    keys: "⌘⇧A",
  },
  {
    kind: "goto",
    key: "go:/settings",
    name: "Settings",
    text: "",
    href: paths.settings,
    icon: "settings",
    iso: false,
    keys: "⌘,",
  },
];
