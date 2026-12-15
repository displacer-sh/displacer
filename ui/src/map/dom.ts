/**
 * Small DOM helpers for the Map's canvas. Sizes and places go through the
 * CSSOM because the page's CSP allows no style attributes.
 *
 * @module
 */
import { htDot } from "../../../shared/draw.js";
import { hexd, hexpts, inPoly, type XY } from "./geom";

const NS = "http://www.w3.org/2000/svg";

/** svgEl makes an SVG element with attrs and appends it to parent, if there is one. */
export function svgEl<K extends keyof SVGElementTagNameMap>(
  parent: Element | null,
  tag: K,
  attrs: Record<string, string | number> = {},
): SVGElementTagNameMap[K] {
  const e = document.createElementNS(NS, tag);
  for (const a in attrs) e.setAttribute(a, String(attrs[a]));
  if (parent) parent.appendChild(e);
  return e;
}

/** put places el so (x, y) is its centre and it is 2bx by 2by. */
export function put(el: HTMLElement, x: number, y: number, bx: number, by: number): void {
  el.style.left = (x - bx).toFixed(2) + "px";
  el.style.top = (y - by).toFixed(2) + "px";
  el.style.width = (2 * bx).toFixed(2) + "px";
  el.style.height = (2 * by).toFixed(2) + "px";
}

/** ALERT is the alert icon's markup, a ring around an exclamation mark. */
export const ALERT =
  '<svg class="i" viewBox="0 0 24 24" aria-hidden="true"><circle cx="12" cy="12" r="8.5" fill="none" stroke="currentColor" stroke-width="3"/>' +
  '<path d="M10.5 6.5H13.5V13.5H10.5Z" fill="currentColor"/><path d="M10.5 15.5H13.5V18.5H10.5Z" fill="currentColor"/></svg>';

const f2 = (v: number) => v.toFixed(2);

/** AI_SHIFT is how far left of its tile the afterimage is printed, per px of radius (the wordmark's sits 10 of 104 left). */
const AI_SHIFT = 0.15;
const aiCache = new Map<string, string>();

/**
 * afterimage is a tile's silhouette (its base hexagon swept up by h) printed
 * in the Crescent mark's dots, as path data about the tile's base centre and
 * shifted left like the wordmark's afterimage. The dots sit on a square grid
 * r / 11.5 apart, each 0.2675 of that from centre to edge, as the wordmark's
 * do. It's the same for every tile of a size, so it's made once.
 */
export function afterimage(r: number, h: number): string {
  const key = r + "|" + h;
  const hit = aiCache.get(key);
  if (hit !== undefined) return hit;
  const P = hexpts(0, 0, r);
  const up = (p: XY): XY => [p[0], p[1] - h];
  const sil: XY[] = [P[0]!, P[1]!, P[2]!, P[3]!, up(P[3]!), up(P[4]!), up(P[5]!), up(P[0]!)];
  const pitch = r / 11.5;
  const dot = pitch * 0.2675;
  const dx = -AI_SHIFT * r;
  let d = "";
  for (let j = Math.floor((-r - h) / pitch); j * pitch < r; j++)
    for (let i = Math.floor(-r / pitch); i * pitch < r; i++) {
      const x = (i + 0.5) * pitch;
      const y = (j + 0.5) * pitch;
      if (inPoly(sil, x, y)) d += htDot(x + dx, y, dot);
    }
  aiCache.set(key, d);
  return d;
}

/**
 * prism is the markup of a container's or the hub's tile: three side faces
 * under a raised top face, as an svg sized to its box. `r` is the hexagon's
 * radius and `h` the side faces' height. `extra` draws the higher sides a
 * lifted (dragged) prism shows. `top` is the top face's class. `ghost` prints
 * the tile's {@link afterimage} behind it.
 */
export function prism(r: number, h: number, extra = 0, top = "top", ghost = false): string {
  const P = hexpts(0, 0, r);
  const bx = r + 2;
  const by = (r * Math.sqrt(3)) / 2 + 2 + h;
  const quad = (a: number[], b: number[], hh: number) =>
    `M${f2(a[0]!)} ${f2(a[1]!)}L${f2(b[0]!)} ${f2(b[1]!)}L${f2(b[0]!)} ${f2(b[1]! - hh)}L${f2(a[0]!)} ${f2(a[1]! - hh)}Z`;
  const sides = (hh: number) =>
    `<path class="sd sd-r" d="${quad(P[0]!, P[1]!, hh)}"/><path class="sd sd-f" d="${quad(P[1]!, P[2]!, hh)}"/>` +
    `<path class="sd sd-l" d="${quad(P[2]!, P[3]!, hh)}"/>`;
  return (
    `<svg class="hb" viewBox="${f2(-bx)} ${f2(-by)} ${f2(2 * bx)} ${f2(2 * by)}" aria-hidden="true">` +
    (ghost ? `<path class="ai" d="${afterimage(r, h)}"/>` : "") +
    `<g class="lo">${sides(h)}</g>${extra ? `<g class="hi">${sides(extra)}</g>` : ""}` +
    `<g class="${top}"><path class="hf" d="${hexd(0, 0, r)}"/><path class="lr" d="${hexd(0, 0, r)}"/></g></svg>`
  );
}
