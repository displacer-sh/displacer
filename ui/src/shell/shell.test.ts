import { describe, expect, it } from "vitest";
import type { Status } from "../api/gen/controller";
import type { Info } from "../api/gen/daemon";
import { command, type KeyLike } from "./keys";
import { side } from "./side";
import { place } from "./views";

const info: Info = {
  node: "laptop",
  host: "apple",
  pid: 1,
  agents: [
    { name: "devbox", addr: "", connected: true, host: "hetzner" },
    { name: "pg", addr: "", connected: false },
    { name: "hub (hub)", addr: "", connected: false },
  ],
  projects: [
    { name: "shop.feat-x", project: "shop", instance: "feat-x", dir: "", file: "", state: "up" },
    { name: "shop", project: "shop", instance: "base", dir: "", file: "", state: "up" },
    { name: "blog", project: "blog", instance: "base", dir: "", file: "", state: "up" },
    { name: "api", project: "api", instance: "base", dir: "", file: "", state: "up" },
  ],
};

const moving = { services: [{ service: "db", busy: "moving to devbox" }] } as unknown as Status;

describe("place", () => {
  it.each([
    ["/", "overview", "", ""],
    ["/machines", "machines", "", ""],
    ["/machines/add", "add-machine", "", ""],
    ["/machines/dev%20box", "machine", "", "dev box"],
    ["/p/shop.feat-x", "project", "shop.feat-x", ""],
    ["/p/shop/map?service=db", "map", "shop", ""],
    ["/p/shop/activity", "activity", "shop", ""],
    ["/activity", "activity", "", ""],
    ["/settings/team", "team", "", ""],
    ["/nowhere", "missing", "", ""],
  ])("%s is the %s view", (path, view, project, machine) => {
    expect(place(path)).toMatchObject({ view, project, machine });
  });
});

describe("side", () => {
  const d = side({
    place: place("/p/shop.feat-x/map"),
    info,
    statuses: { shop: moving },
    attention: [{ kind: "instance", subject: "blog", instance: "blog", what: "db exited" }],
    live: { state: "live", work: [{ instance: "shop.feat-x", doing: "moving" }], problems: 1 },
    pins: ["api"],
    team: { name: "acme", identity: "alice@example.com", personal: false } as never,
  });

  it("counts machines down without the hub, and projects with problems", () => {
    expect(d.machinesDown).toBe(1);
    expect(d.attention).toBe(2);
    expect(d.team).toMatchObject({ name: "acme", personal: false, hasHub: true, hubDown: true });
    expect(d.user).toBe("alice");
  });

  it("lists the machines that are down or have work landing", () => {
    expect(d.machines.map((m) => [m.id, m.live, m.down])).toEqual([
      ["devbox", true, false],
      ["pg", false, true],
    ]);
  });

  it("puts pinned projects first, then live, failing and open ones in the daemon's order", () => {
    expect(d.pinned.map((p) => p.name)).toEqual(["api"]);
    expect(d.active.map((p) => [p.name, p.live, p.bad, p.mapOn])).toEqual([
      ["shop", true, false, true],
      ["blog", false, true, false],
    ]);
    expect(d.active[0]?.id).toBe("shop");
    expect(d.all).toBe(3);
  });

  it("opens a project's Activity and Map on its own page", () => {
    const on = side({ place: place("/p/api"), info, pins: ["api"] });
    expect(on.pinned[0]).toMatchObject({ name: "api", open: true, activityOn: false, mapOn: false });
  });

  it.each([
    [true, true],
    [false, false],
  ])("works solo as the daemon says (personal %s)", (personal, want) => {
    const t = side({ place: place("/"), info, team: { name: "acme", people: 1, personal } as never });
    expect(t.team.personal).toBe(want);
  });

  it("is empty before the daemon answers", () => {
    expect(side({ place: place("/") })).toMatchObject({ all: 0, machines: [], team: { personal: true } });
  });
});

describe("command", () => {
  const k = (key: string, mods: Partial<KeyLike> = {}): KeyLike => ({
    key,
    metaKey: true,
    ctrlKey: false,
    shiftKey: false,
    altKey: false,
    ...mods,
  });
  it.each([
    [k("1"), "", { go: "/" }],
    [k("2"), "", { go: "/machines" }],
    [k("3"), "", { go: "/projects" }],
    [k("k"), "", { do: "search" }],
    [k(","), "", { go: "/settings" }],
    [k("["), "", { do: "back" }],
    [k("A", { shiftKey: true }), "shop.x", { go: "/p/shop.x/activity" }],
    [k("A", { shiftKey: true }), "", { go: "/activity" }],
    [k("M", { shiftKey: true }), "shop", { go: "/p/shop/map" }],
    [k("M", { shiftKey: true }), "", undefined],
    [k("s", { ctrlKey: true }), "", { do: "sidebar" }],
    [k("1", { metaKey: false }), "", undefined],
    [k("1", { altKey: true }), "", undefined],
  ])("%o with project %j asks for %o", (ev, project, want) => {
    expect(command(ev, project)).toEqual(want);
  });
});
