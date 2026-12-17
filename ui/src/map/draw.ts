/**
 * Drawing the Map's parts from one MapView: the ground (the field's dots, the
 * territories and their edges), the containers as prisms, machine labels, the
 * hub, the bands between machines, empty slots while dragging, and the invite
 * where a second machine would stand.
 *
 * @module
 */
import { hostglyph, icon, svcmark } from "../icons/icons";
import { ALERT, prism, put, svgEl } from "./dom";
import { fieldOf } from "./field";
import { downFor } from "./format";
import { W, RR, dpath, esc, hexd, legs, polyd, px, type XY } from "./geom";
import { wireBand, wireLabel, wireTile } from "./pointer";
import { fitGround } from "./view";
import { slotKey, type Box, type Scene } from "./scene.svelte";

/** lattice puts a pattern of the map's dot lattice in defs as id, its dots of radius rad. */
function lattice(defs: SVGElement, id: string, rad: number, cls: string): void {
  const pat = svgEl(defs, "pattern", { id, patternUnits: "userSpaceOnUse", width: W, height: (3 * RR).toFixed(4) });
  let s = "";
  for (const [q, r] of [
    [0, 0],
    [1, 0],
    [0, 1],
    [-1, 1],
    [0, 2],
    [1, 2],
    [-1, 2],
  ] as const) {
    const x = W * (q + r / 2);
    const y = 1.5 * RR * r;
    s += `M${(x - rad).toFixed(3)} ${y.toFixed(3)}a${rad} ${rad} 0 1 0 ${2 * rad} 0a${rad} ${rad} 0 1 0 ${-2 * rad} 0`;
  }
  svgEl(pat, "path", { d: s, class: cls });
}

/** drawGround draws the field's dots, the territories, the inner grid, their edges, a down machine's red edge. */
export function drawGround(S: Scene): void {
  const d = S.D!;
  const e = S.els;
  const hosts = Object.values(S.H);
  const terr = hosts.map((h) => polyd(h.poly)).join("");
  const pts: XY[] = hosts.flatMap((h) => h.poly);
  for (const b of d.layout.bands ?? []) for (const p of b.path ?? []) pts.push(px(p));
  if (d.layout.hub) {
    const [x, y] = px(d.layout.hub.centre);
    pts.push([x - S.HUBR, y - S.HUBR], [x + S.HUBR, y + S.HUBR]);
  }
  for (const p of S.ghostPoly ?? []) pts.push(p);
  if (!pts.length) pts.push([0, 0]);
  const top = Math.min(...hosts.map((h) => h.label[1] - 52));
  const key = JSON.stringify([pts.map((p) => p.map((v) => Math.round(v))), Math.round(top)]);
  if (key !== S.fieldKey) {
    S.field = fieldOf(
      pts,
      hosts.map((h) => h.poly),
      top,
    );
    S.fieldKey = key;
  }
  const [bx, by, bw, bh] = S.field!.box;
  e.defs.replaceChildren();
  lattice(e.defs, "gpat-out", 1, "grid");
  lattice(e.defs, "gpat-in", 1.6, "grid-in");
  S.terr = terr;
  fitGround(S);
  const clip = svgEl(e.defs, "clipPath", { id: "tclip" });
  svgEl(clip, "path", { d: terr });
  for (const [a, v] of [
    ["x", bx],
    ["y", by],
    ["width", bw],
    ["height", bh],
  ] as const)
    e.gridIn.setAttribute(a, v.toFixed(1));
  e.terr.setAttribute("d", terr);
  e.terrEdge.setAttribute("d", terr);
  e.terrDown.setAttribute(
    "d",
    hosts
      .filter((h) => h.down)
      .map((h) => polyd(h.poly))
      .join(""),
  );
  const tie = d.layout.hub?.tie;
  e.tie.setAttribute("d", tie && tie.length > 1 ? dpath(tie.map(px), 0) : "");
}

/** drawTiles draws every container as a prism in its slot. */
export function drawTiles(S: Scene): void {
  S.els.tiles.replaceChildren();
  for (const c of Object.values(S.C)) {
    const el = c.el;
    el.className = "hx";
    el.dataset.id = c.id;
    el.tabIndex = 0;
    el.setAttribute("role", "button");
    el.setAttribute("aria-label", `${c.service}${c.port ? " " + c.port : ""}, ${S.hostName(c.host)}`);
    el.innerHTML =
      prism(S.HR, S.LIFT, 24, "top", true) +
      (c.ok ? "" : `<span class="x">${ALERT}</span>`) +
      `<div class="in">${svcmark(c.mark)}<b>${esc(c.service)}</b>${c.port ? `<s>${esc(c.port)}</s>` : ""}</div>`;
    place(S, c);
    S.els.tiles.appendChild(el);
    wireTile(S, c);
  }
  measureNames(S);
}

/** place puts a container's tile on its slot. */
export function place(S: Scene, c: Box): void {
  const [x, y] = S.slotXY(c.host, c.slot);
  put(c.el, x, y, S.BX, S.BY);
  c.el.style.transform = "";
}

/**
 * measureNames notes each name's width per px of font, so the stylesheet can
 * size it to fit the tile's face (`.hx b` in map.css). Past the least legible
 * size it ends in an ellipsis, and the hover tag says it whole.
 */
export function measureNames(S: Scene): void {
  for (const c of Object.values(S.C)) {
    const b = c.el.querySelector<HTMLElement>(".in b");
    if (!b) continue;
    b.style.fontSize = "10px";
    b.style.maxWidth = "none";
    const w = b.getBoundingClientRect().width / (S.view.s || 1);
    b.style.fontSize = "";
    b.style.maxWidth = "";
    if (w) c.el.style.setProperty("--nw", ((w / 10) * 1.04).toFixed(4));
  }
}

/**
 * drawLabels draws each machine's mark (its cloud's, else its glyph), name and kind above its territory. A down
 * one says since when.
 */
export function drawLabels(S: Scene): void {
  S.els.labels.replaceChildren();
  for (const h of Object.values(S.H)) {
    const t = document.createElement("div");
    t.className = "tl" + (h.down ? " down" : "");
    t.dataset.t = h.id;
    const since = downFor(h.since);
    t.innerHTML =
      `${h.mark && !h.local ? hostglyph(h.mark) : icon(h.icon)}<b>${esc(h.name)}</b><span class="kind">${esc(h.kind)}</span>` +
      (h.down ? `<span class="unr">${ALERT}unreachable${since ? " · " + esc(since) : ""}</span>` : "");
    t.style.left = h.label[0].toFixed(1) + "px";
    t.style.top = (h.label[1] - 30).toFixed(1) + "px";
    wireLabel(S, t, h.id);
    S.els.labels.appendChild(t);
  }
}

/** drawHub draws the team's hub as a raised hexagon among its relayed peers. */
export function drawHub(S: Scene): void {
  const d = S.D!;
  const el = S.els.hub;
  const hs = d.layout.hub;
  el.hidden = !hs || !d.hub;
  S.els.root.classList.toggle("hubdown", !!(d.hub && !d.hub.up));
  if (!hs || !d.hub) return;
  const [x, y] = px(hs.centre);
  el.querySelector(".hb")?.remove();
  el.insertAdjacentHTML("afterbegin", prism(S.HUBR, S.HUBH, 0, "htop"));
  put(el, x, y, S.HUBR + 2, (S.HUBR * Math.sqrt(3)) / 2 + 2 + S.HUBH);
  const port = (d.hub.addr ?? "").split(":").pop();
  el.querySelector("b")!.textContent = "hub";
  el.querySelector("s")!.textContent = port ? ":" + port : "";
  el.setAttribute("aria-label", "hub " + (d.hub.name ?? ""));
}

const KW: Record<string, string> = { direct: "direct", p2p: "p2p", relayed: "relayed" };

/**
 * drawBands draws a band for each pair of linked machines: a road of dots at
 * rest, spaced by its kind in the CSS (tight for direct, wider for p2p,
 * sparse for relayed), and a conduit edged in dots with the routes in their
 * lanes when open. A broken band's break marker sits on the down end's half.
 */
export function drawBands(S: Scene): void {
  const d = S.D!;
  const e = S.els;
  e.bands.replaceChildren();
  e.mlinks.replaceChildren(e.sampler);
  for (const x of e.world.querySelectorAll(".lkchip, .lkbrk")) x.remove();
  S.bands = (d.layout.bands ?? []).map((b) => {
    const pts = b.path.map(px);
    const dd = dpath(pts, 2);
    const relay = b.kind === "relayed";
    const g = svgEl(e.bands, "g", { class: "band" + (relay ? " relay" : "") + " k-" + b.kind });
    for (const leg of legs(pts, b.viaHub && d.layout.hub ? px(d.layout.hub.centre) : null)) {
      const ld = dpath(leg, 2);
      svgEl(g, "path", { d: ld, class: "lk" });
      svgEl(g, "path", { d: ld, class: "bf" });
    }
    const broken = S.hostDown(b.a) || S.hostDown(b.b) || (relay && !!d.hub && !d.hub.up);
    g.classList.toggle("broken", broken);
    const lat = b.latencyMs ?? 0;
    const chip = document.createElement("div");
    chip.className = "lkchip";
    chip.hidden = true;
    const full = (KW[b.kind] ?? b.kind) + (lat ? ` · ${Math.round(lat)} ms` : "");
    chip.textContent = full;
    const [cx, cy] = px(b.chip);
    chip.style.left = cx.toFixed(1) + "px";
    chip.style.top = cy.toFixed(1) + "px";
    e.world.appendChild(chip);
    const brk = document.createElement("div");
    brk.className = "lkbrk";
    brk.innerHTML = ALERT;
    brk.hidden = !broken;
    e.world.appendChild(brk);
    if (broken) {
      e.sampler.setAttribute("d", dd);
      const L = e.sampler.getTotalLength();
      const p = e.sampler.getPointAtLength(S.hostDown(b.a) ? L * 0.3 : L * 0.7);
      brk.style.left = p.x.toFixed(1) + "px";
      brk.style.top = p.y.toFixed(1) + "px";
    }
    const box = b.chipBox ?? [
      [0, 0],
      [0, 0],
    ];
    const [b0, b1] = [px(box[0] ?? [0, 0]), px(box[1] ?? [0, 0])];
    const lk = {
      id: b.id,
      a: b.a,
      b: b.b,
      kind: b.kind,
      lat,
      pts,
      d: dd,
      g,
      hit: svgEl(e.mlinks, "path", { d: dd, class: "hit" }),
      chip,
      brk,
      broken,
      full,
      chipBox: [b1[0] - b0[0], b1[1] - b0[1]] as XY,
      trouble: lat >= 80,
      short: lat ? `${Math.round(lat)} ms` : null,
    };
    wireBand(S, lk);
    return lk;
  });
}

/**
 * drawSlots draws the empty slots on a dragged container's own machine.
 * Elsewhere, the drop targets say where it can land. At rest a territory
 * shows what runs on it and nothing else.
 */
export function drawSlots(S: Scene): void {
  let d = "";
  const drag = S.drag;
  if (drag?.on) {
    const h = S.H[drag.c.host];
    for (const s of h?.slots ?? [])
      if (!S.occ.has(slotKey(h!.id, s.index)) && !S.reserved.has(slotKey(h!.id, s.index))) d += hexd(s.x, s.y, S.HR);
  }
  S.els.slots.setAttribute("d", d);
}

/** drawInvite draws, on a map of this Mac alone, a machine's outline where a second would stand. */
export function drawInvite(S: Scene): void {
  const d = S.D!;
  S.ghostPoly = null;
  S.els.invEdge.setAttribute("d", "");
  S.els.invite.hidden = !d.alone;
  const h0 = d.layout.hosts?.[0];
  if (!d.alone || !h0) return;
  const rad = 1.75 / Math.cos(Math.PI / 6);
  const a = Math.PI / 6;
  const dist = h0.inradius + 1.75 + 1.07;
  const gc = [h0.centre[0]! + dist * Math.cos(a), h0.centre[1]! + dist * Math.sin(a)];
  S.ghostPoly = [0, 1, 2, 3, 4, 5].map((k) =>
    px([gc[0]! + rad * Math.cos((k * Math.PI) / 3), gc[1]! + rad * Math.sin((k * Math.PI) / 3)]),
  );
  S.els.invEdge.setAttribute("d", polyd(S.ghostPoly));
  const [x, y] = px(gc);
  S.els.invite.style.left = x.toFixed(1) + "px";
  S.els.invite.style.top = y.toFixed(1) + "px";
}
