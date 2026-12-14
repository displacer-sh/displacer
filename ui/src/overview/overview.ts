/**
 * Overview, the home page, laid out from what the shell reads: the tiles,
 * what needs attention, who's working now, the projects, capacity, the
 * machines (or More room when this Mac is alone) and the quiet projects.
 *
 * @module
 */
import type { Status } from "../api/gen/controller";
import type { Info, Problem, Stats } from "../api/gen/daemon";
import { problemRows, type ProblemRow } from "./attention";
import { capacity, machineRows, machines, type MachineRow, type Resource } from "./machines";
import { projectRows, tableRows, workRows, type ProjectRow, type WorkRow } from "./projects";
import { tiles, type Tile } from "./tiles";

/** OverviewInput is what Overview is laid out from. */
export interface OverviewInput {
  info: Info;
  statuses: Record<string, Status>;
  attention?: Problem[];
  stats?: Stats;
  pins: string[];
  now: number;
}

/** Overview is everything the home page draws. */
export interface Overview {
  /** None says no project has been added yet, so the page is its empty state. */
  none: boolean;
  /** Solo says this Mac is the only machine: no Links tile, and More room in the Machines card's place. */
  solo: boolean;
  attention: ProblemRow[];
  tiles: Tile[];
  work: WorkRow[];
  /** The projects the table shows. */
  projects: ProjectRow[];
  /** The rest of the projects. */
  quiet: ProjectRow[];
  all: number;
  capacity: Resource[];
  /** The number of machines Capacity counts. */
  capMachines: number;
  machines: MachineRow[];
}

/** overview lays out the home page. */
export function overview(x: OverviewInput): Overview {
  const ms = machines(x.info, x.statuses, x.stats);
  const all = projectRows(x.info, x.statuses, x.pins);
  const cap = capacity(ms);
  return {
    none: all.length === 0,
    solo: ms.length === 1,
    attention: problemRows(x.attention ?? [], ms),
    tiles: tiles(x.info, x.statuses, ms),
    work: workRows(x.info, x.statuses, all, x.now),
    projects: all.slice(0, tableRows),
    quiet: all.slice(tableRows),
    all: all.length,
    capacity: cap,
    capMachines: cap[0]?.rows.length ?? 0,
    machines: machineRows(ms),
  };
}
