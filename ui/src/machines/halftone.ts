/**
 * The whole halftone disc for the one empty state that carries the brand's
 * character (ringsDisc in shared/draw.js, which the website draws too): a
 * disc of dots on rings, largest on the right and stepping down evenly
 * through the Crescent's six sizes to the left. Nothing is cut out, so it
 * reads whole where the content's edge crops it.
 *
 * @module
 */
import { HT_SIZES, ringsDisc } from "../../../shared/draw.js";

/** SIZES are the Crescent's six dot sizes, as fractions of the pitch. */
export const SIZES = HT_SIZES;

/** Afterimage is the disc as one SVG path and its viewBox. */
export interface Afterimage {
  /** The viewBox: x, y, width, height. */
  box: [number, number, number, number];
  /** One path holding every dot. */
  d: string;
}

/** afterimage is rings rings one unit apart (6k dots on ring k) around one centre dot. */
export function afterimage(rings: number): Afterimage {
  return ringsDisc(rings);
}
