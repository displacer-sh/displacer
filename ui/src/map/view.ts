/**
 * Navigating the Map: zoom about the pointer, pan by scrolling or by dragging
 * open ground, and fit the machines to the canvas. The world is one
 * transformed layer. Labels and chips hold a legible size zoomed out.
 *
 * @module
 */
import { fitChip } from "./focus";
import { px, type XY } from "./geom";
import type { Scene } from "./scene.svelte";

/** SMIN is the least zoom. */
export const SMIN = 0.2;
/** SMAX is the most zoom. */
export const SMAX = 2.5;
const FITMAX = 1.15;

/**
 * applyView sets the world's transform for the view and sizes what holds a
 * legible size zoomed out. A machine's name grows only as far as the room the
 * layout keeps for it (its labelFar box).
 */
export function applyView(S: Scene): void {
  const v = S.view;
  const root = S.els.root;
  S.els.world.style.transform = `translate(${v.tx.toFixed(2)}px,${v.ty.toFixed(2)}px) scale(${v.s.toFixed(4)})`;
  S.ui.pct = Math.round(v.s * 100);
  root.style.setProperty("--zs", v.s.toFixed(4));
  root.style.setProperty("--ls", Math.max(1, 1 / v.s).toFixed(4));
  root.classList.toggle("z-mid", v.s < 1);
  root.classList.toggle("z-lo", v.s < 0.8);
  root.classList.toggle("z-far", v.s < 0.5);
  const h0 = S.D?.layout.hosts?.[0];
  const far = h0
    ? [
        px(h0.labelFar[1] ?? [0, 0])[0] - px(h0.labelFar[0] ?? [0, 0])[0],
        px(h0.labelFar[1] ?? [0, 0])[1] - px(h0.labelFar[0] ?? [0, 0])[1],
      ]
    : null;
  for (const t of S.els.labels.querySelectorAll<HTMLElement>(".tl")) {
    const fit = far ? Math.min(far[0]! / Math.max(1, t.offsetWidth), far[1]! / Math.max(1, t.offsetHeight)) : Infinity;
    t.style.setProperty("--lt", Math.max(1, Math.min(0.88 / v.s, fit)).toFixed(4));
  }
  for (const l of S.bands) fitChip(S, l);
  fitGround(S);
}

/**
 * fitGround lays the ground's dots over what the canvas shows, a screen's
 * width and height more on every side so a pan doesn't outrun it, with the
 * territories cut out. The dots come from a pattern anchored at the map's
 * origin, so they hold still as the rect moves. Chrome stops drawing a
 * pattern over a rect far bigger than the screen, so the rect follows the
 * view instead of reaching past every view.
 */
export function fitGround(S: Scene): void {
  const v = S.view;
  const c = S.els.canvas;
  if (!c) return;
  const w = c.clientWidth / v.s;
  const h = c.clientHeight / v.s;
  const x0 = -v.tx / v.s - w;
  const y0 = -v.ty / v.s - h;
  const r = (n: number) => n.toFixed(0);
  S.els.grid.setAttribute("d", `M${r(x0)} ${r(y0)}h${r(3 * w)}v${r(3 * h)}h${r(-3 * w)}Z` + S.terr);
}

/** zoomAt zooms to scale s2, keeping the screen point under it still. */
export function zoomAt(S: Scene, s2: number, [cx, cy]: XY): void {
  const v = S.view;
  s2 = Math.min(SMAX, Math.max(minZoom(S), s2));
  const wx = (cx - v.tx) / v.s;
  const wy = (cy - v.ty) / v.s;
  v.s = s2;
  v.tx = cx - wx * s2;
  v.ty = cy - wy * s2;
  applyView(S);
}

let anim = 0;

/** animateTo eases the view to `to` over ms, or jumps there under reduced motion. */
export function animateTo(S: Scene, to: { s: number; tx: number; ty: number }, ms = 250): void {
  cancelAnimationFrame(anim);
  if (S.rm) {
    Object.assign(S.view, to);
    applyView(S);
    return;
  }
  const from = { ...S.view };
  const t0 = performance.now();
  const step = (now: number) => {
    const u = Math.min(1, (now - t0) / ms);
    const e = 1 - Math.pow(1 - u, 3);
    S.view.s = from.s + (to.s - from.s) * e;
    S.view.tx = from.tx + (to.tx - from.tx) * e;
    S.view.ty = from.ty + (to.ty - from.ty) * e;
    applyView(S);
    if (u < 1) anim = requestAnimationFrame(step);
  };
  anim = requestAnimationFrame(step);
}

/** stopAnim stops the view's animation where it is. */
export function stopAnim(): void {
  cancelAnimationFrame(anim);
}

/**
 * fitView has the machines fill the canvas, centred, with the bands too,
 * since a band may swing out past the hosts. A lone host or two never grow
 * past FITMAX, so a tile stays a tile. A card sits in the canvas's top
 * right corner (one open, or the shown worktree's, which opens with the
 * map): the map keeps as much of the canvas as it can with no machine
 * under the card and no label past the right edge, down to the width
 * beside the card.
 */
export function fitView(S: Scene, now = false): void {
  const card = S.CW > 900 && cardShown(S);
  const clash = (f: Fit) => (card && underCard(S, f)) || labelOut(S, f);
  let f = fitOf(S, 0);
  for (let cut = CUT_STEP; f && cut <= CARD_W && clash(f); cut += CUT_STEP) f = fitOf(S, cut);
  if (!f) return;
  const to = placed(S, f);
  if (now) {
    Object.assign(S.view, to);
    applyView(S);
  } else animateTo(S, to);
}

/** CARD_W is the width a card takes from the canvas; fitView gives it up CUT_STEP at a time. */
const CARD_W = 264;
const CUT_STEP = 24;

type Fit = { x0: number; x1: number; y0: number; y1: number; cw: number; s: number };

/** placed is the view that centres a fit in its width. */
function placed(S: Scene, f: Fit): { s: number; tx: number; ty: number } {
  const s = Math.min(FITMAX, f.s);
  return { s, tx: (f.cw - (f.x1 - f.x0) * s) / 2 - f.x0 * s, ty: (S.CH - (f.y1 - f.y0) * s) / 2 - f.y0 * s };
}

/** cardShown says whether a card is in the corner, or is about to be. */
function cardShown(S: Scene): boolean {
  return (
    !!S.picked ||
    !!S.wtOf(S.sel) ||
    [...S.els.canvas.querySelectorAll<HTMLElement>(":scope > .mcard")].some((c) => !c.hidden && c.offsetParent)
  );
}

/** labelOut says whether, fitted by f, a machine's label runs past the canvas's right edge. */
function labelOut(S: Scene, f: Fit): boolean {
  const v = placed(S, f);
  return Object.values(S.H).some((h) => {
    const w = S.els.labels.querySelector<HTMLElement>(`[data-t="${CSS.escape(h.id)}"]`)?.offsetWidth ?? 0;
    return h.label[0] * v.s + v.tx + w * Math.max(1, v.s) > S.CW - 8;
  });
}

/** underCard says whether, fitted by f, a machine, its label or the hub stands under the card's corner. */
function underCard(S: Scene, f: Fit): boolean {
  const v = placed(S, f);
  const card = S.els.canvas.querySelector<HTMLElement>(":scope > .mcard:not([hidden])");
  const x0 = S.CW - 16 - 284 - 12;
  const y1 = 16 + (card?.offsetHeight || 240) + 12;
  const boxes: [number, number, number, number][] = Object.values(S.H).map((h) => {
    const xs = h.poly.map((p) => p[0]);
    const ys = h.poly.map((p) => p[1]);
    return [Math.min(...xs), Math.min(...ys) - 34 / v.s, Math.max(...xs), Math.max(...ys)];
  });
  if (S.D?.layout.hub) {
    const [hx, hy] = px(S.D.layout.hub.centre);
    boxes.push([hx - S.HUBR, hy - S.HUBR - 30, hx + S.HUBR, hy + S.HUBR]);
  }
  return boxes.some(([bx0, by0, bx1]) => bx1 * v.s + v.tx > x0 && by0 * v.s + v.ty < y1);
}

/** OUT is the most the Map zooms out to, unless it needs less to show every machine. */
const OUT = 0.6;

/**
 * minZoom is how far the Map zooms out: OUT, or a little past the zoom that
 * fits every machine when that's less. Past it there's nothing more to see,
 * only more ground.
 */
export function minZoom(S: Scene): number {
  const f = fitOf(S, cardShown(S) && S.CW > 900 ? CARD_W : 0);
  return f ? Math.max(SMIN, Math.min(OUT, f.s * 0.8)) : OUT;
}

/**
 * fitOf is the extent fitView fits (the hosts, the hub, a ghost, the
 * bands), the canvas width it has (less cut, for a card) and the zoom that
 * fits it.
 */
function fitOf(S: Scene, cut: number): Fit | null {
  if (!S.D) return null;
  const xs: number[] = [];
  const ys: number[] = [];
  for (const h of Object.values(S.H))
    for (const [x, y] of h.poly) {
      xs.push(x);
      ys.push(y);
    }
  if (S.D.layout.hub) {
    const [hx, hy] = px(S.D.layout.hub.centre);
    xs.push(hx - S.HUBR, hx + S.HUBR);
    ys.push(hy - S.HUBR - 30, hy + S.HUBR);
  }
  for (const [x, y] of S.ghostPoly ?? []) {
    xs.push(x);
    ys.push(y);
  }
  for (const l of S.bands)
    for (const [x, y] of l.pts) {
      xs.push(x);
      ys.push(y);
    }
  if (!xs.length) return null;
  const x0 = Math.min(...xs);
  const x1 = Math.max(...xs);
  const y0 = Math.min(...ys) - 34;
  const y1 = Math.max(...ys);
  const pad = S.CW < 700 ? 24 : 40;
  const cw = S.CW - cut;
  const s = Math.max(SMIN, Math.min((cw - 2 * pad) / (x1 - x0), (S.CH - 2 * pad) / (y1 - y0)));
  return { x0, x1, y0, y1, cw, s };
}

/** zoomBy zooms by factor f about the canvas's centre. */
export function zoomBy(S: Scene, f: number): void {
  const v = S.view;
  const s2 = Math.min(SMAX, Math.max(minZoom(S), v.s * f));
  const cx = S.CW / 2;
  const cy = S.CH / 2;
  animateTo(S, { s: s2, tx: cx - ((cx - v.tx) / v.s) * s2, ty: cy - ((cy - v.ty) / v.s) * s2 }, 180);
}

/** measure reads the canvas's size. */
export function measure(S: Scene): void {
  const c = S.els.canvas;
  if (c.clientWidth) {
    S.CW = c.clientWidth;
    S.CH = c.clientHeight;
  }
}

/** refit measures the canvas and fits the map again when its size changed. */
export function refit(S: Scene): void {
  const w0 = S.CW;
  const h0 = S.CH;
  measure(S);
  if (S.D && (w0 !== S.CW || h0 !== S.CH)) fitView(S, true);
}
