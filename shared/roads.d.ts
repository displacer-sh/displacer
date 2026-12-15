/**
 * Types for roads.js, the router over the daemon's road networks that the
 * app's Map and the website's hero share. The documentation is there.
 *
 * @module
 */

/** A point in map px. */
export type XY = [number, number];

/** Stand is where a container stands: its machine and its axial cell. */
export interface Stand {
  host: string;
  ax: [number, number];
}

/** Laid is a route laid here: its path in its lane, its path on the band at rest, or unrouted. */
export interface Laid {
  path?: XY[];
  rest?: XY[];
  band?: string;
  local?: boolean;
  unrouted?: boolean;
}

/** RoadNet is one host's gutter network, as maplayout.Roads. */
export interface RoadNet {
  vertices: number[][];
  adj: number[][];
  /** The vertices each band's road tree is rooted at. */
  ports: Record<string, number[] | null>;
  /** Vertices near the territory's outline: a gutter between two costs rimCost more. */
  rim?: number[] | null;
  rimCost?: number;
  noise: number;
  /** What a gutter costs more, by the wall of an occupied slot it runs beside. */
  crowd?: number[];
}

/** RoadsLayout is what the router reads of a maplayout.Result laid out with Options.Roads. */
export interface RoadsLayout {
  units: { tileRadius: number; bandWidth: number };
  hosts?: { id: string; roads?: RoadNet | null }[] | null;
  bands?: { id: string; a: string; b: string; path: number[][] }[] | null;
  routes?: { from: string; to: string }[] | null;
  /** Every container: the router asks where each stands, to keep routes clear of them. */
  containers?: { id: string }[] | null;
}

/** FNV-1a 64 over the parts, each followed by a zero byte, as a number in [0, 1). */
export function hash01(...parts: string[]): number;
/** A polyline moved sideways by o, its corners mitred. */
export function offsetPath(p: XY[], o: number): XY[];
/** A router over the layout's road networks. `where` says where a container stands now. */
export function roads(
  layout: RoadsLayout,
  where: (id: string) => Stand | undefined,
): (from: string, to: string) => Laid | null;
