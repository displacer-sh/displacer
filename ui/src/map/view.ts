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
}

/** zoomAt zooms to scale s2, keeping the screen point under it still. */
export function zoomAt(S: Scene, s2: number, [cx, cy]: XY): void {
  const v = S.view;
  s2 = Math.min(SMAX, Math.max(SMIN, s2));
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
 * past FITMAX, so a tile stays a tile.
 */
export function fitView(S: Scene, now = false): void {
  if (!S.D) return;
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
  if (!xs.length) return;
  const x0 = Math.min(...xs);
  const x1 = Math.max(...xs);
  const y0 = Math.min(...ys) - 34;
  const y1 = Math.max(...ys);
  const pad = S.CW < 700 ? 24 : 40;
  const cardOpen = [...S.els.canvas.querySelectorAll<HTMLElement>(":scope > .mcard")].some(
    (c) => !c.hidden && c.offsetParent,
  );
  const cw = S.CW - (cardOpen && S.CW > 900 ? 264 : 0);
  const s2 = Math.min(FITMAX, Math.max(SMIN, Math.min((cw - 2 * pad) / (x1 - x0), (S.CH - 2 * pad) / (y1 - y0))));
  const to = { s: s2, tx: (cw - (x1 - x0) * s2) / 2 - x0 * s2, ty: (S.CH - (y1 - y0) * s2) / 2 - y0 * s2 };
  if (now) {
    Object.assign(S.view, to);
    applyView(S);
  } else animateTo(S, to);
}

/** zoomBy zooms by factor f about the canvas's centre. */
export function zoomBy(S: Scene, f: number): void {
  const v = S.view;
  const s2 = Math.min(SMAX, Math.max(SMIN, v.s * f));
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
