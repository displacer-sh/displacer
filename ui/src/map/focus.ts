/**
 * Focus on the Map. Whatever the pointer, the keyboard or the card is on
 * opens its bands and brings its routes up, and everything else quietens.
 * {@link render} sets each tile's state for the shown worktree and tells the
 * frame to look again.
 *
 * @module
 */
import { setD } from "./lines";
import type { Band, Scene } from "./scene.svelte";

/** pick selects a container, "hub", "m:<host>", "ln:<from>><to>" or "lk:<band>"; null clears. */
export function pick(S: Scene, id: string | null): void {
  S.ui.picked = id;
  render(S);
}

/** isPart says whether picked names something other than a container. */
export const isPart = (p: string | null): boolean => !!p && (p === "hub" || /^(m|ln|lk):/.test(p));

/** applyFocus lights the lines and opens the bands of whatever is in focus, and quietens the rest. */
export function applyFocus(S: Scene): void {
  const ae = document.activeElement as HTMLElement | null;
  const kb = ae?.classList?.contains("hx") ? (ae.dataset.id ?? null) : null;
  const picked = S.picked;
  const f = S.hoverId || kb || (picked && S.C[picked] ? picked : null);
  const pairs = new Set<string>();
  let any = !!f;
  const hubOn = picked === "hub" || S.hoverHub;
  for (const ln of S.lines) {
    const on = (!!f && (ln.a === f || ln.b === f)) || picked === "ln:" + ln.key || (hubOn && ln.kind === "relayed");
    ln.hot = on;
    ln.el.classList.toggle("hot", on);
    ln.el.classList.toggle("on", picked === "ln:" + ln.key);
    const A = S.C[ln.a];
    const B = S.C[ln.b];
    if (on && A && B && A.host !== B.host) pairs.add([A.host, B.host].sort().join("|"));
    if (on) any = true;
  }
  const fm = new Set(
    [S.hoverM, f ? S.C[f]?.host : null, picked?.startsWith("m:") ? picked.slice(2) : null].filter(
      (x): x is string => !!x,
    ),
  );
  if (fm.size) any = true;
  const open = new Set<string>();
  for (const l of S.bands) {
    const on =
      pairs.has([l.a, l.b].sort().join("|")) ||
      picked === "lk:" + l.id ||
      S.hoverLk === l.id ||
      fm.has(l.a) ||
      fm.has(l.b) ||
      (hubOn && l.kind === "relayed");
    l.g.classList.toggle("open", on);
    l.g.classList.toggle("on", picked === "lk:" + l.id);
    // an open band draws over one at rest that shares its leg to the hub
    if (on && l.g.nextSibling) l.g.parentNode?.appendChild(l.g);
    l.chip.hidden = l.broken || !(on || l.trouble);
    fitChip(S, l);
    if (on) open.add([l.a, l.b].sort().join("|"));
  }
  S.openPairs = open;
  for (const ln of S.lines) if (ln.dRest && ln.dLane && !ln.morph) setD(ln, open.has(ln.pair) ? ln.dLane : ln.dRest);
  if (hubOn || picked?.startsWith("lk:")) any = true;
  S.els.root.classList.toggle("focusing", any);
  S.els.root.classList.toggle("hubon", hubOn);
}

/**
 * fitChip keeps a link's chip at its 11 px on screen at any zoom. Where the
 * whole of it would overrun the room the layout cleared, it says the latency
 * alone.
 */
export function fitChip(S: Scene, l: Band): void {
  if (l.chip.hidden) return;
  const ls = Math.max(1, 1 / S.view.s);
  if (l.chip.textContent !== l.full) l.chip.textContent = l.full;
  if (l.short && l.chip.offsetWidth * ls > l.chipBox[0]) l.chip.textContent = l.short;
  l.chip.style.transform = `translate(-50%, -50%) scale(${ls.toFixed(3)})`;
}

/** render sets every tile's state for the shown worktree, then focus, then tells the frame. */
export function render(S: Scene): void {
  if (!S.D) return;
  const uses = S.uses();
  const sel = S.sel;
  const mv = S.move;
  for (const c of Object.values(S.C)) {
    const inSel = uses.has(c.id);
    const roaming = !!mv && mv.id === c.id && mv.step !== "fail";
    const cl = c.el.classList;
    cl.toggle("out", !inSel);
    cl.toggle("own", inSel && c.wt === sel && sel !== "main");
    cl.toggle("crash", !c.ok);
    cl.toggle("strand", S.hostDown(c.host));
    cl.toggle("lost", S.hostDown(c.host) && inSel);
    cl.toggle("busy", !!c.busy && !roaming);
    cl.toggle("sel", c.id === S.picked);
    cl.toggle("wcol", c.wt !== "main" && c.wt !== sel);
    c.el.title = roaming ? `moving → ${S.hostName(mv.to)}` : (c.busy ?? "");
    const wt = S.wtOf(c.wt);
    c.el.style.setProperty("--c", `var(--${wt ? wt.hue : "wt-off"})`);
  }
  S.els.hub.classList.toggle("sel", S.picked === "hub");
  S.els.root.classList.toggle("picked", !!S.picked);
  applyFocus(S);
  S.ui.rev++;
}
