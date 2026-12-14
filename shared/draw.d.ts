/**
 * Types for draw.js, Displacer's shared drawing maths. The documentation is there.
 *
 * @module
 */

/** FNV-1a over a string with its last bytes folded, as a number in [0, 1). */
export function fnv(s: string): number;
/** A smooth, deterministic value noise on a lattice `s` apart. */
export function vnoise(x: number, y: number, s: number, salt: string): number;

/** Pitches over which a field's edge dots shrink and thin out. */
export const FADE_BAND: number;
/** Pitches by which the fade's start wanders inward. */
export const FADE_AMP: number;
/** The fade wobble's noise lattice, in pitches. */
export const FADE_LAT: number;
/** The least fraction of its size a faded dot keeps. */
export const FADE_FLOOR: number;
/** A dot's strength, 0 to 1, `depth` inside its field's edge; 0 where the edge thinned it out. */
export function fade(depth: number, x: number, y: number, p: number, key: string): number;

/** The pitch, in px, the glow's sizes are given at. */
export const GLOW_PITCH: number;
/** The glow's radius in px at GLOW_PITCH. */
export const GLOW_R: number;
/** How much a dot under the pointer swells at most, in px at GLOW_PITCH. */
export const GLOW_GROW: number;
/** The glow's strength `d` from the pointer: (1 - d / r)², or 0 at `r` and beyond. */
export function glowAt(d: number, r: number): number;

/** The Crescent mark's six dot sizes, largest first, as fractions of the pitch. */
export const HT_SIZES: readonly [number, number, number, number, number, number];
/** One dot of radius `r` at (x, y) as SVG path data. */
export function htDot(x: number, y: number, r: number): string;
/** The whole halftone disc of `rings` rings: its viewBox and its path data. */
export function ringsDisc(rings: number): { box: [number, number, number, number]; d: string };
