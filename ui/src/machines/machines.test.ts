import { describe, expect, it } from "vitest";
import type { ServiceStatus, Status } from "../api/gen/controller";
import type { AgentInfo, Info, TeamView } from "../api/gen/daemon";
import type { MachineStats } from "../api/gen/wire";
import { drained, updated } from "./actions";
import { shortPrint } from "./detail";
import { cellOrder, glyphCells, glyphCounts } from "./glyph";
import { afterimage, SIZES } from "./halftone";
import { cards, gbShort, page, pctShort, segFits, updateOf, versionOf, type In } from "./model";

const GB = 1 << 30;

const svc = (service: string, placement: string, x: Partial<ServiceStatus> = {}): ServiceStatus => ({
  service,
  placement,
  node: placement,
  state: "running",
  proxy: "-",
  build: false,
  bindMounts: false,
  forked: false,
  ...x,
});
const status = (id: string, project: string, services: ServiceStatus[], base = ""): Status =>
  ({
    project,
    id,
    base,
    services,
    state: "up",
    instance: "",
    dir: "",
    composeFile: "",
    localNode: "laptop",
    nodes: [],
  }) as Status;
const agent = (name: string, x: Partial<AgentInfo> = {}): AgentInfo => ({ name, addr: "", connected: true, ...x });
const sample = (memUsed: number, memTotal: number, cpu = 10): MachineStats =>
  ({ cpuPercent: cpu, memUsed: memUsed * GB, memTotal: memTotal * GB }) as MachineStats;

function world(agents: AgentInfo[], statuses: Status[] = [], stats: [string, MachineStats][] = []): In {
  return {
    info: {
      node: "laptop",
      agents,
      projects: statuses.map((s) => ({ name: s.id })),
    } as unknown as Info,
    statuses: Object.fromEntries(statuses.map((s) => [s.id, s])),
    stats: { machines: stats.map(([name, s]) => ({ name, samples: [s] })) } as unknown as In["stats"],
    records: [],
    marks: {},
    team: { name: "acme", people: 3, build: "0.9.3" } as unknown as In["team"],
  };
}

describe("versionOf", () => {
  it.each([
    ["unknown before it connects", {}, { text: "", state: "", note: "" }],
    [
      "ok hides its note",
      { build: "0.9.3", compat: { state: "ok", note: "fits" } },
      { text: "0.9.3", state: "ok", note: "" },
    ],
    [
      "older says why",
      { build: "0.8.4", compat: { state: "older", note: "lacks drain" } },
      { text: "0.8.4", state: "older", note: "lacks drain" },
    ],
    [
      "legacy is named so",
      { legacy: true, compat: { state: "older", note: "before versions" } },
      { text: "legacy", state: "older", note: "before versions" },
    ],
  ])("%s", (_, a, want) => {
    expect(versionOf(a as Parameters<typeof versionOf>[0])).toEqual(want);
  });
});

describe("cards", () => {
  it("puts this Mac first with the team's build, and leaves the hub out", () => {
    const cs = cards(world([agent("devbox", { path: "p2p" }), agent("hub.acme.dev (hub)")]));
    expect(cs.map((c) => c.name)).toEqual(["This Mac", "devbox"]);
    expect(cs[0]!.version.text).toBe("0.9.3");
    expect(cs[0]!.link).toBe("local");
    expect(cs[1]!.link).toBe("p2p");
  });

  it("shows an incompatible build as down", () => {
    const [, c] = cards(
      world([agent("old", { compat: { state: "incompatible", note: "protocol 0" } } as Partial<AgentInfo>)]),
    );
    expect(c!.refused).toBe(true);
    expect(c!.down).toBe(true);
    expect(c!.link).toBe("");
  });

  it("tells unreachable, connecting and relayed apart", () => {
    const cs = cards(
      world([
        agent("gone", { connected: false }),
        agent("new", { connected: false, connecting: true }),
        agent("far", { path: "relay via hub" }),
      ]),
    );
    expect(cs.slice(1).map((c) => [c.down, c.wait, c.relayed, c.link])).toEqual([
      [true, false, false, ""],
      [false, true, false, ""],
      [false, false, true, "relayed"],
    ]);
  });

  it("groups a base's services and a worktree's own by machine and project", () => {
    const base = status("shop", "shop", [svc("web", "devbox"), svc("db", "devbox"), svc("api", "laptop")]);
    const wt = status("shop@feat", "shop", [svc("web", "devbox", { forked: true }), svc("db", "devbox")], "shop");
    const [mac, dev] = cards(world([agent("devbox")], [base, wt]));
    expect(mac!.containers).toBe(1);
    expect(dev!.containers).toBe(3);
    expect(dev!.groups).toHaveLength(1);
    expect(dev!.groups[0]!.marks.map((m) => m.title)).toEqual(["web", "db"]);
  });
});

describe("page", () => {
  it("is the empty state with this Mac alone", () => {
    const p = page(world([]));
    expect(p.solo).toBe(true);
    expect(p.cards).toHaveLength(1);
  });

  it("sums the tiles and splits memory by machine", () => {
    const p = page(
      world(
        [agent("devbox"), agent("gone", { connected: false })],
        [],
        [
          ["laptop", sample(4, 16)],
          ["devbox", sample(8, 32)],
        ],
      ),
    );
    expect(p.solo).toBe(false);
    expect([p.tiles.up, p.tiles.of]).toEqual([2, 3]);
    expect(p.tiles.pips).toEqual(["up", "up", "dn"]);
    expect([p.tiles.memUsed, p.tiles.memOf]).toEqual(["12", "48"]);
    expect(p.tiles.segs.map((s) => s.flex)).toEqual([4, 8, 36]);
    expect(p.next.map((n) => n.title)).toEqual(["Add a hub"]);
  });

  it.each([
    [true, "/settings?section=network"],
    [false, "/settings/team"],
  ])("offers no team when solo, and the hub where it lives (personal %s)", (solo, hubAt) => {
    const team = { name: "acme", people: 1, personal: solo, teams: true } as TeamView;
    const p = page({ ...world([]), team });
    expect(p.personal).toBe(solo);
    expect(p.next.map((n) => [n.title, n.href])).toEqual([["Add a hub", hubAt]]);
  });
});

describe("format", () => {
  it.each([
    ["ab:CD:12:34:56:78:9a:bc:de", "abcd 1234 5678 9abc"],
    ["", ""],
  ])("shortPrint(%s)", (fp, want) => expect(shortPrint(fp)).toBe(want));

  it("keeps a little in use visible", () => {
    expect([gbShort(0.01), gbShort(0), pctShort(0.2), pctShort(0), pctShort(41.6)]).toEqual([
      "<0.1",
      "0",
      "<1%",
      "0%",
      "42%",
    ]);
  });

  it("labels a memory segment only when its name fits", () => {
    expect(segFits("hetzner-1", 0.5)).toBe(true);
    expect(segFits("hetzner-1", 0.1)).toBe(false);
  });

  it("says what a drain did", () => {
    expect(drained({ moved: null, failed: null } as never, "pg", "This Mac")).toEqual({
      ok: true,
      text: "Nothing of yours runs on pg",
    });
    const r = drained(
      { moved: [{}, {}], failed: [{ instance: "shop", service: "db", error: "no room" }] } as never,
      "pg",
      "This Mac",
    );
    expect(r.ok).toBe(false);
    expect(r.text).toBe("Moved 2 services from pg to This Mac. 1 service didn't move.");
    expect(r.notes).toEqual(["db of shop: no room"]);
  });
});

describe("drawing", () => {
  it("orders every glyph cell once, the centre first", () => {
    const cells = cellOrder();
    expect(cells).toHaveLength(glyphCells);
    expect(cells[0]!.map(Math.abs)).toEqual([0, 0]);
    expect(new Set(cells.map((c) => c.join())).size).toBe(glyphCells);
  });

  it("draws the afterimage the same way every time, in the six sizes", () => {
    const a = afterimage(4);
    expect(a).toEqual(afterimage(4));
    expect(a.d.match(/M/g)).toHaveLength(1 + 6 * (1 + 2 + 3 + 4));
    const radii = new Set([...a.d.matchAll(/a([\d.]+) /g)].map((m) => Number(m[1])));
    for (const r of radii) expect(SIZES).toContain(r);
  });
});

describe("updateOf", () => {
  const rel = (newer: boolean, offered = "0.9.3"): AgentInfo => ({
    name: "edge-fra",
    addr: "",
    connected: true,
    release: { offered, newer, checked: "" },
  });
  it.each([
    ["no newer release", rel(false), true, false, undefined],
    ["no release at all", { name: "edge-fra", addr: "", connected: true } as AgentInfo, true, false, undefined],
    ["an admin", rel(true), true, false, { to: "0.9.3", why: "" }],
    ["a member", rel(true), false, false, { to: "0.9.3", why: "Only the team's owners and admins update machines" }],
    ["a machine that is down", rel(true), true, true, { to: "0.9.3", why: "edge-fra has to be connected to update" }],
  ])("%s", (_, a, role, down, want) => {
    expect(updateOf(a, role, down, false)).toEqual(want);
  });
});

describe("updated", () => {
  it.each([
    ["current", { outcome: "current", from: "0.9.3" }, true, "edge-fra already runs 0.9.3"],
    ["updated", { outcome: "updated", from: "0.8.4", to: "0.9.3" }, true, "edge-fra runs 0.9.3"],
    [
      "rolledBack",
      { outcome: "rolledBack", from: "0.8.4", to: "0.9.3" },
      false,
      "edge-fra went back to 0.8.4: 0.9.3 didn't come up",
    ],
    [
      "refused",
      { outcome: "refused", from: "0.9.3", offered: "0.8.4", reason: "a downgrade" },
      false,
      "edge-fra won't take 0.8.4",
    ],
  ])("%s", (_, r, ok, text) => {
    const d = updated({ machine: "edge-fra", ...r }, "edge-fra");
    expect(d.ok).toBe(ok);
    expect(d.text).toBe(text);
  });
});

describe("glyphCounts", () => {
  it.each([
    ["a 1.9 GB server shows its 3 containers", 1.9, 3, { cells: 3, yours: 3 }],
    ["more containers than memory cells each get one", 12, 9, { cells: 9, yours: 9 }],
    ["memory cells beyond your containers stay", 12, 2, { cells: 6, yours: 2 }],
    ["an empty small machine still shows a cell", 0.5, 0, { cells: 1, yours: 0 }],
    ["never past the glyph", 512, 50, { cells: glyphCells, yours: glyphCells }],
  ])("%s", (_name, gb, yours, want) => {
    expect(glyphCounts(gb, yours)).toEqual(want);
  });
});
