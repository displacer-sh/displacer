/**
 * Machines laid out from what the daemon says: a card for this Mac and each
 * server (its health, link, version, CPU and memory, and what of yours runs
 * there, by project), the hub, the tiles over them, and the next steps a
 * sparse page offers. Judgments (down, why, how a build fits) are the
 * daemon's; this only arranges them.
 *
 * @module
 */
import type { Status } from "../api/gen/controller";
import type { AgentInfo, Info, MachineSeries, MachineView, Stats } from "../api/gen/daemon";
import type { Summary } from "../api/gen/device";
import type { TeamView } from "../api/gen/daemon";
import type { Mark } from "../api/gen/marks";
import type { MachineStats, Platform } from "../api/gen/wire";
import { num } from "../overview/format";
import { paths } from "../shell/views";
import { capacityGlyph, type GlyphState, type Illustration } from "./glyph";

/** thisMac is the name the pages give the machine they run on. */
export const thisMac = "This Mac";
const GB = 1 << 30;

/** Marks are each service's mark, by instance and service (/app/v1/marks). */
export type Marks = Record<string, Record<string, Mark>>;

/** In is what the Machines pages read. */
export interface In {
  info: Info;
  statuses: Record<string, Status>;
  /** Each machine's recent samples, oldest first. */
  stats?: Stats;
  /** The team's machine records: tags, addresses. */
  records: MachineView[];
  marks: Marks;
  team?: TeamView;
}

/** Version is a machine's build beside its name, and how it fits with this one's when that isn't plainly. */
export interface Version {
  /** The build, like "0.9.3" or "legacy"; "" before it has connected once. */
  text: string;
  /** The compat state: ok, older, newer or incompatible; "" when unknown. */
  state: string;
  /** The daemon's sentence, shown when state isn't ok. */
  note: string;
}

/** Group is a project's services on one machine: a mark per service name, and how many containers. */
export interface Group {
  project: string;
  /** The base's instance ID. */
  id: string;
  marks: Mark[];
  /** The number of containers. */
  n: number;
}

/** Card is one machine as its card on Machines shows it. */
export interface Card {
  /** The machine's node name. */
  id: string;
  /** The name as shown: This Mac for this one. */
  name: string;
  host: string;
  local: boolean;
  /** Down says it's unreachable, or its link was refused. */
  down: boolean;
  /** Wait says it's connecting. */
  wait: boolean;
  /** Refused says its build is outside this one's protocol window. */
  refused: boolean;
  /** The link: "local", "p2p", "direct" or "relayed"; "" while down. */
  link: string;
  relayed: boolean;
  /** What it runs on (Kubernetes, a VM), then its tags, else its engine's size, else where it is. */
  kind: string;
  /** Cluster says it's a Kubernetes cluster, which its mark shows with a badge when it names a cloud. */
  cluster: boolean;
  /** The words a filter matches, in lower case. */
  search: string;
  version: Version;
  /** A newer release its channel offers, if it would take one. */
  update?: Update;
  /** The latest sample, while it's up. */
  sample?: MachineStats;
  /** CPU use in percent, oldest first. */
  cpuTrace: number[];
  /** Memory use in percent, oldest first. */
  memTrace: number[];
  containers: number;
  groups: Group[];
  /** The capacity glyph's markup. */
  glyph: string;
}

/**
 * Update is a release a machine would take, and why the person can't start
 * it ("" when they can).
 */
export interface Update {
  to: string;
  why: string;
}

/** updateOf is the update a machine's channel offers, if it would take one. */
export function updateOf(a: AgentInfo, admin: boolean, down: boolean, wait: boolean): Update | undefined {
  const r = a.release;
  if (!r?.newer || !r.offered) return undefined;
  let why = "";
  if (!admin) why = `Only the team's owners and admins update ${isHub(a.name) ? "the hub" : "machines"}`;
  else if (down || wait) why = `${a.name.replace(/ \(hub\)$/, "")} has to be connected to update`;
  return { to: r.offered, why };
}

/** isHub says an agent's name is the hub's. */
export const isHub = (name: string): boolean => name.endsWith(" (hub)");

/** versionOf is how an agent's build reads and fits; unknown until it has connected once. */
export function versionOf(a: Pick<AgentInfo, "build" | "legacy" | "compat">): Version {
  if (!a.compat) return { text: "", state: "", note: "" };
  const text = a.legacy ? "legacy" : a.build || "?";
  return { text, state: a.compat.state, note: a.compat.state === "ok" ? "" : a.compat.note };
}

/** coresText is "1 core", "8 cores". */
export const coresText = (n: number): string => (n === 1 ? "1 core" : `${num(n)} cores`);

/** kindOf is what a card says a machine is: its tags, else its engine's cores and memory, else where it is. */
/** platformText names what a machine runs on: a Kubernetes cluster, a VM, or "" when it doesn't say. */
export function platformText(p: Platform | undefined): string {
  if (p?.engine === "kubernetes") return "Kubernetes";
  return p?.vm ? "VM" : "";
}

export function kindOf(tags: string[] | undefined, s: MachineStats | undefined, addr: string): string {
  if (tags?.length) return tags.join(" · ");
  if (s?.cpus) return `${coresText(s.cpus)} · ${num(s.memTotal / GB)} GB`;
  const m = /^(.*):\d+$/.exec(addr);
  return m ? m[1]!.replace(/^\[|\]$/g, "") : addr;
}

/**
 * ownServices calls fn with each instance's own services: a base's all, a
 * worktree's own copies (its other services are the base's containers).
 */
export function ownServices(
  info: Info,
  statuses: Record<string, Status>,
  fn: (st: Status, svc: Status["services"][number]) => void,
): void {
  for (const p of info.projects ?? []) {
    const st = statuses[p.name];
    for (const svc of st?.services ?? []) {
      if (st!.base && !svc.forked) continue;
      fn(st!, svc);
    }
  }
}

/** groupsByMachine is each machine's services by project, projects by name. */
export function groupsByMachine(x: Pick<In, "info" | "statuses" | "marks">): Map<string, Group[]> {
  const out = new Map<string, Group[]>();
  const names = new Map<Group, Set<string>>();
  ownServices(x.info, x.statuses, (st, svc) => {
    const gs = out.get(svc.placement) ?? [];
    let g = gs.find((g) => g.project === st.project);
    if (!g) {
      g = { project: st.project, id: st.base || st.id, marks: [], n: 0 };
      gs.push(g);
      names.set(g, new Set());
    }
    g.n++;
    const seen = names.get(g)!;
    if (!seen.has(svc.service)) {
      seen.add(svc.service);
      g.marks.push(x.marks[st.id]?.[svc.service] ?? { cat: "container", title: svc.service });
    }
    out.set(svc.placement, gs);
  });
  for (const gs of out.values()) gs.sort((a, b) => a.project.localeCompare(b.project));
  return out;
}

const series = (st: Stats | undefined, name: string): MachineSeries | undefined =>
  (st?.machines ?? []).find((m) => m.name === name);

/** cards is this Mac then each server (the hub isn't one), in the daemon's order. */
export function cards(x: In): Card[] {
  const groups = groupsByMachine(x);
  const recs = new Map((x.records ?? []).map((r) => [r.name, r]));
  const local: AgentInfo = { name: x.info.node, host: x.info.host ?? "apple", addr: "", connected: true };
  const all = [local, ...(x.info.agents ?? []).filter((a) => !isHub(a.name))];
  return all.map((a) => {
    const isLocal = a === local;
    const rec = recs.get(a.name);
    const version = isLocal ? { text: x.team?.build ?? "", state: "", note: "" } : versionOf(a);
    const refused = version.state === "incompatible";
    const down = refused || (!a.connected && !a.connecting);
    const wait = !down && !!a.connecting && !a.connected;
    const path = a.path ?? "";
    const relayed = !isLocal && !down && !wait && path.startsWith("relay");
    const link = isLocal ? "local" : down || wait ? "" : relayed ? "relayed" : path || "connected";
    const ser = series(x.stats, a.name);
    const samples = down ? [] : (ser?.samples ?? []);
    const sample = samples.at(-1);
    const gs = groups.get(a.name) ?? [];
    const containers = gs.reduce((n, g) => n + g.n, 0);
    const name = isLocal ? thisMac : a.name;
    const kind = [platformText(a.platform), kindOf(rec?.tags, sample, rec?.addr ?? a.addr)].filter(Boolean).join(" · ");
    const state: GlyphState = down ? "down" : wait ? "wait" : "";
    return {
      id: a.name,
      name,
      host: a.host || rec?.host || (isLocal ? "apple" : "linux"),
      local: isLocal,
      down,
      wait,
      refused,
      link,
      relayed,
      kind,
      cluster: a.platform?.engine === "kubernetes",
      search: [name, a.name, kind, ...(rec?.tags ?? [])].join(" ").toLowerCase(),
      version,
      update: isLocal ? undefined : updateOf(a, !!x.team?.admin, down, wait),
      sample,
      cpuTrace: samples.map((s) => s.cpuPercent),
      memTrace: samples.map((s) => (s.memTotal ? (100 * s.memUsed) / s.memTotal : 0)),
      containers,
      groups: gs,
      glyph: capacityGlyph(sample ? sample.memTotal / GB : 16, containers, state),
    };
  });
}

/** Hub is the team's hub as the Machines page shows it. */
export interface Hub {
  addr: string;
  team: string;
  up: boolean;
  wait: boolean;
}

/** Seg is one machine's part of the memory bar, or the free part. */
export interface Seg {
  name: string;
  flex: number;
  /** Label says the segment is wide enough for its name. */
  label: boolean;
  free: boolean;
}

/** Tiles are the figures over the machine cards. */
export interface Tiles {
  up: number;
  of: number;
  pips: ("up" | "dn" | "cn")[];
  containers: number;
  /** Memory in use; "" when no machine has a sample. */
  memUsed: string;
  memOf: string;
  segs: Seg[];
  relayed: number;
  relayCap: string;
}

/**
 * segFits is whether a memory segment of this share of the bar holds its
 * machine's whole name: the bar is about 210 px in the narrowest window, a
 * character of its 10 px mono about 6.2 px. A name that doesn't fit is
 * left to the segment's title rather than cut.
 */
export const segFits = (name: string, share: number): boolean => share * 210 >= [...name].length * 6.2 + 10;

/** gbShort is GB as num writes it, with "<0.1" for a little in use. */
export const gbShort = (v: number): string => (v > 0 && v < 0.05 ? "<0.1" : num(v));

/** pctShort is a percentage, with "<1%" for a load that's there but rounds to nothing. */
export const pctShort = (v: number): string => (v > 0 && v < 0.5 ? "<1%" : `${Math.round(v)}%`);

/** tiles sums the cards into the page's tiles. */
export function tiles(cs: Card[]): Tiles {
  const t: Tiles = {
    up: 0,
    of: 0,
    pips: [],
    containers: 0,
    memUsed: "",
    memOf: "",
    segs: [],
    relayed: 0,
    relayCap: "",
  };
  let used = 0;
  let total = 0;
  for (const c of cs) {
    t.of++;
    if (c.down) t.pips.push("dn");
    else if (c.wait) t.pips.push("cn");
    else {
      t.up++;
      t.pips.push("up");
    }
    t.containers += c.containers;
    if (c.sample?.memTotal) {
      used += c.sample.memUsed / GB;
      total += c.sample.memTotal / GB;
    }
    if (c.relayed) {
      t.relayed++;
      if (!t.relayCap) t.relayCap = `${c.name} ↔ ${thisMac}`;
    }
  }
  if (t.relayed > 1) t.relayCap += ` +${t.relayed - 1}`;
  if (total > 0) {
    t.memUsed = gbShort(used);
    t.memOf = num(total);
    for (const c of cs) {
      if (!c.sample?.memTotal) continue;
      const u = c.sample.memUsed / GB;
      t.segs.push({ name: c.name, flex: u, label: segFits(c.name, u / total), free: false });
    }
    t.segs.push({ name: "", flex: total - used, label: false, free: true });
  }
  return t;
}

/** Next is one next step a sparse page offers. */
export interface Next {
  ill: Illustration;
  title: string;
  button: string;
  href: string;
}

/** Page is everything the Machines page draws. */
export interface Page {
  cards: Card[];
  hub?: Hub;
  tiles: Tiles;
  /** Solo says this Mac is alone: the empty state. */
  solo: boolean;
  /** Two says it's this Mac and one more. */
  two: boolean;
  /** Personal says the team is a team of one. */
  personal: boolean;
  /** Join says a team of one in a build that joins teams: it offers to join one. */
  join: boolean;
  next: Next[];
}

/** personal is a team of one, as the switcher names it. */
export const personal = (t: Summary | undefined): boolean => !t?.name || t.people <= 1;

/** page lays out the Machines page. */
export function page(x: In): Page {
  const cs = cards(x);
  const h = (x.info.agents ?? []).find((a) => isHub(a.name));
  const hub = h
    ? { addr: h.addr, team: x.team?.name ?? "", up: h.connected, wait: !h.connected && !!h.connecting }
    : undefined;
  const solo = cs.length === 1;
  const mine = personal(x.team);
  const next: Next[] = [];
  const join = mine && !!x.team?.teams;
  if (join) next.push({ ill: "team", title: "Join a team", button: "Join", href: paths.team });
  if (!hub) next.push({ ill: "hub", title: "Add a hub", button: "Set up", href: paths.team });
  return { cards: cs, hub, tiles: tiles(cs), solo, two: !solo && cs.length <= 2, personal: mine, join, next };
}
