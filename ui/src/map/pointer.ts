/**
 * The pointer and the keyboard on the Map's canvas. A click selects. A drag
 * moves a container: you drag a lifted copy while the original keeps
 * serving. Hover focuses, the glow follows the pointer, arrows walk between
 * containers, and the canvas pans and zooms.
 *
 * @module
 */
import { drawSlots } from "./draw";
import { glow } from "./field";
import { applyFocus, pick } from "./focus";
import { esc, hexd, type XY } from "./geom";
import { svgEl } from "./dom";
import { copyOf, putAt, startMove } from "./move";
import type { Band, Box, Scene } from "./scene.svelte";
import { applyView, fitView, stopAnim, zoomAt, zoomBy } from "./view";

const screen = (S: Scene, e: MouseEvent): XY => {
  const r = S.els.canvas.getBoundingClientRect();
  return [e.clientX - r.left, e.clientY - r.top];
};
const local = (S: Scene, e: MouseEvent): XY => {
  const [x, y] = screen(S, e);
  return [(x - S.view.tx) / S.view.s, (y - S.view.ty) / S.view.s];
};

const clipped = (c: Box | undefined): boolean =>
  !!c &&
  [...c.el.querySelectorAll<HTMLElement>(".in b, .in s")].some(
    (e) => e.offsetWidth && e.scrollWidth > e.clientWidth + 1,
  );

/** tagFor says a container's name whole above it, where its tile can't (zoomed out, or clipped). */
export function tagFor(S: Scene, id: string | null): void {
  const c = id ? S.C[id] : undefined;
  const z = S.els.ztag;
  if (!c || (S.view.s >= 0.8 && !clipped(c)) || S.drag) {
    z.hidden = true;
    return;
  }
  const [x, y] = S.slotXY(c.host, c.slot);
  z.innerHTML = `<b>${esc(c.service)}</b>${c.port ? `<s>${esc(c.port)}</s>` : ""}`;
  z.style.left = x.toFixed(1) + "px";
  z.style.top = (y - S.BY - 10).toFixed(1) + "px";
  z.hidden = false;
}

const ARROWS: Record<string, XY> = { ArrowRight: [1, 0], ArrowLeft: [-1, 0], ArrowDown: [0, 1], ArrowUp: [0, -1] };

/** wireTile wires a container's tile: drag, pick, hover and arrow keys to the nearest container that way. */
export function wireTile(S: Scene, c: Box): void {
  const el = c.el;
  el.addEventListener("pointerdown", (e) => {
    if (e.button !== 0) return;
    S.drag = { c, p0: local(S, e), on: false, near: null };
    try {
      el.setPointerCapture(e.pointerId);
    } catch {
      /* a synthetic pointer can't be captured */
    }
  });
  el.addEventListener("keydown", (e) => {
    if (e.key === "Enter" || e.key === " ") {
      e.preventDefault();
      pick(S, c.id);
      return;
    }
    if (e.key === "Escape") return pick(S, null);
    const dir = ARROWS[e.key];
    if (!dir) return;
    e.preventDefault();
    const [x0, y0] = S.slotXY(c.host, c.slot);
    let best: Box | null = null;
    let bd = 1e9;
    for (const o of Object.values(S.C)) {
      if (o === c) continue;
      const [x, y] = S.slotXY(o.host, o.slot);
      const ahead = (x - x0) * dir[0] + (y - y0) * dir[1];
      const across = Math.abs((x - x0) * dir[1] - (y - y0) * dir[0]);
      if (ahead <= 1) continue;
      if (ahead + across * 2 < bd) {
        bd = ahead + across * 2;
        best = o;
      }
    }
    best?.el.focus();
  });
  el.addEventListener("pointerenter", () => {
    S.hoverId = c.id;
    applyFocus(S);
    tagFor(S, c.id);
  });
  el.addEventListener("pointerleave", () => {
    if (S.hoverId === c.id) S.hoverId = null;
    applyFocus(S);
    tagFor(S, S.hoverId);
  });
  el.addEventListener("focus", () => applyFocus(S));
  el.addEventListener("blur", () => setTimeout(() => applyFocus(S), 0));
}

/** wireLabel has a machine's label focus its machine on hover. */
export function wireLabel(S: Scene, t: HTMLElement, id: string): void {
  t.addEventListener("pointerenter", () => {
    S.hoverM = id;
    applyFocus(S);
  });
  t.addEventListener("pointerleave", () => {
    if (S.hoverM === id) S.hoverM = null;
    applyFocus(S);
  });
}

/** wireBand wires a band's hit area: a click picks it, hover focuses it. */
export function wireBand(S: Scene, lk: Pick<Band, "id" | "hit">): void {
  lk.hit.addEventListener("click", (e) => {
    e.stopPropagation();
    pick(S, S.picked === "lk:" + lk.id ? null : "lk:" + lk.id);
  });
  lk.hit.addEventListener("pointerenter", () => {
    S.hoverLk = lk.id;
    applyFocus(S);
  });
  lk.hit.addEventListener("pointerleave", () => {
    if (S.hoverLk === lk.id) S.hoverLk = null;
    applyFocus(S);
  });
}

function drawTargets(S: Scene, c: Box, near: [string, number] | null): void {
  S.els.targets.replaceChildren();
  for (const h of Object.keys(S.H)) {
    if (h === c.host) continue;
    for (const s of S.freeSlots(h)) {
      const [x, y] = S.slotXY(h, s);
      svgEl(S.els.targets, "path", {
        d: hexd(x, y, S.HR),
        class: near && near[0] === h && near[1] === s ? "near" : "",
      });
    }
  }
}

const OFF = ".mcard, .ctl, .invite";

/**
 * listen wires the canvas and the window and answers a function that undoes
 * it. A drop on a free slot settles the copy there (in 150 ms) and keeps it
 * as the move's ghost. A drop anywhere else fades the copy away and settles
 * any map that waited for the drag.
 */
export function listen(S: Scene, settle: (d: NonNullable<Scene["pending"]>) => void): () => void {
  const { canvas, hub } = S.els;
  let pan: { p: XY; tx: number; ty: number; moved: boolean } | null = null;
  let justDragged = false;
  let justPanned = false;
  let glowAt: XY | null = null;
  let glowQueued = false;
  const ac = new AbortController();
  const on = <K extends keyof WindowEventMap>(
    t: EventTarget,
    k: K,
    f: (e: WindowEventMap[K]) => void,
    o: AddEventListenerOptions = {},
  ) => t.addEventListener(k, f as EventListener, { ...o, signal: ac.signal });

  const drawGlow = () => {
    glowQueued = false;
    const g = S.els.glow;
    if (!glowAt || !S.field || S.rm) return g.replaceChildren();
    let s = "";
    for (const d of glow(S.field, glowAt))
      s += `<circle cx="${d.x.toFixed(2)}" cy="${d.y.toFixed(2)}" r="${d.r.toFixed(2)}" opacity="${d.o.toFixed(3)}"/>`;
    g.innerHTML = s;
  };
  const glowTo = (p: XY | null) => {
    glowAt = p;
    if (!glowQueued) {
      glowQueued = true;
      requestAnimationFrame(drawGlow);
    }
  };

  on(window, "pointermove", (e) => {
    const d = S.drag;
    if (d) {
      const [x, y] = local(S, e);
      const dx = x - d.p0[0];
      const dy = y - d.p0[1];
      if (!d.on) {
        if (Math.hypot(dx, dy) < 5 || S.move || S.hostDown(d.c.host) || d.c.fixed) return;
        S.hoverId = null;
        d.on = true;
        pick(S, d.c.id);
        d.copy = copyOf(S, d.c, "drag dragging");
        drawSlots(S);
      }
      d.copy!.style.transform = `translate(${dx.toFixed(1)}px,${dy.toFixed(1)}px)`;
      const [hx, hy] = S.slotXY(d.c.host, d.c.slot);
      const bx = hx + dx;
      const by = hy + dy;
      const mid = S.machineAt(bx, by);
      d.near = null;
      if (mid && mid !== d.c.host) {
        const fs = S.freeSlots(mid);
        const dist = (i: number) => Math.hypot(S.slotXY(mid, i)[0] - bx, S.slotXY(mid, i)[1] - by);
        if (fs.length) d.near = [mid, fs.reduce((a, z) => (dist(z) < dist(a) ? z : a))];
      }
      drawTargets(S, d.c, d.near);
      if (d.near && !d.preview) d.preview = copyOf(S, d.c, "resv");
      if (d.preview) {
        d.preview.style.visibility = d.near ? "" : "hidden";
        if (d.near) putAt(S, d.preview, d.near[0], d.near[1]);
      }
      return;
    }
    if (!pan) return;
    const [x, y] = screen(S, e);
    const dx = x - pan.p[0];
    const dy = y - pan.p[1];
    if (!pan.moved && Math.hypot(dx, dy) < 4) return;
    pan.moved = true;
    canvas.classList.add("panning");
    S.view.tx = pan.tx + dx;
    S.view.ty = pan.ty + dy;
    applyView(S);
  });

  on(window, "pointerup", () => {
    if (pan) {
      if (pan.moved) {
        justPanned = true;
        setTimeout(() => (justPanned = false), 0);
      }
      pan = null;
      canvas.classList.remove("panning");
    }
    const d = S.drag;
    if (!d) return;
    S.drag = null;
    if (!d.on) return pick(S, S.picked === d.c.id ? null : d.c.id);
    justDragged = true;
    setTimeout(() => (justDragged = false), 0);
    S.els.targets.replaceChildren();
    drawSlots(S);
    d.preview?.remove();
    const cp = d.copy!;
    if (d.near) {
      const [to, slot] = d.near;
      const [x0, y0] = S.slotXY(d.c.host, d.c.slot);
      const [x1, y1] = S.slotXY(to, slot);
      cp.classList.remove("drag", "dragging");
      cp.classList.add("settle", "resv");
      cp.style.transform = `translate(${(x1 - x0).toFixed(2)}px,${(y1 - y0).toFixed(2)}px)`;
      setTimeout(() => {
        cp.classList.remove("settle");
        putAt(S, cp, to, slot);
        if (!startMove(S, d.c.id, to, slot, cp)) {
          cp.classList.add("gone");
          setTimeout(() => cp.remove(), 200);
        }
      }, 160);
    } else {
      cp.classList.add("gone");
      setTimeout(() => cp.remove(), 200);
      if (S.pending && !S.move) settle(S.pending);
    }
  });

  on(canvas, "click", (e) => {
    const t = e.target as Element;
    if (justDragged || justPanned || t.closest(".hx, .mcard, .hub, .hit, .ctl, .invite")) return;
    const tl = t.closest<HTMLElement>(".tl");
    const m = tl ? (tl.dataset.t ?? null) : S.machineAt(...local(S, e));
    if (m) return pick(S, S.picked === "m:" + m ? null : "m:" + m);
    pick(S, null);
  });
  on(canvas, "pointermove", (e) => {
    const t = e.target as Element;
    glowTo(S.drag || pan || e.pointerType === "touch" || t.closest(OFF) ? null : local(S, e));
    if (S.drag || pan) return;
    const tl = t.closest<HTMLElement>(".tl");
    const m = t.closest(".hx, .hub, " + OFF) ? null : tl ? (tl.dataset.t ?? null) : S.machineAt(...local(S, e));
    if (m !== S.hoverM) {
      S.hoverM = m;
      applyFocus(S);
    }
  });
  on(canvas, "pointerleave", () => {
    glowTo(null);
    if (S.hoverM) {
      S.hoverM = null;
      applyFocus(S);
    }
  });
  on(canvas, "pointerdown", (e) => {
    if (e.button !== 0 || (e.target as Element).closest(".hx, .hub, .hit, " + OFF)) return;
    pan = { p: screen(S, e), tx: S.view.tx, ty: S.view.ty, moved: false };
  });
  on(
    canvas,
    "wheel",
    (e) => {
      if ((e.target as Element).closest(".mcard, .ctl")) return;
      e.preventDefault();
      stopAnim();
      const dy = Math.max(-40, Math.min(40, e.deltaY * (e.deltaMode === 1 ? 16 : 1)));
      if (e.ctrlKey || e.metaKey) zoomAt(S, S.view.s * Math.exp(-dy * 0.01), screen(S, e));
      else {
        S.view.tx -= e.deltaX;
        S.view.ty -= e.deltaY;
        applyView(S);
      }
    },
    { passive: false },
  );

  on(hub, "pointerenter", () => {
    S.hoverHub = true;
    applyFocus(S);
  });
  on(hub, "pointerleave", () => {
    S.hoverHub = false;
    applyFocus(S);
  });
  on(hub, "click", (e) => {
    e.stopPropagation();
    pick(S, S.picked === "hub" ? null : "hub");
  });

  on(document, "keydown", (e) => {
    if (document.querySelector("dialog[open]")) return;
    if (e.key === "Escape" && S.picked) return pick(S, null);
    const ae = document.activeElement;
    if (e.metaKey || e.ctrlKey || e.altKey || (ae && /input|textarea|select/i.test(ae.tagName))) return;
    if (e.key === "+" || e.key === "=") zoomBy(S, 1.25);
    else if (e.key === "-" || e.key === "−") zoomBy(S, 0.8);
    else if (e.key === "0") fitView(S);
  });
  return () => ac.abort();
}
