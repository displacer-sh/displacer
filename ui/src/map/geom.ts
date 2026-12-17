/**
 * The Map's grid and shapes. The canvas is a grid of pointy-top cells 13 px
 * flat to flat. One unit of the daemon's layout is four cells, a slot's
 * step. Everything here is pure: positions in, path data out.
 *
 * @module
 */

/** XY is a point in map px. */
export type XY = [number, number];

/** W is a cell's width, flat to flat, in map px. */
export const W = 13;
/** RR is a cell's circumradius. */
export const RR = W / Math.sqrt(3);
/** PXU is map px per layout unit. */
export const PXU = 4 * W * Math.sqrt(3);

/** cxy is the centre of grid cell (q, r). */
export const cxy = (q: number, r: number): XY => [W * (q + r / 2), 1.5 * RR * r];

/** px turns a layout point into map px. */
export const px = (p: readonly number[]): XY => [(p[0] ?? 0) * PXU, (p[1] ?? 0) * PXU];

/** hash is a cell's stable pseudo-random number in [0, 1), by salt. */
export function hash(q: number, r: number, salt: number): number {
  let h = (Math.imul(q, 73856093) ^ Math.imul(r, 19349663) ^ Math.imul(salt, 83492791)) >>> 0;
  h = Math.imul(h ^ (h >>> 13), 1274126177) >>> 0;
  return ((h ^ (h >>> 16)) & 0xffff) / 65536;
}

/** hexpts is a flat-top hexagon's corners, from the right going clockwise. */
export const hexpts = (x: number, y: number, r: number): XY[] =>
  [0, 1, 2, 3, 4, 5].map((k) => [x + r * Math.cos((k * Math.PI) / 3), y + r * Math.sin((k * Math.PI) / 3)]);

/** polyd is a closed polygon's path data. */
export const polyd = (P: readonly XY[]): string =>
  "M" + P.map((p) => p[0].toFixed(2) + " " + p[1].toFixed(2)).join("L") + "Z";

/** hexd is a flat-top hexagon's path data. */
export const hexd = (x: number, y: number, r: number): string => polyd(hexpts(x, y, r));

/** pairOf names an unordered pair of hosts. */
export const pairOf = (a: string, b: string): string => [a, b].sort().join("|");

const f1 = (v: number) => v.toFixed(1);

/**
 * dpath is a stepped path with rounded corners of radius `rad`, as roads and
 * bands turn on the grid's corners. Points on a straight run are dropped
 * first.
 */
export function dpath(pts: readonly XY[] | null | undefined, rad = 4): string {
  if (!pts || pts.length < 2) return "";
  const k: XY[] = [pts[0]!];
  for (let i = 1; i < pts.length - 1; i++) {
    const [ax, ay] = k[k.length - 1]!;
    const [bx, by] = pts[i]!;
    const [cx, cy] = pts[i + 1]!;
    if (Math.abs((bx - ax) * (cy - by) - (by - ay) * (cx - bx)) > 1e-3) k.push(pts[i]!);
  }
  k.push(pts[pts.length - 1]!);
  let d = `M${f1(k[0]![0])} ${f1(k[0]![1])}`;
  for (let i = 1; i < k.length - 1; i++) {
    const p = k[i - 1]!;
    const b = k[i]!;
    const n = k[i + 1]!;
    const l1 = Math.hypot(b[0] - p[0], b[1] - p[1]) || 1;
    const l2 = Math.hypot(n[0] - b[0], n[1] - b[1]) || 1;
    const r = Math.min(rad, l1 / 2, l2 / 2);
    d +=
      `L${f1(b[0] + ((p[0] - b[0]) / l1) * r)} ${f1(b[1] + ((p[1] - b[1]) / l1) * r)}` +
      `Q${f1(b[0])} ${f1(b[1])} ${f1(b[0] + ((n[0] - b[0]) / l2) * r)} ${f1(b[1] + ((n[1] - b[1]) / l2) * r)}`;
  }
  const z = k[k.length - 1]!;
  return d + `L${f1(z[0])} ${f1(z[1])}`;
}

/**
 * legs is a band's path as it's dotted: whole, or for a band through the
 * hub, each machine's leg drawn out from the hub's centre. A machine has
 * one leg to the hub whatever number of bands run on it, so its dots
 * start from the hub and fall in the same places for every one of them.
 */
export function legs(pts: XY[], hub: XY | null): XY[][] {
  const k = hub ? pts.findIndex((p) => Math.abs(p[0] - hub[0]) < 0.01 && Math.abs(p[1] - hub[1]) < 0.01) : -1;
  if (k <= 0 || k >= pts.length - 1) return [pts];
  return [pts.slice(0, k + 1).reverse(), pts.slice(k)];
}

/** inPoly says whether (x, y) is inside polygon P (even-odd). */
export function inPoly(P: readonly XY[], x: number, y: number): boolean {
  let inside = false;
  for (let i = 0, j = P.length - 1; i < P.length; j = i++) {
    const [xi, yi] = P[i]!;
    const [xj, yj] = P[j]!;
    if (yi > y !== yj > y && x < ((xj - xi) * (y - yi)) / (yj - yi) + xi) inside = !inside;
  }
  return inside;
}

/** Glide is a polyline with its running length: where a moving container goes. */
export interface Glide {
  P: XY[];
  S: number[];
  L: number;
}

/** glide measures a polyline's running length. */
export function glide(P: XY[]): Glide {
  const S = [0];
  for (let i = 1; i < P.length; i++) S.push(S[i - 1]! + Math.hypot(P[i]![0] - P[i - 1]![0], P[i]![1] - P[i - 1]![1]));
  return { P, S, L: S[S.length - 1]! };
}

/** along is the point s px along a glide. */
export function along(g: Glide, s: number): XY {
  let i = 1;
  while (i < g.S.length - 1 && g.S[i]! < s) i++;
  const a = g.P[i - 1] ?? g.P[0]!;
  const b = g.P[i] ?? a;
  const seg = g.S[i]! - g.S[i - 1]! || 1;
  const u = Math.max(0, Math.min(1, (s - g.S[i - 1]!) / seg));
  return [a[0] + (b[0] - a[0]) * u, a[1] + (b[1] - a[1]) * u];
}

/** esc escapes text for markup. */
export const esc = (s: unknown): string =>
  String(s ?? "").replace(/[&<>"]/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" })[c] ?? c);
