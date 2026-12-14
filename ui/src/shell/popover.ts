/**
 * Popovers use the native popover attribute, so light dismiss and Escape
 * come free. This places one beside what opened it, flipped to stay in the
 * window, and keeps the opener's aria-expanded. Use it as an attachment,
 * with `popovertarget="m"` on the opener:
 *
 * ```svelte
 * <div popover id="m" {@attach placed("top-start")}>
 * ```
 *
 * @module
 */
import type { Attachment } from "svelte/attachments";

/** Placement is which side of its opener a popover goes, and which edge it lines up with. */
export type Placement = "bottom-start" | "bottom-end" | "top-start" | "top-end";

/** place sets p's left and top beside the rectangle r. */
export function place(p: HTMLElement, r: DOMRect, at: Placement): void {
  const w = p.offsetWidth;
  const h = p.offsetHeight;
  const gap = 6;
  const m = 8;
  const [side, align] = at.split("-");
  let top = side === "top" ? r.top - h - gap : r.bottom + gap;
  if (side !== "top" && top + h > innerHeight - m && r.top - h - gap > m) top = r.top - h - gap;
  if (side === "top" && top < m && r.bottom + gap + h < innerHeight - m) top = r.bottom + gap;
  let left = align === "end" ? r.right - w : r.left;
  left = Math.min(Math.max(m, left), innerWidth - w - m);
  p.style.left = Math.round(left) + "px";
  p.style.top = Math.round(Math.max(m, top)) + "px";
}

/** placed is an attachment that places a popover beside its opener whenever it opens or the window resizes. */
export function placed(at: Placement = "bottom-start"): Attachment<HTMLElement> {
  return (p) => {
    const opener = () => (p.id ? document.querySelector<HTMLElement>(`[popovertarget="${CSS.escape(p.id)}"]`) : null);
    const on = (ev: ToggleEvent) => {
      const open = ev.newState === "open";
      const o = opener();
      o?.setAttribute("aria-expanded", String(open));
      if (open && o) place(p, o.getBoundingClientRect(), at);
    };
    const resize = () => {
      const o = opener();
      if (o && p.matches(":popover-open")) place(p, o.getBoundingClientRect(), at);
    };
    p.addEventListener("toggle", on);
    addEventListener("resize", resize);
    return () => {
      p.removeEventListener("toggle", on);
      removeEventListener("resize", resize);
    };
  };
}
