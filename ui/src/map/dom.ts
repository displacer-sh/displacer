/**
 * Small DOM helpers for the Map's canvas. Sizes and places go through the
 * CSSOM because the page's CSP allows no style attributes.
 *
 * @module
 */
import { hexd, hexpts } from "./geom";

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

/**
 * prism is the markup of a container's or the hub's tile: three side faces
 * under a raised top face, as an svg sized to its box. `r` is the hexagon's
 * radius and `h` the side faces' height. `extra` draws the higher sides a
 * lifted (dragged) prism shows. `top` is the top face's class.
 */
export function prism(r: number, h: number, extra = 0, top = "top"): string {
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
    `<g class="lo">${sides(h)}</g>${extra ? `<g class="hi">${sides(extra)}</g>` : ""}` +
    `<g class="${top}"><path class="hf" d="${hexd(0, 0, r)}"/><path class="lr" d="${hexd(0, 0, r)}"/></g></svg>`
  );
}
