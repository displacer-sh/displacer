/**
 * The Map's canvas: a project's containers on its machines, drawn from
 * `/app/v1/map/{id}` (the daemon's layout and what the page adds to it) and
 * redrawn when its version changes. Machines are hexagonal territories on a
 * fine grid of dots. Containers are isometric prisms in their slots. Links
 * are bands, and routes run through the gutters and along the bands. A
 * redraw replaces the parts in one synchronous pass, so it never flickers. A
 * newer map waits while a move or a drag is under way.
 *
 * @module
 */
import type { MapView } from "../api/gen/daemon";
import { drawBands, drawGround, drawHub, drawInvite, drawLabels, drawSlots, drawTiles, measureNames } from "./draw";
import { land, tickFlash } from "./flash";
import { isPart, pick, render } from "./focus";
import { landings, shown } from "./format";
import { px } from "./geom";
import { drawLines, pulse, tickSwaps } from "./lines";
import { drawTrail, externalMoves, saw, startMove, tick, type MoveOpts } from "./move";
import { listen } from "./pointer";
import { roads } from "../../../shared/roads.js";
import { Scene, slotKey, type Els } from "./scene.svelte";
import { fitView, measure, refit, zoomAt, zoomBy } from "./view";

const lastKey = (id: string) => "map-wt:" + id;

declare global {
  interface Window {
    /** displacerMap is the shown Map's {@link MapCanvas.hooks}, for checks and screenshots. */
    displacerMap?: ReturnType<MapCanvas["hooks"]>;
  }
}

/**
 * draw draws the whole map from one MapView. The first map picks the worktree
 * shown last in this browser session and fits the view. Later maps keep the
 * view and flash the containers that landed.
 */
export function draw(S: Scene, d: MapView): void {
  const prev = S.D;
  S.D = d;
  S.pending = null;
  for (const c of d.layout.containers ?? []) {
    const r = S.recent[c.id];
    if (r?.word === "fail" && r.to === c.host) delete S.recent[c.id]; // it got there after all
  }
  const u = d.layout.units;
  const P = px([1, 0])[0];
  S.HR = u.tileRadius * P;
  S.LIFT = u.tileLift * P;
  S.HUBR = u.hubRadius * P;
  S.HUBH = u.hubLift * P;
  S.BX = S.HR + 2;
  S.BY = (S.HR * Math.sqrt(3)) / 2 + 2 + S.LIFT;
  S.H = {};
  S.occ = new Map();
  S.reserved = new Set();
  for (const h of d.layout.hosts ?? []) {
    const info = d.hosts?.[h.id] ?? { id: h.id, name: h.name, kind: "", icon: "", mark: "" };
    S.H[h.id] = {
      ...info,
      lay: h,
      poly: h.polygon.map(px),
      centre: px(h.centre),
      label: px(h.label),
      slots: (h.slots ?? []).map((s) => {
        const [x, y] = px(s.centre);
        return { index: s.index, ax: [s.at.q, s.at.r], x, y };
      }),
    };
  }
  S.C = {};
  for (const c of d.layout.containers ?? []) {
    const info = d.containers?.[c.id];
    if (!info) continue;
    S.C[c.id] = { ...info, host: c.host, slot: c.slot, ax: [c.at.q, c.at.r], el: document.createElement("div") };
    S.occ.set(slotKey(c.host, c.slot), c.id);
  }
  if (!prev) {
    let last: string | null = null;
    try {
      last = sessionStorage.getItem(lastKey(d.id));
    } catch {
      /* session storage may be unavailable; then the choice is this page's alone */
    }
    S.ui.sel = shown(d, last);
  } else if (!S.wtOf(S.sel)) S.ui.sel = "main";
  const p = S.picked;
  if (p && !isPart(p) && !S.C[p]) S.ui.picked = null;
  const focused = (document.activeElement as HTMLElement | null)?.closest<HTMLElement>(".hx")?.dataset.id;
  drawInvite(S);
  drawGround(S);
  drawTiles(S);
  if (focused) S.C[focused]?.el.focus({ preventScroll: true });
  drawLabels(S);
  drawHub(S);
  drawBands(S);
  S.road = roads(d.layout, (id) => S.C[id]);
  drawLines(S);
  drawSlots(S);
  render(S);
  if (!prev) {
    measure(S);
    fitView(S, true);
    S.ui.drawn = true;
  } else for (const id of landings(prev, d)) land(S, id);
  externalMoves(S);
}

/** MapCanvas runs one Map: its scene, its frame loop and what the frame asks of it. */
export class MapCanvas {
  readonly S: Scene;
  private stops: (() => void)[] = [];
  private frozen = false;

  constructor(els: Els, id: string) {
    this.S = new Scene(els, id);
  }

  /** start wires the canvas, starts its frame loop and follows reduced motion. It answers a function that stops all of it. */
  start(): () => void {
    const S = this.S;
    const rmq = matchMedia("(prefers-reduced-motion: reduce)");
    S.rm = rmq.matches;
    const onRm = (m: MediaQueryListEvent) => (S.rm = m.matches);
    rmq.addEventListener("change", onRm);
    const ro = new ResizeObserver(() => refit(S));
    ro.observe(S.els.canvas);
    let raf = 0;
    let last = performance.now();
    const frame = (now: number) => {
      const dt = Math.min(0.1, (now - last) / 1000);
      last = now;
      if (!this.frozen) S.clock += dt;
      this.step(this.frozen ? 0 : dt);
      raf = requestAnimationFrame(frame);
    };
    raf = requestAnimationFrame(frame);
    const names = () => S.D && measureNames(S);
    void document.fonts?.ready.then(names);
    this.stops.push(
      listen(S, (d) => draw(S, d)),
      () => rmq.removeEventListener("change", onRm),
      () => ro.disconnect(),
      () => cancelAnimationFrame(raf),
    );
    return () => this.stops.forEach((f) => f());
  }

  private step(dt: number): void {
    const S = this.S;
    if (!S.D) return;
    if (S.move && dt > 0) tick(S, dt);
    if (S.swaps.length) tickSwaps(S);
    const p = S.picked;
    const r = p ? S.recent[p] : undefined;
    if (!S.move && r && r.until <= S.clock && !r.gone) {
      r.gone = true;
      render(S);
    }
    drawTrail(S);
    if (S.flashes.length) tickFlash(S);
    for (const ln of S.lines) pulse(S, ln, S.clock);
  }

  /** receive takes a map from the daemon: drawn now, or held while a move or a drag is under way. */
  receive(d: MapView): void {
    const S = this.S;
    if (S.D && d.version === S.D.version) return;
    if (S.move || S.drag) {
      S.pending = d;
      if (S.move) saw(S.move, d);
      return;
    }
    draw(S, d);
  }

  /** select shows a worktree's routes and marks. */
  select(key: string): void {
    const S = this.S;
    S.ui.sel = key;
    try {
      sessionStorage.setItem(lastKey(S.D?.id ?? S.id), key);
    } catch {
      /* session storage may be unavailable; then the choice is this page's alone */
    }
    if (S.picked?.startsWith("ln:")) S.ui.picked = null;
    drawLines(S);
    render(S);
  }

  /** pick selects what the card shows; see {@link pick} in focus.ts. */
  pick(id: string | null): void {
    pick(this.S, id);
  }

  /** pickService picks the shown worktree's container of service, if there is one. */
  pickService(service: string): void {
    const uses = this.S.uses();
    const c = Object.values(this.S.C).find((x) => x.service === service && uses.has(x.id));
    if (c) pick(this.S, c.id);
  }

  /** moveTo starts moving container id to machine to. It's false when a move is under way or there's nothing to move. */
  moveTo(id: string, to: string, o: MoveOpts = {}): boolean {
    return startMove(this.S, id, to, undefined, null, o);
  }

  /** zoom zooms in, out, to fit, or back to 100%. */
  zoom(how: "in" | "out" | "fit" | "reset"): void {
    const S = this.S;
    if (how === "in") zoomBy(S, 1.25);
    else if (how === "out") zoomBy(S, 0.8);
    else if (how === "fit") fitView(S);
    else zoomAt(S, 1, [S.CW / 2, S.CH / 2]);
  }

  /** refit fits the map again once a card opens or closes. */
  refit(): void {
    fitView(this.S);
  }

  /** hooks are for checks and screenshots, not the UI: start a move, land, freeze time, step a frame, read the state. */
  hooks() {
    const S = this.S;
    return {
      move: (id: string, to: string, o: MoveOpts = {}) => this.moveTo(id, to, o),
      land: (id: string) => land(S, id),
      freeze: (on: boolean) => {
        this.frozen = on;
        S.els.root.classList.toggle("still", on);
      },
      step: (dt = 1 / 60) => {
        S.clock += dt;
        this.step(dt);
      },
      state: () => ({
        version: S.D?.version,
        sel: S.sel,
        picked: S.picked,
        move: S.move && { id: S.move.id, to: S.move.to, step: S.move.step },
      }),
    };
  }
}
