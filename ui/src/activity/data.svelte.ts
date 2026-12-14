/**
 * Activity's reads: the event history and the coding agents' calls, paged
 * from the daemon's log newest first, and when the person last looked. The
 * newest page is read again, at most every 600 ms, when an event arrives.
 * Older pages are kept once they're loaded.
 *
 * @module
 */
import type { Event } from "../api/gen/controller";
import type { EventPage, PageMarks, Prefs, StreamMessage } from "../api/gen/daemon";
import type { Mark } from "../api/gen/marks";
import { get, post } from "../api/client";
import { listen } from "../host/host";

/** pageSize is how many events a page of history holds. */
export const pageSize = 1000;
const callsMax = 5000;
const rereadAfter = 600;

const q = (o: Record<string, string>) => new URLSearchParams(Object.entries(o).filter(([, v]) => v !== "")).toString();

/** History is one scope's events ("" for every project), kept current. */
export class History {
  /** The events loaded, newest first, with calls left out. */
  events = $state<Event[]>([]);
  /** The coding agents' calls as far back as the events go, newest first. */
  calls = $state<Event[]>([]);
  agents = $state<Record<string, Mark>>({});
  services = $state<Record<string, Mark>>({});
  /** More says older events exist than those loaded. */
  more = $state(false);
  loaded = $state(false);
  loading = $state(false);
  error = $state<string | undefined>(undefined);
  /** look is when the person last looked, before this visit: 0 for never. */
  look = $state(0);
  /** now is the newest read's time, the page's clock. */
  now = $state(Date.now());
  private due: ReturnType<typeof setTimeout> | undefined;

  constructor(readonly project: string) {}

  /** start reads the first page and rereads on each event, until the returned function is called. */
  start(): () => void {
    void this.first();
    const stop = listen((m: StreamMessage) => {
      if (m.type === "event" && this.due === undefined) this.due = setTimeout(() => void this.reread(), rereadAfter);
    });
    return () => {
      stop();
      clearTimeout(this.due);
    };
  }

  /** first reads the look, marks this visit as looked, then reads the newest page. */
  private async first(): Promise<void> {
    try {
      const p = await get<Prefs>("/v1/prefs");
      this.look = lookedAt(p, this.project);
    } catch {
      this.look = 0;
    }
    post("/v1/prefs", { looked: { [this.project]: new Date().toISOString() } }).catch(() => {});
    await this.reread();
  }

  /** reread reads the newest page again, keeping older pages loaded since. */
  async reread(): Promise<void> {
    this.due = undefined;
    try {
      const p = await get<EventPage>(`/v1/events/history?${q({ project: this.project, limit: String(pageSize) })}`);
      const fresh = p.events ?? [];
      const oldest = fresh[fresh.length - 1];
      const kept = p.more && oldest ? this.events.filter((e) => Date.parse(e.time) < Date.parse(oldest.time)) : [];
      if (!this.loaded || !p.more) this.more = p.more;
      this.events = [...fresh, ...kept];
      this.marks(p.marks);
      await this.readCalls();
      this.now = Date.now();
      this.loaded = true;
      this.error = undefined;
    } catch (e) {
      this.error = e instanceof Error ? e.message : String(e);
    }
  }

  /** older loads the page before the oldest event loaded. */
  async older(): Promise<void> {
    const oldest = this.events[this.events.length - 1];
    if (!oldest || this.loading) return;
    this.loading = true;
    try {
      const p = await get<EventPage>(
        `/v1/events/history?${q({ project: this.project, limit: String(pageSize), before: oldest.time })}`,
      );
      this.events = [...this.events, ...(p.events ?? [])];
      this.more = p.more;
      this.marks(p.marks);
      await this.readCalls();
    } catch (e) {
      this.error = e instanceof Error ? e.message : String(e);
    } finally {
      this.loading = false;
    }
  }

  /** readCalls reads the calls as far back as the events loaded go. */
  private async readCalls(): Promise<void> {
    const oldest = this.events[this.events.length - 1];
    const after = this.more && oldest ? oldest.time : "";
    const p = await get<EventPage>(`/v1/coding/calls?${q({ project: this.project, after, limit: String(callsMax) })}`);
    this.calls = p.events ?? [];
    this.marks(p.marks);
  }

  private marks(m: PageMarks | undefined): void {
    if (!m) return;
    this.agents = { ...this.agents, ...(m.agents ?? {}) };
    this.services = { ...this.services, ...(m.services ?? {}) };
  }
}

/**
 * lookedAt is when the person last looked at project's events, or at every
 * project's for "". It's the later of the project's own look and the look at
 * everything.
 */
export function lookedAt(p: Prefs, project: string): number {
  const all = p.lastLooked ? Date.parse(p.lastLooked) : 0;
  const own = project && p.looked?.[project] ? Date.parse(p.looked[project]!) : 0;
  return Math.max(all || 0, own || 0);
}
