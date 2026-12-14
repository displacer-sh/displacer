/**
 * The landing. When a moved container lands, the grid dots around its tile
 * light in tangerine and fade, nearest first, and its tile's outline flares
 * once. It animates opacity only, for about 760 ms, once per landing, and
 * never loops. Under reduced motion there's nothing. Nothing is left on the
 * slot it came from.
 *
 * @module
 */
import { svgEl } from "./dom";
import { FLASH_MS, landing, sparkAt } from "./field";
import type { Scene } from "./scene.svelte";

/**
 * land starts the landing flash around container id. Re-adding the `landed`
 * class after a forced reflow restarts its outline's CSS animation.
 */
export function land(S: Scene, id: string): void {
  const c = S.C[id];
  if (S.rm || !c || !S.field) return;
  const g = svgEl(S.els.flash, "g");
  const dots = landing(S.field, S.slotXY(c.host, c.slot), S.HR).map((s) => ({
    s,
    el: svgEl(g, "circle", { cx: s.x.toFixed(2), cy: s.y.toFixed(2), r: s.r.toFixed(2), class: s.c ? "c" : "" }),
  }));
  for (const d of dots) d.el.style.opacity = "0";
  S.flashes.push({ t0: S.clock, g, dots });
  c.el.classList.remove("landed");
  void c.el.offsetWidth;
  c.el.classList.add("landed");
  setTimeout(() => c.el.classList.remove("landed"), FLASH_MS);
}

/** tickFlash draws each landing's frame, and drops the ones that are over. */
export function tickFlash(S: Scene): void {
  S.flashes = S.flashes.filter((f) => {
    const ms = (S.clock - f.t0) * 1000;
    const over = ms >= FLASH_MS || S.rm;
    for (const d of f.dots) d.el.style.opacity = over ? "0" : sparkAt(d.s, ms).toFixed(3);
    if (over) f.g.remove();
    return !over;
  });
}
