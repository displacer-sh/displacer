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
  action?: ToastAction;
}

/** ToastAction is a way out a failure offers: a button that runs it and closes the toast. */
export interface ToastAction {
  label: string;
  run: () => void;
}

class Toasts {
  list = $state<Toast[]>([]);
  private next = 0;

  /** show puts up a toast for 6 seconds, 12 for a failure, or 30 for one with an action. */
  show(kind: ToastKind, text: string, notes: string[] = [], action?: ToastAction): void {
    const id = ++this.next;
    this.list.push({ id, kind, text, notes, action });
    setTimeout(() => this.close(id), action ? 30_000 : kind === "bad" ? 12_000 : 6_000);
  }
  /** act runs a toast's action and closes it. */
  act(t: Toast): void {
    this.close(t.id);
    t.action?.run();
  }
  private close(id: number): void {
    this.list = this.list.filter((t) => t.id !== id);
  }
}

/** toasts is the toasts on screen. */
export const toasts = new Toasts();

/** toast puts up a toast. */
export const toast = (kind: ToastKind, text: string, notes?: string[], action?: ToastAction) =>
  toasts.show(kind, text, notes, action);
