/**
 * The sidebar's contents, from what the daemon says: Overview and Machines
 * with the machines that need a look, the pinned projects and those with
 * live work or a problem, and the team at the foot. The daemon decides what
 * counts as a problem (`/app/v1/attention`) and what's live
 * (`/app/v1/live`), so the sidebar, the menu panel and Overview never
 * disagree.
 *
 * @module
 */
import type { Status } from "../api/gen/controller";
import type { Info, Live, Problem } from "../api/gen/daemon";
import type { TeamView } from "../api/gen/daemon";
import { projectOf, type Place } from "./views";

/** thisMac is how the UI names the machine it runs on. */
export const thisMac = "This Mac";

/** SideMachine is a machine row in the sidebar. */
export interface SideMachine {
  /** Its node name, for its page. */
  id: string;
  /** Its name as shown. */
  name: string;
  host: string;
  live: boolean;
  down: boolean;
}

/** SideProject is a project row in the sidebar. */
export interface SideProject {
  name: string;
  /** The instance its row opens: the base, else its first worktree. */
  id: string;
  live: boolean;
  bad: boolean;
  pinned: boolean;
  /** It shows its Activity and Map rows: one of its pages is open. */
  open: boolean;
  activityOn: boolean;
  mapOn: boolean;
}

/**
 * SideTeam is the team at the sidebar's foot. Personal is working solo, as
 * the daemon judges it: the foot then shows only the account.
 */
export interface SideTeam {
  name: string;
  personal: boolean;
  /** Teams: this build joins teams, so the menu offers to join one. */
  teams: boolean;
  hasHub: boolean;
  hubDown: boolean;
}

/** Side is everything the sidebar shows. */
export interface Side {
  /** Overview's red count. */
  attention: number;
  machinesDown: number;
  machines: SideMachine[];
  pinned: SideProject[];
  active: SideProject[];
  all: number;
  team: SideTeam;
  user: string;
}

/** SideInput is what {@link side} reads. Anything not loaded yet may be missing. */
export interface SideInput {
  place: Place;
  info?: Info;
  statuses?: Record<string, Status>;
  attention?: Problem[];
  live?: Live;
  pins?: string[];
  team?: TeamView;
}

/** isHub says an agent entry is the hub, not a machine. */
export const isHub = (name: string) => name.endsWith(" (hub)");

/** accountName is the part of an identity before its @. */
export function accountName(identity: string): string {
  const i = identity.indexOf("@");
  return i < 0 ? identity : identity.slice(0, i);
}

/** movingTo is the machines with a service moving onto them. */
export function movingTo(statuses: Record<string, Status>): Set<string> {
  const out = new Set<string>();
  for (const st of Object.values(statuses)) {
    for (const s of st.services ?? []) {
      if (s.busy?.startsWith("moving to ")) out.add(s.busy.slice("moving to ".length));
    }
  }
  return out;
}

/** side works out the sidebar's contents for the place shown. */
export function side(x: SideInput): Side {
  const { place } = x;
  const info = x.info;
  const problems = x.attention ?? [];
  const pins = x.pins ?? [];
  const live = movingTo(x.statuses ?? {});
  const t = x.team;
  const d: Side = {
    attention: 0,
    machinesDown: 0,
    machines: [],
    pinned: [],
    active: [],
    all: 0,
    team: {
      name: t?.name ?? "",
      personal: !t || t.personal,
      teams: !!t?.teams,
      hasHub: false,
      hubDown: false,
    },
    user: accountName(t?.identity || t?.person || ""),
  };
  if (!info) return d;

  const local = { name: info.node, host: info.host ?? "apple", connected: true, connecting: false, local: true };
  const agents = (info.agents ?? []).map((a) => ({
    ...a,
    host: a.host ?? "",
    local: false,
    connecting: !!a.connecting,
  }));
  for (const a of agents) {
    if (isHub(a.name)) {
      d.team.hasHub = true;
      d.team.hubDown = !a.connected && !a.connecting;
    }
  }
  for (const m of [local, ...agents.filter((a) => !isHub(a.name))]) {
    const down = !m.connected && !m.connecting;
    if (down) d.machinesDown++;
    const here = place.view === "machine" && place.machine === m.name;
    if (down || live.has(m.name) || here) {
      d.machines.push({
        id: m.name,
        name: m.local ? thisMac : m.name,
        host: m.host || (m.local ? "apple" : ""),
        live: live.has(m.name),
        down,
      });
    }
  }
  d.attention = d.machinesDown;

  const working = new Set((x.live?.work ?? []).map((w) => projectOf(w.instance)));
  const bad = new Set(problems.filter((p) => p.kind === "instance").map((p) => p.subject));
  const groups = new Map<string, string[]>();
  for (const p of info.projects ?? []) {
    const ids = groups.get(p.project) ?? [];
    if (p.instance === "base") ids.unshift(p.name);
    else ids.push(p.name);
    groups.set(p.project, ids);
  }
  const placeProject = place.project ? projectOf(place.project) : "";
  for (const [name, ids] of groups) {
    d.all++;
    const open =
      placeProject === name && (place.view === "project" || place.view === "activity" || place.view === "map");
    const p: SideProject = {
      name,
      id: ids[0] ?? name,
      live: working.has(name),
      bad: bad.has(name),
      pinned: pins.includes(name),
      open,
      activityOn: open && place.view === "activity",
      mapOn: open && place.view === "map",
    };
    if (p.bad) d.attention++;
    if (p.pinned) d.pinned.push(p);
    else if (p.live || p.bad || p.open) d.active.push(p);
  }
  d.pinned.sort((a, b) => pins.indexOf(a.name) - pins.indexOf(b.name));
  return d;
}
