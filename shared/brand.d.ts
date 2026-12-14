/**
 * Types for brand.js, Displacer's wordmark. The documentation is there.
 *
 * @module
 */

/** The wordmark's outline as SVG path data. Its viewBox is `3 -81 345 102`. */
export const wordmark: string;

/** The viewBox, `[x, y, width, height]`, of the markup {@link halftoneWordmark} returns. */
export const wordmarkBox: [number, number, number, number];

/**
 * Returns the inner markup of an `<svg viewBox={wordmarkBox}>` that draws the
 * word with its halftone afterimage behind it, or the afterimage alone when
 * `ghost` is true. `id` names the dot pattern and must be unique on its page.
 */
export function halftoneWordmark(id: string, ghost?: boolean, pitch?: number): string;
