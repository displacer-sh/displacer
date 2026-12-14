/**
 * The Map's ground. The dot field fades out at its edges in a ragged, organic
 * way instead of ending on a rectangle. The pointer's glow swells the dots
 * near it. When a moved container lands, the grid dots around its tile light
 * in tangerine for a moment, nearest first. The fade, the glow's falloff and
 * the noise come from shared/draw.js, so the website's dots match. It's all
 * pure: cells in, dots out.
 *
 * @module
 */
import { FADE_FLOOR, GLOW_GROW, GLOW_R as GLOW_AT, HT_SIZES, fade, fnv, glowAt } from "../../../shared/draw.js";
import { RR, W, inPoly, type XY } from "./geom";

export { fnv };

/** Field is the ground: its box [x, y, w, h] in map px and the territories it leaves to the inner grid. */
export interface Field {
  box: [number, number, number, number];
  polys: XY[][];
}

/** PAD is how far the field reaches past the map's extent, room for the fade to spend itself. */
export const PAD = 96;

/** fieldOf is the field around points (every territory corner, band point, the hub, the labels' tops). */
export function fieldOf(pts: XY[], polys: XY[][], top: number): Field {
  const xs = pts.map((p) => p[0]);
  const ys = pts.map((p) => p[1]);
  const x0 = Math.min(...xs) - PAD;
  const y0 = Math.min(top, ...ys) - PAD * 0.7;
  return { box: [x0, y0, Math.max(...xs) + PAD - x0, Math.max(...ys) + PAD - y0], polys };
}

/** depth is how far inside the field's box a point is, in map px, on all four sides. */
export function depth(f: Field, x: number, y: number): number {
  const [bx, by, bw, bh] = f.box;
  return Math.min(x - bx, y - by, bx + bw - x, by + bh - y);
}

/** inTerr says whether (x, y) is inside one of the field's territories. */
export const inTerr = (f: Field, x: number, y: number): boolean => f.polys.some((p) => inPoly(p, x, y));

/** dot is a ground dot's radius at cell (q, r), or 0 where the edge has thinned it out. */
export function dot(f: Field, q: number, r: number): number {
  const x = W * (q + r / 2);
  const y = 1.5 * RR * r;
  const s = fade(depth(f, x, y), x, y, W, q + "|" + r);
  return s ? FADE_FLOOR + (1 - FADE_FLOOR) * s : 0;
}

/** ground is every ground dot outside the territories, as one path. */
export function ground(f: Field): string {
  const [bx, by, bw, bh] = f.box;
  const rs = 1.5 * RR;
  let d = "";
  for (let r = Math.ceil(by / rs); r * rs <= by + bh; r++) {
    const y = r * rs;
    for (let q = Math.ceil(bx / W - r / 2); W * (q + r / 2) <= bx + bw; q++) {
      const x = W * (q + r / 2);
      if (inTerr(f, x, y)) continue;
      const k = dot(f, q, r);
      if (!k) continue;
      const kk = k.toFixed(2);
      d += `M${(x - k).toFixed(1)} ${y.toFixed(1)}a${kk} ${kk} 0 1 0 ${(2 * k).toFixed(2)} 0a${kk} ${kk} 0 1 0 ${(-2 * k).toFixed(2)} 0Z`;
    }
  }
  return d;
}

/** A lit dot: where, how big, how bright (0 to 1). */
export interface Lit {
  x: number;
  y: number;
  r: number;
  o: number;
}

/** GLOW_R is the glow's reach in map px. */
export const GLOW_R = GLOW_AT;

/**
 * glow is the pointer's glow at p. Dots within GLOW_R of it swell and
 * brighten by t = (1 - d / GLOW_R)², to a radius of base + 1.4t. Inside a
 * territory the base is the inner grid's 1.6. Out on the ground a dot glows
 * only where the field drew one, in proportion to its strength, so the glow
 * fades with the field's edge.
 */
export function glow(f: Field, p: XY): Lit[] {
  const rs = 1.5 * RR;
  const rows = Math.ceil(GLOW_R / rs) + 1;
  const cols = Math.ceil(GLOW_R / W) + 1;
  const r0 = Math.round(p[1] / rs);
  const out: Lit[] = [];
  for (let r = r0 - rows; r <= r0 + rows; r++) {
    const q0 = Math.round(p[0] / W - r / 2);
    for (let q = q0 - cols; q <= q0 + cols; q++) {
      const x = W * (q + r / 2);
      const y = r * rs;
      const d = Math.hypot(x - p[0], y - p[1]);
      if (d >= GLOW_R) continue;
      let t = glowAt(d, GLOW_R);
      let base = 1.6;
      if (!inTerr(f, x, y)) {
        base = dot(f, q, r);
        if (!base) continue;
        t *= (base - FADE_FLOOR) / (1 - FADE_FLOOR);
      }
      if (t < 0.01) continue;
      out.push({ x, y, r: base + t * GLOW_GROW, o: t });
    }
  }
  return out;
}

/** A landing dot: lit at t0 ms to peak, in the Crescent's lighter tangerine when c. */
export interface Spark {
  x: number;
  y: number;
  r: number;
  t0: number;
  peak: number;
  c: boolean;
}

/** FLASH_MS is how long a landing's flash runs. */
export const FLASH_MS = 760;
const FR = 7 * W;
const SZ = HT_SIZES;

/**
 * landing is the flash around a tile of radius hr that landed at c: the grid
 * dots within seven cells of it in a territory, lit nearest first. Their
 * sizes step down outward through the Crescent's six. Each dot takes its step
 * a little early or late, by {@link fnv}, so no ring is a clean circle.
 */
export function landing(f: Field, c: XY, hr: number): Spark[] {
  const rs = 1.5 * RR;
  const r0 = Math.round(c[1] / rs);
  const rows = Math.ceil(FR / rs) + 1;
  const out: Spark[] = [];
  for (let r = r0 - rows; r <= r0 + rows; r++) {
    const q0 = Math.round(c[0] / W - r / 2);
    for (let q = q0 - 7; q <= q0 + 7; q++) {
      const x = W * (q + r / 2);
      const y = r * rs;
      const d = Math.hypot(x - c[0], y - c[1]);
      if (d >= FR || d < hr * 0.9 || !inTerr(f, x, y)) continue;
      const u = d / FR;
      const j = Math.max(0, Math.min(5, Math.floor(u * 6 + (fnv(q + "|" + r + "|land") * 2 - 1) * 0.9)));
      out.push({
        x,
        y,
        r: (4.2 * SZ[j]!) / SZ[0]!,
        t0: 20 + u * 240,
        peak: Math.min(1, 1.1 * (1 - u) ** 0.6),
        c: j < 2,
      });
    }
  }
  return out;
}

const ease = (t: number) => (t < 0.5 ? 4 * t * t * t : 1 - (-2 * t + 2) ** 3 / 2);

/** sparkAt is a landing dot's opacity ms after the landing: in over 90 ms, out over 380. */
export function sparkAt(s: Spark, ms: number): number {
  const k = ms - s.t0;
  if (k <= 0) return 0;
  if (k < 90) return s.peak * ease(k / 90);
  return s.peak * Math.max(0, 1 - ease(Math.min(1, (k - 90) / 380)));
}
