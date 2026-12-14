/**
 * What the shell reads from the daemon, once for every view: the daemon's
 * info, every instance's status from its snapshot, what needs attention,
 * the live state, the last stats sample, pins and the team. Each is a
 * {@link Resource}, read again when the stream says something changed.
 *
 * @module
 */
import type { Status } from "../api/gen/controller";
import type { Info, Live, Prefs, Problem, Stats, StreamMessage } from "../api/gen/daemon";
import type { Summary } from "../api/gen/device";
import { listen } from "../host/host";
import { Resource } from "./resource.svelte";

const changed = (m: StreamMessage) => m.type === "event" || (m.type === "snapshot" && (m.changed?.length ?? 0) > 0);
const lifecycle = (m: StreamMessage) => m.type === "event";

/** Statuses is every instance's status, as of the snapshot's time. */
export interface Statuses {
  statuses: Record<string, Status>;
  asOf?: string;
}

class Fleet {
  info = new Resource<Info>("/v1/info", changed);
  statuses = new Resource<Statuses>("/app/v1/statuses", changed);
  attention = new Resource<Problem[]>("/app/v1/attention");
  live = new Resource<Live>("/app/v1/live");
  stats = new Resource<Stats>("/v1/stats?last=1", (m) => m.type === "stats");
  prefs = new Resource<Prefs>("/v1/prefs", () => false);
  team = new Resource<Summary>("/v1/team", lifecycle);

  /** start reads every resource and keeps them current until the returned function is called. */
  start(): () => void {
    const all = [this.info, this.statuses, this.attention, this.live, this.stats, this.prefs, this.team];
    const stops = all.map((r) => r.start());
    return () => stops.forEach((f) => f());
  }
}

/** fleet is what the shell reads from the daemon, shared by every view. */
export const fleet = new Fleet();

/**
 * Link is the stream's health as the page sees it: when a message last
 * came (the daemon pings every 25 s) and how old the snapshot is.
 */
class Link {
  last = $state(Date.now());
  asOf = $state(0);
  now = $state(Date.now());

  /** start follows the stream's messages and the clock until the returned function is called. */
  start(): () => void {
    const stop = listen((m) => {
      this.last = Date.now();
      if (m.asOf) this.asOf = Date.parse(m.asOf);
    });
    const tick = setInterval(() => (this.now = Date.now()), 5000);
    return () => {
      stop();
      clearInterval(tick);
    };
  }

  /** up says a message came within the last 60 s, a little over twice the ping interval. */
  get up(): boolean {
    return this.now - this.last < 60_000;
  }

  /** stale is how long ago the snapshot was read, when that is over 15 s; else 0. */
  get stale(): number {
    const old = this.asOf ? this.now - this.asOf : 0;
    return old > 15_000 ? old : 0;
  }
}

/** link is the stream's health. */
export const link = new Link();

/** ago is a short age: "40s", "3m". */
export function ago(ms: number): string {
  const s = Math.round(ms / 1000);
  return s < 90 ? `${s}s` : `${Math.round(s / 60)}m`;
}
