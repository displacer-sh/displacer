/**
 * The Map's state, shared by the modules that draw and move it: the map being
 * drawn, its machines, containers, bands and lines in map px, what's picked
 * and hovered, and the move under way. The canvas draws it by hand, so a
 * redraw never flickers. The frame (Map.svelte) reads the few parts it shows
 * through {@link UI}, whose `rev` counts redraws.
 *
 * @module
 */
import type { MapContainer, MapHost, MapView, MapWorktree } from "../api/gen/daemon";
import type { HostShape } from "../api/gen/maplayout";
import type { Field, Spark } from "./field";
import type { Glide, XY } from "./geom";
import { inPoly } from "./geom";
import type { Laid } from "../../../shared/roads.js";

/** Slot is a place on a machine a container can stand, in axial cells and map px. */
export interface Slot {
  index: number;
  ax: [number, number];
  x: number;
  y: number;
}

/** Host is a machine as drawn: its territory, label and slots in map px. */
export interface Host extends MapHost {
  lay: HostShape;
  poly: XY[];
  centre: XY;
  label: XY;
  slots: Slot[];
}

/** Box is a container as drawn: its slot and its tile's element. `moved` marks one re-laid here before the daemon's next map. */
export interface Box extends MapContainer {
  slot: number;
  ax: [number, number];
  el: HTMLElement;
  moved?: boolean;
}

/** Band is a link between two machines as drawn, with its chip and its break marker. */
export interface Band {
  id: string;
  a: string;
  b: string;
  kind: string;
  lat: number;
  pts: XY[];
  d: string;
  g: SVGGElement;
  hit: SVGPathElement;
  chip: HTMLElement;
  brk: HTMLElement;
  chipBox: XY;
  broken: boolean;
  trouble: boolean;
  full: string;
  short: string | null;
}

/** Route is a route's points in map px, in its lane and, between machines, on its band's centre line at rest. */
export interface Route {
  pts: XY[];
  rest: XY[] | null;
  band?: string;
  local?: boolean;
}

/** Line is one drawn route of the shown worktree, from container a to container b. */
export interface Line {
  a: string;
  b: string;
  j: number;
  key: string;
  el: SVGPathElement;
  tail: SVGPathElement;
  head: SVGPathElement;
  hit: SVGPathElement;
  L: number;
  d: string;
  kind: string;
  broken: boolean;
  dark: boolean;
  pts: XY[] | null;
  restPts: XY[] | null;
  pair: string;
  dLane: string | null;
  dRest: string | null;
  hot: boolean;
  morph: boolean;
}

/** TrailDot is a grid dot a move's trail lights: where along the trail it lights and fades, and how much. */
export interface TrailDot {
  el: SVGCircleElement;
  tc: number;
  se: number;
  sl: number;
  n2: number;
  peak: number;
  tau: number;
  te: number | null;
  tl: number | null;
  v: number;
}

/** Step is what a container's card says it's doing. */
export type Step = "move" | "hold" | "serve" | "fail" | "restart";

/** Move is the move under way: the glide its traveller follows and how far the daemon has got. */
export interface Move {
  id: string;
  to: string;
  toSlot: number | undefined;
  g: Glide & { cells: { q: number; r: number }[] };
  t0: number;
  s: number;
  step: Step;
  ok: boolean | null;
  why?: string;
  landed: MapView | null;
  dry: boolean;
  hold: number;
  ghost: HTMLElement | null;
  trav: HTMLElement;
  failAt?: number;
  xf?: number;
  /** aiAt is how far along the glide the last afterimage was left. */
  aiAt?: number;
}

/** Drag is a container being dragged: its lifted copy and the slot it would land in. */
export interface Drag {
  c: Box;
  p0: XY;
  on: boolean;
  copy?: HTMLElement;
  preview?: HTMLElement;
  near: [string, number] | null;
}

/** Recent is what a container's card says for a while after a move or a restart. */
export interface Recent {
  word: Step;
  until: number;
  why?: string;
  /** to is where a failed move was going: a map from the daemon showing the container there clears the failure. */
  to?: string;
  gone?: boolean;
}

/** Els are the frame's elements the canvas draws into. */
export interface Els {
  root: HTMLElement;
  canvas: HTMLElement;
  world: HTMLElement;
  layer: SVGSVGElement;
  defs: SVGDefsElement;
  grid: SVGPathElement;
  gridIn: SVGRectElement;
  bands: SVGGElement;
  terr: SVGPathElement;
  glow: SVGGElement;
  flash: SVGGElement;
  trail: SVGGElement;
  terrEdge: SVGPathElement;
  terrDown: SVGPathElement;
  invEdge: SVGPathElement;
  slots: SVGPathElement;
  targets: SVGGElement;
  tie: SVGPathElement;
  mlinks: SVGSVGElement;
  sampler: SVGPathElement;
  lines: SVGSVGElement;
  tiles: HTMLElement;
  labels: HTMLElement;
  hub: HTMLElement;
  invite: HTMLElement;
  ztag: HTMLElement;
}

/** UI is what the frame shows of the canvas's state. */
export class UI {
  sel = $state("main");
  picked = $state<string | null>(null);
  rev = $state(0);
  pct = $state(100);
  drawn = $state(false);
}

/** Scene is the Map's whole drawing state and the lookups the drawing modules share. */
export class Scene {
  D: MapView | null = null;
  pending: MapView | null = null;
  H: Record<string, Host> = {};
  C: Record<string, Box> = {};
  bands: Band[] = [];
  routes: Record<string, Route> = {};
  occ = new Map<string, string>();
  reserved = new Set<string>();
  HR = 32;
  LIFT = 13;
  BX = 34;
  BY = 40;
  HUBR = 50;
  HUBH = 20;
  hoverId: string | null = null;
  hoverHub = false;
  hoverLk: string | null = null;
  hoverM: string | null = null;
  move: Move | null = null;
  drag: Drag | null = null;
  recent: Record<string, Recent> = {};
  clock = 0;
  lines: Line[] = [];
  openPairs = new Set<string>();
  rm = false;
  view = { s: 1, tx: 0, ty: 0 };
  CW = 800;
  CH = 600;
  field: Field | null = null;
  fieldKey = "";
  /** terr is the territories' outlines as path data, which the ground leaves to the inner grid. */
  terr = "";
  road: ((from: string, to: string) => Laid | null) | null = null;
  trail: TrailDot[] = [];
  swaps: { ln: Line; t0: number; pts: XY[]; rev: boolean; full: string }[] = [];
  flashes: { t0: number; g: SVGGElement; dots: { el: SVGCircleElement; s: Spark }[] }[] = [];
  ghostPoly: XY[] | null = null;
  readonly ui = new UI();

  constructor(
    readonly els: Els,
    readonly id: string,
  ) {}

  get sel(): string {
    return this.ui.sel;
  }
  get picked(): string | null {
    return this.ui.picked;
  }

  slotXY(host: string, i: number): XY {
    const s = this.H[host]?.slots.find((x) => x.index === i);
    return s ? [s.x, s.y] : [0, 0];
  }
  hostDown(h: string): boolean {
    return !!this.H[h]?.down;
  }
  freeSlots(h: string): number[] {
    const host = this.H[h];
    if (!host || host.down) return [];
    return host.slots
      .filter((s) => !this.occ.has(slotKey(h, s.index)) && !this.reserved.has(slotKey(h, s.index)))
      .map((s) => s.index);
  }
  /** nextSlot is the slot a container dropped on machine h goes into: the first free one in the daemon's fill order. */
  nextSlot(h: string): number | undefined {
    const free = new Set(this.freeSlots(h));
    return (this.H[h]?.lay.fill ?? []).find((i) => free.has(i));
  }
  machineAt(x: number, y: number): string | null {
    for (const h of Object.values(this.H)) if (inPoly(h.poly, x, y)) return h.id;
    return null;
  }
  bandBetween(a: string, b: string): Band | undefined {
    const p = [a, b].sort().join("|");
    return this.bands.find((l) => [l.a, l.b].sort().join("|") === p);
  }
  wtOf(key: string): MapWorktree | null {
    return this.D?.worktrees?.find((w) => w.key === key) ?? null;
  }
  uses(): Set<string> {
    return new Set(this.wtOf(this.sel)?.uses ?? []);
  }
  hostName(h: string): string {
    return this.H[h]?.name ?? this.D?.hosts?.[h]?.name ?? h;
  }
}

/** slotKey names a machine's slot in the occupied and reserved sets. */
export const slotKey = (host: string, i: number): string => host + "#" + i;
