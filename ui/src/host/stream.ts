/**
 * Reading the daemon's /app/v1/stream, which is newline-delimited JSON. In
 * the Mac app the app reads it and hands each message to the page. In a
 * plain browser, during development and tests, the page reads it itself
 * through these.
 *
 * @module
 */
import type { StreamMessage } from "../api/gen/daemon";

/** Lines splits chunks of text into whole lines, keeping a partial one. */
export class Lines {
  private rest = "";

  /** push adds a chunk and returns the non-blank lines it completed. */
  push(chunk: string): string[] {
    const parts = (this.rest + chunk).split("\n");
    this.rest = parts.pop() ?? "";
    return parts.filter((l) => l.trim() !== "");
  }
}

/**
 * parse reads one line as a StreamMessage, or returns undefined when it
 * isn't one. A broken line is skipped because the next message re-reads
 * the state anyway.
 */
export function parse(line: string): StreamMessage | undefined {
  try {
    const m = JSON.parse(line) as unknown;
    if (m && typeof m === "object" && typeof (m as { type?: unknown }).type === "string") {
      return m as StreamMessage;
    }
  } catch {
    return undefined;
  }
  return undefined;
}

/**
 * follow reads the stream with fetch until signal aborts, calling receive
 * for each message, and reconnects with backoff (1s doubling to 10s) when
 * it drops. A 404 (a daemon without the route) ends it.
 */
export async function follow(receive: (m: StreamMessage) => void, signal: AbortSignal): Promise<void> {
  let wait = 1000;
  while (!signal.aborted) {
    try {
      const res = await fetch("/app/v1/stream", { signal });
      if (res.status === 404) return;
      if (!res.ok || !res.body) throw new Error(String(res.status));
      const reader = res.body.pipeThrough(new TextDecoderStream()).getReader();
      const lines = new Lines();
      for (;;) {
        const { value, done } = await reader.read();
        if (done) break;
        wait = 1000;
        for (const l of lines.push(value)) {
          const m = parse(l);
          if (m) receive(m);
        }
      }
    } catch {
      if (signal.aborted) return;
    }
    await new Promise((r) => setTimeout(r, wait));
    wait = Math.min(wait * 2, 10_000);
  }
}
