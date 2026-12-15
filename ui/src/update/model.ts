/**
 * What the update's places say, from what the daemon offered (its
 * judgment, `release.Suggest`) and where the app's install is. A minor or
 * major is suggested: the sidebar row and What's new. A patch only shows
 * in Settings. Nothing here decides what to offer.
 *
 * @module
 */
import type { AppUpdate } from "../api/gen/daemon";
import { HT_SIZES, htDot } from "../../../shared/draw.js";

/** Phase is where the app's install is, as the app reports it (macos Updater.swift). */
export type Phase = "idle" | "checking" | "downloading" | "extracting" | "ready" | "installing" | "failed";

/** Install is the app's `appUpdate` message. */
export interface Install {
  phase: Phase;
  progress: number;
  error?: string;
}

/** idle is an install that hasn't started. */
export const idle: Install = { phase: "idle", progress: 0 };

/** minor is a version's major and minor: 0.4.1 is 0.4. */
export const minor = (v: string): string => v.split(".").slice(0, 2).join(".");

/** suggested says the offer is a new minor or major, which the app shows. */
export const suggested = (o: AppUpdate | undefined): boolean => o?.kind === "minor" || o?.kind === "major";

/** busy says an install is under way: the app is fetching or preparing it. */
const busy = (p: Phase) => p === "checking" || p === "downloading" || p === "extracting" || p === "installing";

/** Row is the sidebar's row for a suggested update. */
export interface Row {
  label: string;
  /** The progress shown at the row's end, like "62%", while it downloads. */
  end?: string;
  /** failed shows the alert glyph instead of the Crescent. */
  failed: boolean;
  /** ready marks the row with a dot: it waits for a restart. */
  ready: boolean;
}

/** row is the sidebar row, or undefined when there's nothing to suggest. */
export function row(o: AppUpdate | undefined, i: Install): Row | undefined {
  if (!suggested(o) || !o?.version) return undefined;
  const v = minor(o.version);
  if (i.phase === "failed") return { label: "Update stopped", failed: true, ready: false };
  if (i.phase === "ready") return { label: `Restart for ${v}`, failed: false, ready: true };
  if (busy(i.phase)) return { label: `Getting ${v}`, end: pct(i.progress), failed: false, ready: false };
  return { label: `${v} is out`, failed: false, ready: false };
}

const pct = (p: number) => `${Math.round(Math.min(1, Math.max(0, p)) * 100)}%`;

/** Act is the poster's one action. */
export type Act = "update" | "restart" | "retry" | "none";

/** Poster is the top of What's new. */
export interface Poster {
  headline: string;
  sentence: string;
  act: Act;
  /** The line under the button. */
  status: string;
  /** How much of the afterimage is printed, 0 to 1. */
  done: number;
}

/** poster is What's new's headline, sentence and action for the offer and the install. */
export function poster(o: AppUpdate, i: Install, canInstall: boolean): Poster {
  const v = minor(o.version ?? "");
  const have = o.current;
  if (i.phase === "failed") {
    return {
      headline: "Update stopped",
      sentence: `${i.error ? i.error.replace(/\.?$/, ".") + " " : ""}You're still on ${have}.`,
      act: "retry",
      status: "",
      done: 1,
    };
  }
  if (i.phase === "ready") {
    return {
      headline: `${v} is ready`,
      sentence: "Displacer restarts to finish. Your services keep running.",
      act: "restart",
      status: "",
      done: 1,
    };
  }
  if (busy(i.phase)) {
    return {
      headline: `Getting ${v}`,
      sentence: "It downloads in the background. Keep working.",
      act: "none",
      status: pct(i.progress),
      done: i.phase === "downloading" ? i.progress : 1,
    };
  }
  const minors = (o.notes ?? []).map((n) => n.version).reverse();
  const brings = minors.length > 1 ? `everything from ${list(minors)}` : `what's new in ${v}`;
  return {
    headline: `${v} is out`,
    sentence: `You have ${have}. This update brings ${brings}.`,
    act: canInstall ? "update" : "none",
    status: canInstall ? "Your services keep running while it installs." : "Update from the Displacer app.",
    done: 1,
  };
}

/** list joins words as "a, b and c". */
export function list(xs: string[]): string {
  return xs.length < 2 ? (xs[0] ?? "") : `${xs.slice(0, -1).join(", ")} and ${xs[xs.length - 1]}`;
}

/** since says how long ago ms milliseconds is: "just now", "12 min ago", "3 h ago", "2 days ago". */
export function since(ms: number): string {
  const m = Math.floor(ms / 60000);
  if (m < 1) return "just now";
  if (m < 60) return `${m} min ago`;
  const h = Math.floor(m / 60);
  if (h < 48) return `${h} h ago`;
  return `${Math.floor(h / 24)} days ago`;
}

/** paragraphs splits a note's body at its blank lines. */
export const paragraphs = (body: string): string[] =>
  body
    .split(/\n\s*\n/)
    .map((p) => p.trim())
    .filter((p) => p !== "");

/** Disc is the afterimage as two paths: the printed dots and the faint trace. */
export interface Disc {
  box: [number, number, number, number];
  on: string;
  trace: string;
}

/**
 * disc is shared/draw.js's ringsDisc, dot for dot, printed from its dense
 * right side up to done (0 to 1). The rest stays a trace of smaller dots,
 * which the stylesheet draws faint.
 */
export function disc(rings: number, done: number): Disc {
  let on = "";
  let trace = "";
  const share = (x: number) => (rings - x) / (2 * rings);
  const put = (x: number, y: number, r: number) => {
    if (share(x) <= done) on += htDot(x, y, r);
    else trace += htDot(x, y, r * 0.75);
  };
  put(0, 0, HT_SIZES[2]);
  for (let ring = 1; ring <= rings; ring++) {
    const n = 6 * ring;
    for (let k = 0; k < n; k++) {
      const t = (k * 2 * Math.PI) / n;
      const x = ring * Math.cos(t);
      put(x, ring * Math.sin(t), HT_SIZES[Math.min(5, Math.max(0, Math.floor(share(x) * 6)))] ?? HT_SIZES[5]);
    }
  }
  const m = rings + 0.5;
  return { box: [-m, -m, 2 * m, 2 * m], on, trace };
}
