/**
 * The shown worktree's routes, drawn in its colour and quiet until something
 * is in focus. A route between machines runs on its band's centre line while
 * the band is at rest, and in its lane while it's open. A pulse brightens a
 * run of each line. On a landing, the moved container's routes draw on.
 *
 * @module
 */
import { dpath, px, W, type XY } from "./geom";
import { svgEl } from "./dom";
import { pick } from "./focus";
import type { Line, Scene } from "./scene.svelte";

/** sample is n+1 points evenly along path data d. */
export function sample(S: Scene, d: string, n = 120): XY[] {
  const sp = S.els.sampler;
  sp.setAttribute("d", d);
  const L = sp.getTotalLength();
  return Array.from({ length: n + 1 }, (_, i) => {
    const p = sp.getPointAtLength((L * i) / n);
    return [p.x, p.y];
  });
}

/** drawLines takes the shown worktree's routes from the layout and draws a line for each. */
export function drawLines(S: Scene): void {
  const e = S.els;
  e.lines.replaceChildren();
  S.routes = {};
  for (const r of S.D!.layout.routes ?? [])
    if (!r.unrouted)
      S.routes[r.from + ">" + r.to] = {
        pts: r.path.map(px),
        rest: r.rest ? r.rest.map(px) : null,
        band: r.band,
        local: r.local,
      };
  const wt = S.wtOf(S.sel);
  e.root.style.setProperty("--c", `var(--${wt ? wt.hue : "wt-main"})`);
  const gl = svgEl(e.lines, "g");
  const gp = svgEl(e.lines, "g");
  S.lines = (S.D!.lines?.[S.sel] ?? []).map(([a = "", b = ""], j) => {
    const ln: Line = {
      a,
      b,
      j,
      key: a + ">" + b,
      el: svgEl(gl, "path", { class: "ln" }),
      tail: svgEl(gp, "path", { class: "pl tail" }),
      head: svgEl(gp, "path", { class: "pl" }),
      hit: svgEl(gp, "path", { class: "hit" }),
      L: 0,
      d: "",
      kind: "local",
      broken: false,
      dark: false,
      pts: null,
      restPts: null,
      pair: "",
      dLane: null,
      dRest: null,
      hot: false,
      morph: false,
    };
    ln.hit.addEventListener("click", (ev) => {
      ev.stopPropagation();
      pick(S, "ln:" + ln.key);
    });
    layLine(S, ln);
    return ln;
  });
}

/** setD gives a line new path data and measures it, unless it's unchanged. */
export function setD(ln: Line, d: string): void {
  if (ln.d === d) return;
  ln.d = d;
  for (const e of [ln.el, ln.tail, ln.head, ln.hit]) e.setAttribute("d", d);
  ln.L = d ? ln.el.getTotalLength() : 0;
}

/** layLine is a line's geometry: the layout's while both ends stand where it put them, else re-laid from the roads. */
export function layLine(S: Scene, ln: Line): void {
  const A = S.C[ln.a];
  const B = S.C[ln.b];
  let r = S.routes[ln.key] ?? null;
  if (A && B && (A.moved || B.moved) && S.road) {
    const x = S.road(ln.a, ln.b);
    r = x && !x.unrouted && x.path ? { pts: x.path, rest: x.rest ?? null, band: x.band, local: x.local } : null;
  }
  ln.kind = !A || !B || A.host === B.host ? "local" : (S.bandBetween(A.host, B.host)?.kind ?? "none");
  ln.el.classList.toggle("relay", ln.kind === "relayed");
  ln.broken = !!A && !!B && S.hostDown(A.host) !== S.hostDown(B.host);
  ln.dark = !!A && !!B && S.hostDown(A.host) && S.hostDown(B.host);
  ln.el.classList.toggle("broken", ln.broken);
  ln.el.classList.toggle("dark", ln.dark);
  if (!r) {
    setD(ln, "");
    ln.pts = ln.restPts = null;
    ln.dLane = ln.dRest = null;
    return;
  }
  ln.pts = r.pts;
  ln.restPts = r.rest;
  ln.pair = A && B ? [A.host, B.host].sort().join("|") : "";
  ln.dLane = dpath(r.pts);
  ln.dRest = r.rest ? dpath(r.rest) : null;
  setD(ln, ln.dRest && !S.openPairs.has(ln.pair) ? ln.dRest : ln.dLane);
}

/** pulse brightens a run of a line: often while it is hot, now and then at rest. */
export function pulse(S: Scene, ln: Line, t: number): void {
  const hot = ln.hot;
  const rest = S.els.root.classList.contains("focusing") ? 0.16 : 0.36;
  const period = hot ? 5 + (ln.j % 3) * 0.9 : 9 + (ln.j % 4) * 1.1;
  const local = (((t + ln.j * (hot ? 1.37 : 2.618)) % period) + period) % period;
  const head = local * (hot ? 13 : 9) * W * (ln.kind === "relayed" ? 0.6 : 1);
  const L = ln.L;
  const off =
    S.rm ||
    ln.morph ||
    ln.broken ||
    ln.dark ||
    !L ||
    (ln.kind === "relayed" && S.els.root.classList.contains("hubdown"));
  for (const [e, len, o] of [
    [ln.head, 12, 0.95],
    [ln.tail, 44, 0.5],
  ] as const) {
    if (off || head > L + len) {
      e.style.opacity = "0";
      continue;
    }
    e.style.strokeDasharray = `${len} ${L + 200}`;
    e.style.strokeDashoffset = (len - head).toFixed(1);
    e.style.opacity = hot ? String(o) : (o * rest).toFixed(3);
  }
}

/** drawOn has the moved container's routes draw on from their far end (400 ms); reduced motion cross-fades. */
export function drawOn(S: Scene, id: string, before: Map<string, string>): void {
  for (const ln of S.lines) {
    if (ln.a !== id && ln.b !== id) continue;
    if (!ln.d || before.get(ln.key) === ln.d) continue;
    ln.morph = true;
    S.swaps.push({ ln, t0: S.clock, pts: sample(S, ln.d, 160), rev: ln.a === id, full: ln.d });
  }
}

/** tickSwaps advances each drawing-on route by a frame and drops the ones that are done. */
export function tickSwaps(S: Scene): void {
  S.swaps = S.swaps.filter((it) => {
    const u = Math.min(1, (S.clock - it.t0) / 0.4);
    const e = 1 - Math.pow(1 - u, 3);
    if (S.rm) it.ln.el.style.opacity = u.toFixed(3);
    else if (u < 1) {
      const n = it.pts.length - 1;
      const k = Math.max(1, Math.round(e * n));
      const pts = it.rev ? it.pts.slice(n - k) : it.pts.slice(0, k + 1);
      it.ln.el.setAttribute("d", "M" + pts.map(([x, y]) => x.toFixed(1) + " " + y.toFixed(1)).join("L"));
    }
    if (u < 1) return true;
    it.ln.el.setAttribute("d", it.full);
    it.ln.el.style.opacity = "";
    it.ln.morph = false;
    return false;
  });
}
