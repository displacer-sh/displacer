import { describe, expect, it } from "vitest";
import type { AgentInfo } from "../api/gen/daemon";
import { hubOf, shortFP } from "./hub";
import { tilde, upFor } from "./store.svelte";

describe("upFor", () => {
  it.each([
    { ms: -5_000, want: "0 s" },
    { ms: 40_000, want: "40 s" },
    { ms: 12 * 60_000, want: "12 min" },
    { ms: 5 * 3_600_000, want: "5 h" },
    { ms: 5 * 3_600_000 + 20 * 60_000, want: "5 h 20 min" },
    { ms: 3 * 86_400_000, want: "3 days" },
  ])("$ms ms is $want", ({ ms, want }) => {
    expect(upFor(ms)).toBe(want);
  });
});

describe("tilde", () => {
  it.each([
    { path: "/Users/alice/src/shop", want: "~/src/shop" },
    { path: "/Users/alice", want: "~" },
    { path: "/opt/displacer", want: "/opt/displacer" },
    { path: undefined, want: "" },
  ])("$path is $want", ({ path, want }) => {
    expect(tilde(path)).toBe(want);
  });
});

describe("shortFP", () => {
  it.each([
    { fp: "SHA256:abcdefghijklmnop", want: "abcd…mnop" },
    { fp: "SHA256:short", want: "short" },
    { fp: undefined, want: "" },
  ])("$fp is $want", ({ fp, want }) => {
    expect(shortFP(fp)).toBe(want);
  });
});

describe("hubOf", () => {
  const agent = (name: string, more: Partial<AgentInfo> = {}): AgentInfo => ({
    name,
    addr: "",
    connected: true,
    ...more,
  });

  it("is undefined without a hub", () => {
    expect(hubOf([agent("devbox")])).toBeUndefined();
  });

  it("names the hub and lists each machine's link, unreachable first", () => {
    const h = hubOf([
      agent("hub.example.com (hub)", { addr: "hub.example.com:7600" }),
      agent("devbox", { path: "direct" }),
      agent("pg", { via: "hub.example.com" }),
      agent("gpu", { path: "p2p" }),
      agent("old", { connected: false }),
    ]);
    expect(h).toMatchObject({ name: "hub.example.com", addr: "hub.example.com:7600", up: true });
    expect(h?.links.map((l) => [l.name, l.path])).toEqual([
      ["old", "unreachable"],
      ["gpu", "p2p"],
      ["pg", "relay through hub.example.com"],
      ["devbox", "direct"],
    ]);
  });
});
