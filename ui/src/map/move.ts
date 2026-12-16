/**
 * The move is the progress bar. The tile glides out along its trail (its
 * machine's port, the canvas, the other machine's port) and holds just short
 * of the target while the daemon works. It lands when the daemon's map has it
 * there. The trail lights the grid's dots behind its trailing edge: they
 * swell and brighten, most on the centre line and ragged towards the band's
 * edge. A failed move fades out where it was going, and the container's home
 * never changed.
 *
 * @module
 */
import { toast } from "../shell/toast.svelte";
import { place as placeOn } from "./actions";
import { draw } from "./canvas";
import { afterimage, put, svgEl } from "./dom";
import { drawSlots, place } from "./draw";
import { land } from "./flash";
import { movingTo } from "./format";
import { along, cxy, glide, hash, hexd, inPoly, px, W, type XY } from "./geom";
import { drawOn, layLine } from "./lines";
import { render } from "./focus";
import { slotKey, type Box, type Move, type Scene, type TrailDot } from "./scene.svelte";

/** copyOf is a lifeless copy of a tile (the dragged one, the traveller, the reservation). */
export function copyOf(S: Scene, c: Box, cls: string): HTMLElement {
  const el = c.el.cloneNode(true) as HTMLElement;
  el.classList.remove("sel", "drag", "spring", "moving");
  el.classList.add("copy", ...cls.split(" "));
  for (const a of ["data-id", "role", "tabindex", "aria-label", "title"]) el.removeAttribute(a);
  el.setAttribute("aria-hidden", "true");
  el.style.opacity = "";
  el.style.transform = "";
  S.els.tiles.appendChild(el);
  return el;
}

/** putAt puts a tile's element on a machine's slot i. */
export function putAt(S: Scene, el: HTMLElement, host: string, i: number): void {
  const [x, y] = S.slotXY(host, i);
  put(el, x, y, S.BX, S.BY);
  el.style.transform = "";
}

/** glidePath runs from the tile through its port, the trail's canvas cells and the far port to the target, or to the far machine's middle. */
function glidePath(S: Scene, c: Box, to: string, toSlot: number | undefined): Move["g"] {
  const P: XY[] = [S.slotXY(c.host, c.slot)];
  const tr = S.D!.trails?.[c.host + ">" + to];
  const via = !!tr && c.host !== to;
  if (tr && via) P.push(px(tr.ports[0]!.at), ...(tr.cells ?? []).map((a) => cxy(a.q, a.r)), px(tr.ports[1]!.at));
  P.push(toSlot !== undefined ? S.slotXY(to, toSlot) : (S.H[to]?.centre ?? P[P.length - 1]!));
  return { ...glide(P), cells: via ? (tr.cells ?? []) : [] };
}

/**
 * makeTrail makes the dots a move's trail lights: canvas cells near the
 * trail, outside every territory, thinning raggedly towards the band's edge.
 * Each dot's distance from the centre line runs from 0 on it to 1 at the
 * band's edge.
 */
function makeTrail(S: Scene, g: Move["g"]): TrailDot[] {
  const tg = S.els.trail;
  tg.replaceChildren();
  if (!g.cells.length) return [];
  const proj = (x: number, y: number): [number, number] => {
    let b = 1e9;
    let t = 0;
    for (let i = 0; i + 1 < g.P.length; i++) {
      const [ax, ay] = g.P[i]!;
      const [bx, by] = g.P[i + 1]!;
      const dx = bx - ax;
      const dy = by - ay;
      const L2 = dx * dx + dy * dy || 1;
      const u = Math.max(0, Math.min(1, ((x - ax) * dx + (y - ay) * dy) / L2));
      const d = Math.hypot(x - ax - u * dx, y - ay - u * dy);
      if (d < b - 1e-6) {
        b = d;
        t = g.S[i]! + u * Math.sqrt(L2);
      }
    }
    return [b / (2.3 * W), t];
  };
  const cover = new Set<string>();
  for (const a of g.cells)
    for (let dq = -3; dq <= 3; dq++)
      for (let dr = -3; dr <= 3; dr++) if (Math.abs(dq + dr) <= 3) cover.add(a.q + dq + "," + (a.r + dr));
  const polys = Object.values(S.H).map((h) => h.poly);
  const dots: TrailDot[] = [];
  for (const k of cover) {
    const [q = 0, r = 0] = k.split(",").map(Number);
    const [x, y] = cxy(q, r);
    if (polys.some((p) => inPoly(p, x, y))) continue;
    const [dn0, tc] = proj(x, y);
    if (dn0 > 1.2 || (dn0 > 0.75 && hash(q, r, 6) < (dn0 - 0.75) * 1.6)) continue;
    const dn = Math.min(dn0, 1);
    const ne = hash(q, r, 7);
    const n2 = hash(q, r, 8);
    const peak = Math.min(1, Math.pow(Math.max(0, 1 - dn * dn), 1.2) * (0.3 + 0.95 * ne) * (dn < 0.2 ? 1.15 : 1));
    if (peak < 0.01) continue;
    dots.push({
      el: svgEl(tg, "circle", { cx: x.toFixed(2), cy: y.toFixed(2), r: 1, class: dn < 0.2 ? "c" : "" }),
      tc,
      se: tc + S.HR + n2 * 0.35 * W,
      sl: tc + S.HR + (1.6 + 1.5 * (1 - dn)) * W,
      n2,
      peak,
      tau: 0.6 + 1.3 * (1 - dn) + 0.5 * n2,
      te: null,
      tl: null,
      v: -1,
    });
  }
  return dots;
}

/**
 * MoveOpts change how a move runs. `dry` asks nothing of the daemon and lands
 * after dryMs, for checks and screenshots. `external` follows a move the
 * daemon is making already.
 */
export interface MoveOpts {
  dry?: boolean;
  dryMs?: number;
  external?: boolean;
  /** keepAside: the target's own data in the volumes is kept under a dated name and the move goes ahead. */
  keepAside?: boolean;
}

/** machineName is how the map names machine h: "This Mac", or its name. */
function machineName(S: Scene, h: string): string {
  return S.H[h]?.name || h;
}

/**
 * startMove moves container id to machine to. Given toSlot, it goes into that
 * slot, with `held` (the dragged copy) holding it. It answers false when a
 * move is under way already or there's nothing to move.
 */
export function startMove(
  S: Scene,
  id: string,
  to: string,
  toSlot?: number,
  held: HTMLElement | null = null,
  o: MoveOpts = {},
): boolean {
  const c = S.C[id];
  if (S.move || !c || (to === c.host && !o.external)) return false;
  if (toSlot === undefined && S.H[to]) toSlot = S.nextSlot(to);
  const g = glidePath(S, c, to, toSlot);
  delete S.recent[id];
  if (toSlot !== undefined) S.reserved.add(slotKey(to, toSlot));
  let ghost = held;
  if (!ghost && toSlot !== undefined) {
    ghost = copyOf(S, c, "resv");
    putAt(S, ghost, to, toSlot);
  }
  c.el.classList.add("leaving");
  const trav = copyOf(S, c, "moving");
  if (S.rm) trav.style.visibility = "hidden";
  const mv: Move = {
    id, to, toSlot, g, t0: S.clock, s: 0, step: "move", ok: o.external ? true : null, landed: null, dry: !!o.dry,
    hold: Math.max(g.L * 0.5, g.L - Math.max(S.HR * 1.6, Math.min(4 * W, g.L * 0.12))), ghost, trav,
  }; // prettier-ignore
  S.move = mv;
  S.els.targets.replaceChildren();
  if (toSlot !== undefined) {
    const [x, y] = S.slotXY(to, toSlot);
    svgEl(S.els.targets, "path", { d: hexd(x, y, S.HR), class: "res" });
  }
  S.trail = S.rm ? [] : makeTrail(S, g);
  drawSlots(S);
  render(S);
  if (o.dry) setTimeout(() => S.move === mv && (mv.ok = true), o.dryMs ?? 3000);
  else if (!o.external)
    void placeOn(c.instance, c.service, to, "moved", !!o.keepAside).then((r) => {
      if (S.move !== mv) return;
      if (r.ok) {
        if (mv.ok === null) mv.ok = true;
        toast("ok", r.text, r.notes);
      } else {
        mv.ok = false;
        mv.why = r.text;
        // the target has data of its own: offer to move anyway, keeping it aside
        const again = {
          label: `Move anyway, keep ${machineName(S, to)}'s copy`,
          run: () => startMove(S, id, to, undefined, null, { keepAside: true }),
        };
        toast("bad", r.text, [], r.taken ? again : undefined);
      }
    });
  return true;
}

/** saw is a map from the daemon during a move: does it have the container there yet? */
export function saw(mv: Move, d: NonNullable<Scene["D"]>): void {
  const lc = d.layout.containers?.find((x) => x.id === mv.id);
  if (lc && lc.host === mv.to && !movingTo(d.containers?.[mv.id]?.busy)) {
    mv.landed = d;
    if (mv.ok === null) mv.ok = true;
  }
}

/**
 * endMove ends the move, landed or not. When it landed with the daemon's new
 * map, drawing that map lights the landing. A dry move has no new map, so the
 * container is re-laid here from the roads.
 */
function endMove(S: Scene, landed: boolean): void {
  const mv = S.move!;
  const c = S.C[mv.id]!;
  S.move = null;
  if (mv.toSlot !== undefined) S.reserved.delete(slotKey(mv.to, mv.toSlot));
  mv.trav.remove();
  const gh = mv.ghost;
  if (gh) {
    if (landed) gh.remove();
    else {
      gh.classList.add("gone");
      setTimeout(() => gh.remove(), 200);
    }
  }
  c.el.classList.remove("leaving");
  c.el.style.opacity = "";
  S.els.targets.replaceChildren();
  for (const e of S.trail) if (e.tl === null) e.tl = S.clock + (e.n2 - 0.5) * 0.35 + (landed ? 0.3 : 0);
  S.recent[mv.id] = landed
    ? { word: "serve", until: S.clock + 2.5 }
    : { word: "fail", until: Infinity, why: mv.why, to: mv.to };
  const data = mv.landed ?? S.pending;
  const before = new Map(S.lines.map((l) => [l.key, l.d]));
  if (landed && data) {
    S.pending = null;
    draw(S, data);
    drawOn(S, mv.id, before);
  } else if (landed && mv.toSlot !== undefined) {
    if (!S.rm) {
      const old = copyOf(S, c, "fade");
      void old.offsetWidth;
      old.style.opacity = "0";
      setTimeout(() => old.remove(), 320);
    }
    S.occ.delete(slotKey(c.host, c.slot));
    c.host = mv.to;
    c.slot = mv.toSlot;
    c.ax = S.H[mv.to]!.slots.find((s) => s.index === mv.toSlot)!.ax;
    c.moved = true;
    S.occ.set(slotKey(c.host, c.slot), c.id);
    place(S, c);
    for (const ln of S.lines) layLine(S, ln);
    drawOn(S, mv.id, before);
    land(S, c.id);
  } else if (S.pending) {
    const d = S.pending;
    S.pending = null;
    draw(S, d);
  }
  drawSlots(S);
  render(S);
}

/**
 * tick advances the move by dt seconds. Until the daemon says it's done, the
 * traveller eases towards the hold point. Then it runs the last stretch.
 */
export function tick(S: Scene, dt: number): void {
  const mv = S.move!;
  const c = S.C[mv.id];
  if (!c) {
    S.move = null;
    return;
  }
  const t = S.clock - mv.t0;
  if (mv.ok === false) {
    mv.step = "fail";
    mv.failAt ??= S.clock;
    const u = (S.clock - mv.failAt) / 0.6;
    if (u >= 1) return endMove(S, false);
    mv.trav.style.opacity = (1 - u).toFixed(3);
    if (mv.ghost) mv.ghost.style.opacity = (0.3 * (1 - u)).toFixed(3);
    for (const e of S.trail) if (e.tl === null) e.tl = S.clock + (e.n2 - 0.5) * 0.35;
    return;
  }
  const done = mv.ok === true && (!!mv.landed || mv.dry || t > 12 || !!S.pending);
  const step = done ? "serve" : t < 1.2 ? "move" : "hold";
  if (step !== mv.step) {
    mv.step = step;
    render(S);
  }
  if (S.rm) {
    if (done) {
      mv.xf ??= S.clock;
      const u = (S.clock - mv.xf) / 0.7;
      if (u >= 1) return endMove(S, true);
      c.el.style.opacity = (1 - u).toFixed(3);
      if (mv.ghost) mv.ghost.style.opacity = (0.3 + 0.7 * u).toFixed(3);
    }
    return;
  }
  const target = done ? mv.g.L : mv.hold * (1 - Math.exp(-t / 2.2));
  mv.s = Math.max(mv.s, mv.s + (target - mv.s) * (1 - Math.exp(-dt / (done ? 0.2 : 0.25))));
  if (done && mv.s > mv.g.L - 0.5) return endMove(S, true);
  const p = along(mv.g, mv.s);
  const p0 = mv.g.P[0]!;
  mv.trav.style.transform = `translate(${(p[0] - p0[0]).toFixed(2)}px,${(p[1] - p0[1]).toFixed(2)}px)`;
  trailGhosts(S, mv, p);
  for (const e of S.trail) {
    if (e.te === null && mv.s >= e.se) e.te = S.clock;
    if (e.tl === null && mv.s >= e.sl && !(mv.step === "hold" && mv.s < e.sl + W)) e.tl = S.clock + (e.n2 - 0.5) * 0.35;
  }
}

/**
 * trailGhosts pulls the traveller's afterimage back along its way, further the
 * faster it goes, and leaves one behind every 1.2 tile radii it travels. Each
 * one fades out on its own (.aig in map.css) and is removed after.
 */
function trailGhosts(S: Scene, mv: Move, p: XY): void {
  const q = along(mv.g, Math.max(0, mv.s - S.HR * 0.5));
  const dx = p[0] - q[0];
  const dy = p[1] - q[1];
  const L = Math.hypot(dx, dy) || 1;
  const pull = Math.min(1, L / (S.HR * 0.5)) * S.HR * 0.25;
  mv.trav.style.setProperty("--aix", ((-dx / L) * pull).toFixed(2) + "px");
  mv.trav.style.setProperty("--aiy", ((-dy / L) * pull).toFixed(2) + "px");
  mv.aiAt ??= 0;
  if (mv.s - mv.aiAt < S.HR * 1.2) return;
  mv.aiAt = mv.s;
  const gh = svgEl(S.els.trail, "path", {
    d: afterimage(S.HR, S.LIFT),
    class: "aig",
    transform: `translate(${(p[0] + (-dx / L) * pull).toFixed(2)} ${(p[1] + (-dy / L) * pull).toFixed(2)})`,
  });
  setTimeout(() => gh.remove(), 1200);
}

/** drawTrail sets each trail dot's brightness for the frame. A lit dot swells from the grid's dot as it brightens, as the glow's do. */
export function drawTrail(S: Scene): void {
  const holding = S.move?.step === "hold";
  for (const e of S.trail) {
    let v = 0;
    if (e.te !== null) {
      if (e.tl === null || S.clock < e.tl)
        v = e.peak * (holding && e.tl === null ? 0.7 + 0.3 * Math.sin(2 * Math.PI * (S.clock * 0.5 + e.n2)) : 1);
      else v = e.peak * Math.exp(-(S.clock - e.tl) / e.tau);
    }
    v = v < 0.01 ? 0 : Math.round(v * 1000) / 1000;
    if (v === e.v) continue;
    e.v = v;
    e.el.style.opacity = String(v);
    e.el.setAttribute("r", (1 + v * 1.4).toFixed(2));
  }
  if (!S.move && S.trail.length && S.trail.every((e) => e.v === 0 && e.tl !== null && S.clock - e.tl > 4)) {
    S.trail = [];
    S.els.trail.replaceChildren();
  }
}

/** externalMoves follows a container the daemon is moving already (the CLI, an agent, another window). */
export function externalMoves(S: Scene): void {
  if (S.move) return;
  for (const c of Object.values(S.C)) {
    const to = movingTo(c.busy);
    if (to && S.H[to] && to !== c.host) {
      startMove(S, c.id, to, undefined, null, { external: true });
      return;
    }
  }
}
