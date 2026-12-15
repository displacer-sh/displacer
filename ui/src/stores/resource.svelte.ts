/**
 * Daemon routes kept current. Views re-read the daemon's snapshot rather
 * than rebuild state from events, so the panel, the window and the CLI
 * can't drift.
 *
 * @module
 */
import type { StreamMessage } from "../api/gen/daemon";
import { get } from "../api/client";
import { listen } from "../host/host";

/** refetchEvery is the least time, in ms, between two reads of one route. */
export const refetchEvery = 400;

/** onChange is the default: any event, any snapshot read that changed something, new stats. */
export function onChange(m: StreamMessage): boolean {
  return m.type === "event" || m.type === "stats" || (m.type === "snapshot" && (m.changed?.length ?? 0) > 0);
}

/**
 * Resource is one route's answer, kept current. It's read when started, and
 * read again, at most every {@link refetchEvery} ms, after a stream message
 * it cares about. `error` holds the last read's failure, and `value` keeps
 * the last good answer.
 */
export class Resource<T> {
  value = $state<T | undefined>(undefined);
  error = $state<string | undefined>(undefined);
  private due: ReturnType<typeof setTimeout> | undefined;
  private last = 0;

  constructor(
    readonly path: string,
    private readonly when: (m: StreamMessage) => boolean = onChange,
  ) {}

  /**
   * start reads now, on the messages it cares about, and when the page comes
   * back into sight (the Mac app loads it before its window opens, and keeps
   * it while the window is closed, with no messages), until the answer is
   * called.
   */
  start(): () => void {
    void this.read();
    const stop = listen((m) => {
      if (this.when(m)) this.soon();
    });
    const shown = () => {
      if (document.visibilityState === "visible") this.soon();
    };
    document.addEventListener("visibilitychange", shown);
    return () => {
      stop();
      document.removeEventListener("visibilitychange", shown);
      clearTimeout(this.due);
    };
  }

  private soon(): void {
    if (this.due !== undefined) return;
    const wait = Math.max(0, this.last + refetchEvery - Date.now());
    this.due = setTimeout(() => {
      this.due = undefined;
      void this.read();
    }, wait);
  }

  /** read fetches the route now. */
  async read(): Promise<void> {
    this.last = Date.now();
    try {
      this.value = await get<T>(this.path);
      this.error = undefined;
    } catch (e) {
      this.error = e instanceof Error ? e.message : String(e);
    }
  }
}
