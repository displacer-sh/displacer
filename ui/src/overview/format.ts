/**
 * Overview's figures in words and shapes: numbers as the pages print them,
 * clock times, how long an agent has worked, worktree cells.
 *
 * @module
 */

/** num is a figure as the pages print it: one decimal under ten, none from ten up ("7.1", "28"). */
export function num(v: number): string {
  if (v < 10) return v.toFixed(1).replace(/\.0$/, "");
  return v.toFixed(0);
}

/** plural is "1 machine", "3 machines". */
export const plural = (n: number, word: string): string => `${n} ${word}${n === 1 ? "" : "s"}`;

/** clock is a time of day, "15:04", in this computer's zone; "" when there's none. */
export function clock(iso: string | undefined): string {
  const t = iso ? new Date(iso) : undefined;
  if (!t || Number.isNaN(t.getTime()) || t.getFullYear() < 2) return "";
  const p = (n: number) => String(n).padStart(2, "0");
  return `${p(t.getHours())}:${p(t.getMinutes())}`;
}

/** duration is how long an agent has worked: "12 min", "1 h 04". */
export function duration(ms: number): string {
  const m = Math.floor(ms / 60_000);
  if (m < 60) return `${Math.max(m, 1)} min`;
  return `${Math.floor(m / 60)} h ${String(m % 60).padStart(2, "0")}`;
}

/** pct is a percentage clamped to 0–100, for a width. */
export const pct = (v: number): string => `${Math.max(0, Math.min(100, v)).toFixed(2)}%`;

/** ratio is v as a percentage of of; 0 when of is nothing. */
export const ratio = (v: number, of: number): number => (of > 0 ? (v / of) * 100 : 0);

/** Cells are a project's worktrees drawn as hex cells, and the drawing's width. */
export interface Cells {
  width: number;
  cells: { points: string; on: boolean }[];
}

/** cells is a project's worktrees as hex cells: active ones filled, the rest outlined, ten at most. */
export function cells(active: number, total: number): Cells {
  const n = Math.min(total, 10);
  const r = 4.6;
  const out: Cells["cells"] = [];
  for (let i = 0; i < n; i++) {
    const cx = 5 + i * 8.6;
    const pts: string[] = [];
    for (let k = 0; k < 6; k++) {
      const a = ((60 * k - 90) * Math.PI) / 180;
      pts.push(`${(cx + r * Math.cos(a)).toFixed(2)},${(6 + r * Math.sin(a)).toFixed(2)}`);
    }
    out.push({ points: pts.join(" "), on: i < active });
  }
  return { width: n > 0 ? 5 + (n - 1) * 8.6 + 5 : 0, cells: out };
}
