/**
 * The icon set as SVG markup, for `{@html}`. Everything here is fixed
 * markup from the generated modules. A name is only ever looked up, never
 * put into the markup, so nothing a daemon answers reaches it. Titles and
 * classes are escaped.
 *
 * @module
 */
import type { Mark } from "../api/gen/marks";
import { brands } from "./brands";
import { crescentDots, hostMarks, iconAlias, icons, type HostMarkDef } from "./gen";

const esc = (s: string) => s.replace(/[&<>"]/g, (c) => `&#${c.charCodeAt(0)};`);

/** iconKey is the icon a name draws, following aliases. */
export const iconKey = (name: string): string => iconAlias[name] ?? name;

/**
 * icon is a glyph in currentColor, hidden from screen readers (the control
 * it sits in carries the name): its band form, or with iso its isometric
 * drawing when it has one (navigation objects at 16 px and up).
 */
export function icon(name: string, cls = "", iso = false): string {
  const k = iconKey(name);
  const d = icons[k];
  if (!d) return "";
  const useIso = iso && d.iso !== undefined;
  const body = useIso ? d.iso : d.band;
  return (
    `<svg class="i${cls ? " " + esc(cls) : ""}" data-icon="${k}" data-style="${useIso ? "iso" : "band"}" ` +
    `viewBox="0 0 24 24" aria-hidden="true">${body}</svg>`
  );
}

function host(key: string): [string, HostMarkDef] {
  const h = hostMarks[key];
  if (h) return [key, h];
  return ["linux", hostMarks["linux"] as HostMarkDef];
}

const paths = (h: HostMarkDef) => h.d.map((d) => `<path d="${d}"/>`).join("");

/**
 * hostmark is a host's vendor mark cropped to its ink and sized optically
 * in em: a dense mark is drawn smaller than a thin one so they weigh the
 * same.
 */
export function hostmark(key: string): string {
  const [k, h] = host(key);
  const [x, y, w, hh, c] = h.ink;
  const v = Math.pow(0.55 / c, 0.35);
  const a = w / hh;
  const H = Math.sqrt(v / a);
  const W = a * H;
  const f = Math.min(1, Math.min(1.9 / W, 1.12 / H));
  const n = (v: number) => v.toFixed(3);
  return (
    `<svg class="om om-${k}" viewBox="${n(x - w * 0.02)} ${n(y - hh * 0.02)} ${n(w * 1.04)} ${n(hh * 1.04)}" ` +
    `width="${n(W * f)}em" height="${n(H * f)}em" fill="currentColor" role="img" aria-label="${esc(h.title)}">${paths(h)}</svg>`
  );
}

/** hostglyph is a host's mark in its own viewBox, for the sidebar's 13 px slot. */
export function hostglyph(key: string): string {
  const [k, h] = host(key);
  return `<svg class="sb-hm sb-hm-${k}" viewBox="${h.view}" fill="currentColor" role="img" aria-label="${esc(h.title)}">${paths(h)}</svg>`;
}

/** crescent is the mark: halftone dots and the solid disc. */
export function crescent(cls: string): string {
  return (
    `<svg class="cm ${esc(cls)}" viewBox="5 14.5 52.5 35" aria-hidden="true">` +
    `<path class="cm-d" d="${crescentDots}"/><circle class="cm-s" cx="40" cy="32" r="17"/></svg>`
  );
}

const trailSVG =
  '<svg viewBox="0 0 19 12" aria-hidden="true"><circle class="d d0" cx="2" cy="4.3" r=".8"/><circle class="d d0" cx="2" cy="7.7" r=".8"/>' +
  '<circle class="d d1" cx="5.6" cy="2.7" r="1"/><circle class="d d1" cx="5.6" cy="6" r="1.1"/><circle class="d d1" cx="5.6" cy="9.3" r="1"/>' +
  '<circle class="d d2" cx="9.3" cy="3.8" r="1.25"/><circle class="d d2" cx="9.3" cy="8.2" r="1.25"/><circle class="s" cx="15" cy="6" r="3.7"/></svg>';

/**
 * brandmark is the maker's mark slug names in a span of class cls, titled
 * title: its path filled with currentColor, or its PNG shown in greyscale.
 * Empty when there is no such mark.
 */
export function brandmark(slug: string | undefined, title: string, cls: string): string {
  const m = slug ? brands[slug] : undefined;
  if (!m) return "";
  const t = esc(title);
  if (m.png)
    return `<span class="${esc(cls)} raster" title="${t}"><img src="data:image/png;base64,${m.png}" alt=""></span>`;
  const rule = m.rule ? ` fill-rule="${esc(m.rule)}"` : "";
  return (
    `<span class="${esc(cls)}" title="${t}"><svg viewBox="${esc(m.view ?? "0 0 24 24")}" fill="currentColor" ` +
    `aria-hidden="true"><path${rule} d="${m.d ?? ""}"/></svg></span>`
  );
}

/** svcmark is a service's mark: its maker's, else its category's glyph; titled what it is. */
export function svcmark(m: Mark | undefined): string {
  if (!m) return "";
  return (
    brandmark(m.slug, m.title, "svcmark") ||
    `<span class="svcmark glyph" title="${esc(m.title)}">${icon(m.cat ?? "box")}</span>`
  );
}

/** agentmark is a coding agent's mark: its maker's, else displacer's agent glyph. */
export function agentmark(slug: string | undefined, name: string): string {
  return brandmark(slug, name, "agmark") || `<span class="agmark glyph" title="${esc(name)}">${icon("agent")}</span>`;
}

/** trail is the live indicator; anim moves it, for the one place a person watches live work. */
export function trail(anim = false): string {
  return `<span class="lv${anim ? " anim" : ""}" role="img" aria-label="live">${trailSVG}</span>`;
}
