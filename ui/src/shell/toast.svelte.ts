/**
 * Toasts: a line about what an action did, gone after a few seconds. A
 * failure stays longer.
 *
 * @module
 */

/** ToastKind is a toast's tone: neutral, success or failure. */
export type ToastKind = "" | "ok" | "bad";

/** Toast is one toast on screen, with any notes listed under it. */
export interface Toast {
  id: number;
  kind: ToastKind;
  text: string;
  notes: string[];
}

class Toasts {
  list = $state<Toast[]>([]);
  private next = 0;

  /** show puts up a toast for 6 seconds, or 12 for a failure. */
  show(kind: ToastKind, text: string, notes: string[] = []): void {
    const id = ++this.next;
    this.list.push({ id, kind, text, notes });
    setTimeout(() => (this.list = this.list.filter((t) => t.id !== id)), kind === "bad" ? 12_000 : 6_000);
  }
}

/** toasts is the toasts on screen. */
export const toasts = new Toasts();

/** toast puts up a toast. */
export const toast = (kind: ToastKind, text: string, notes?: string[]) => toasts.show(kind, text, notes);
