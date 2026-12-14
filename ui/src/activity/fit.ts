/**
 * A row's Changes cell shows as many chips as fit, at most two, and the rest
 * as +N. It measures, so it runs as an attachment on the cell, and again
 * when the cell's width changes.
 *
 * @module
 */
import type { Attachment } from "svelte/attachments";

/** fit hides the cell's chips that don't fit, keeping at least one, and counts them in its +N. */
export function fit(cell: HTMLElement): void {
  const chips = [...cell.querySelectorAll<HTMLElement>(".av-chip")];
  const more = cell.querySelector<HTMLElement>(".av-more");
  if (!chips.length || !more) return;
  let shown = Math.min(2, chips.length);
  const tally = () => {
    more.hidden = shown >= chips.length;
    more.textContent = `+${chips.length - shown}`;
  };
  chips.forEach((c, i) => (c.hidden = i >= shown));
  tally();
  while (shown > 1 && cell.scrollWidth > cell.clientWidth + 1) {
    shown--;
    chips[shown]!.hidden = true;
    tally();
  }
}

/** fitted is fit as an attachment; key changes when the chips do. */
export function fitted(key: string): Attachment<HTMLElement> {
  return (cell) => {
    void key;
    let w = -1;
    const ro = new ResizeObserver(([e]) => {
      const nw = Math.round(e?.contentRect.width ?? 0);
      if (nw !== w) {
        w = nw;
        fit(cell);
      }
    });
    ro.observe(cell);
    fit(cell);
    return () => ro.disconnect();
  };
}
