import { describe, expect, it } from "vitest";
import type { ProjectRow } from "../api/gen/daemon";
import { bytes, cpus, keeps, since, sorted } from "./rows";

const row = (name: string, o: Partial<ProjectRow> = {}): ProjectRow => ({
  name,
  id: name,
  health: "up",
  failed: 0,
  advice: 0,
  worktrees: 0,
  worktreesUp: 0,
  services: 1,
  servicesUp: 1,
  machines: [],
  cpu: 0,
  memUsed: 0,
  measured: false,
  ...o,
});

describe("sorted", () => {
  it("puts problems first, then advice, then the most recent", () => {
    const rows = [
      row("quiet"),
      row("recent", { last: "2026-12-13T10:00:00Z" }),
      row("older", { last: "2026-12-13T09:00:00Z" }),
      row("advised", { advice: 2 }),
      row("broken", { health: "problem", failed: 1 }),
    ];
    expect(sorted(rows).map((r) => r.name)).toEqual(["broken", "advised", "recent", "older", "quiet"]);
  });
});

describe("keeps", () => {
  it.each([
    ["failed", row("a", { failed: 2 }), true],
    ["failed", row("a"), false],
    ["advice", row("a", { advice: 1 }), true],
    ["worktrees", row("a", { worktrees: 3 }), false],
    ["worktrees", row("a", { worktreesUp: 1 }), true],
    ["running", row("a", { servicesUp: 0 }), false],
    ["", row("a", { servicesUp: 0 }), true],
  ] as const)("%s", (f, r, want) => {
    expect(keeps(f, r)).toBe(want);
  });
});

describe("figures", () => {
  it("reads CPUs, memory and ages", () => {
    expect([cpus(0), cpus(0.425), cpus(3.14), cpus(12.4)]).toEqual(["0", "0.42", "3.1", "12"]);
    expect([bytes(640 * (1 << 20)), bytes(6.3 * (1 << 30)), bytes(41.6 * (1 << 30))]).toEqual([
      "640 MB",
      "6.3 GB",
      "42 GB",
    ]);
    const now = Date.parse("2026-12-13T10:00:00Z");
    expect(since(undefined, now)).toBe("");
    expect(since("2026-12-13T09:59:20Z", now)).toBe("40s");
    expect(since("2026-12-13T09:48:00Z", now)).toBe("12m");
    expect(since("2026-12-13T07:00:00Z", now)).toBe("3h");
    expect(since("2026-12-11T09:00:00Z", now)).toBe("2d");
  });
});
