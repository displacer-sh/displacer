/**
 * What the Machines pages read beside the shell's: the team's machine
 * records, each machine's last five minutes of samples (for the traces),
 * each service's mark, and the recent events (a machine's Recent card). A
 * page starts it while it shows and stops it when it goes.
 *
 * @module
 */
import type { Event } from "../api/gen/controller";
import type { MachineView, Stats, StreamMessage } from "../api/gen/daemon";
import { fleet } from "../stores/fleet.svelte";
import { Resource } from "../stores/resource.svelte";
import type { In, Marks } from "./model";

const changed = (m: StreamMessage) => m.type === "event" || (m.type === "snapshot" && (m.changed?.length ?? 0) > 0);

/** MachineData holds the Machines pages' reads, shared by every page that starts it. */
class MachineData {
  records = new Resource<MachineView[] | null>("/v1/machines", (m) => m.type === "event");
  history = new Resource<Stats>("/v1/stats?last=60", (m) => m.type === "stats");
  marks = new Resource<Marks>("/app/v1/marks", changed);
  events = new Resource<Event[] | null>("/v1/events/recent", (m) => m.type === "event");
  private users = 0;
  private stops: (() => void)[] = [];

  /** input is what the pages lay out, once the shell has the daemon's info and statuses. */
  get input(): In | undefined {
    const info = fleet.info.value;
    const statuses = fleet.statuses.value?.statuses;
    if (!info || !statuses) return undefined;
    return {
      info,
      statuses,
      stats: this.history.value ?? fleet.stats.value,
      records: this.records.value ?? [],
      marks: this.marks.value ?? {},
      team: fleet.team.value,
    };
  }

  /** start reads them while any page needs them; the answer lets go. */
  start(): () => void {
    if (this.users++ === 0) this.stops = [this.records, this.history, this.marks, this.events].map((r) => r.start());
    return () => {
      if (--this.users === 0) this.stops.forEach((f) => f());
    };
  }
}

/** machineData is the one MachineData the pages share. */
export const machineData = new MachineData();
