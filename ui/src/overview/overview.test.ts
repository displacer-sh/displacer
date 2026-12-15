import { describe, expect, it } from "vitest";
import type { ServiceStatus, Status } from "../api/gen/controller";
import type { AgentInfo, Info, ProjectInfo, Problem, Stats } from "../api/gen/daemon";
import type { MachineStats } from "../api/gen/wire";
import { agentMark } from "./agents";
import { problemRows } from "./attention";
import { cells, clock, duration, num, plural } from "./format";
import { capacity, machineRows, machines } from "./machines";
import { overview } from "./overview";
import { projectRows, workRows } from "./projects";
import { links, stopped, tiles } from "./tiles";

const GB = 1 << 30;
const NOW = Date.parse("2026-12-13T12:00:00Z");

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
const status = (id: string, services: ServiceStatus[], base = ""): Status =>
  ({
    project: id,
    state: "up",
    instance: "",
    id,
    base,
    dir: "",
    composeFile: "",
    localNode: "laptop",
    nodes: [],
    services,
  }) as Status;
const proj = (name: string, x: Partial<ProjectInfo> = {}): ProjectInfo => {
  const [project, inst] = name.split(".");
  return { name, project: project!, instance: inst ?? "base", dir: "", file: "", state: "up", ...x };
};
const agent = (name: string, x: Partial<AgentInfo> = {}): AgentInfo => ({
  name,
  addr: "",
  connected: true,
  path: "p2p",
  ...x,
});
const sample = (cpus: number, pct: number, used: number, total: number, containers: number): MachineStats => ({
  time: "",
  cpus,
  cpuPercent: pct,
  memUsed: used * GB,
  memTotal: total * GB,
  diskUsed: 0,
  netRx: 0,
  netTx: 0,
  containers,
});

/**
 * world is This Mac and two servers (one relayed, one down) and the hub,
 * with shop, a worktree of it that has its own api and a coding agent, and
 * blog.
 */
function world() {
  const info: Info = {
    node: "laptop",
    host: "apple",
    pid: 1,
    agents: [
      agent("box", { host: "hetzner", path: "relay" }),
      agent("far", { host: "aws", connected: false, path: "", downSince: "2026-12-13T11:42:00Z" }),
      agent("hub (hub)"),
    ],
    projects: [
      proj("shop"),
      proj("shop.feat-x", { branch: "feat/x" }),
      proj("shop.old", { state: "down" }),
      proj("blog"),
    ],
    codingAgents: [
      { id: 1, client: "claude-code", dir: "", since: "2026-12-13T11:48:00Z", instance: "shop.feat-x" },
      { id: 2, client: "something-new", title: "Robo", dir: "", since: "2026-12-13T10:30:00Z", instance: "blog" },
      { id: 3, client: "cursor", dir: "", since: "2026-12-13T11:00:00Z" },
    ],
  };
  const statuses: Record<string, Status> = {
    shop: status("shop", [svc("web", "laptop"), svc("api", "box"), svc("db", "far", { state: "exited" })]),
    "shop.feat-x": status(
      "shop.feat-x",
      [svc("web", "laptop"), svc("api", "laptop", { forked: true, busy: "rebuilding" })],
      "shop",
    ),
    "shop.old": status("shop.old", [], "shop"),
    blog: status("blog", [svc("app", "laptop"), svc("q", "box", { state: "exited", busy: "starting" })]),
  };
  const stats: Stats = {
    seq: 1,
    every: 0,
    machines: [
      { name: "laptop", samples: [sample(8, 25, 6, 12, 3)] },
      { name: "box", samples: [sample(16, 50, 32, 64, 9)] },
      { name: "far", samples: null as unknown as MachineStats[], error: "unreachable" },
    ],
  };
  return { info, statuses, stats };
}

describe("format", () => {
  it.each([
    [0, "0"],
    [7.06, "7.1"],
    [9.96, "10"],
    [28.4, "28"],
  ])("num(%s) is %s", (v, want) => expect(num(v)).toBe(want));
  it("says plurals, durations and clock times", () => {
    expect(plural(1, "machine")).toBe("1 machine");
    expect(plural(3, "machine")).toBe("3 machines");
    expect(duration(20_000)).toBe("1 min");
    expect(duration(64 * 60_000)).toBe("1 h 04");
    expect(clock(undefined)).toBe("");
    expect(clock("0001-01-01T00:00:00Z")).toBe("");
    expect(clock(new Date(2026, 11, 7, 9, 5).toISOString())).toBe("09:05");
  });
  it("draws ten worktree cells at most, the active ones filled", () => {
    const c = cells(2, 12);
    expect(c.cells).toHaveLength(10);
    expect(c.cells.filter((x) => x.on)).toHaveLength(2);
    expect(c.width).toBeCloseTo(5 + 9 * 8.6 + 5);
    expect(cells(0, 0).cells).toEqual([]);
  });
});

describe("agentMark", () => {
  it.each([
    [{ client: "claude-code" }, "claude", "Claude Code"],
    [{ client: "codex-mcp-client" }, "", "Codex"],
    [{ client: "x", title: "Zed" }, "zedindustries", "Zed"],
    [{ client: "lazy-tool" }, "", "lazy-tool"], // "zed" isn't a whole word here
    [{ client: "something", title: "Robo" }, "", "Robo"],
  ])("%o is %s %s", (a, slug, name) => expect(agentMark(a)).toEqual({ slug, name }));
});

describe("machines", () => {
  it("lists this Mac then the servers, without the hub, with what runs there", () => {
    const { info, statuses, stats } = world();
    const ms = machines(info, statuses, stats);
    expect(ms.map((m) => [m.name, m.link, m.down, m.services])).toEqual([
      ["This Mac", "local", false, 3], // shop's web, the worktree's own api, blog' app
      ["box", "relayed", false, 2],
      ["far", "unreachable", true, 1],
    ]);
    expect(ms[2]!.sample).toBeUndefined();
    expect(machineRows(ms).map((r) => [r.link, r.cores, r.containers])).toEqual([
      ["this Mac", "8 · 12 GB", 3],
      ["relayed", "16 · 64 GB", 9],
      ["unreachable", "", 1],
    ]);
  });

  it("adds up capacity over the machines with a sample, most free first", () => {
    const { info, statuses, stats } = world();
    const [cpu, mem] = capacity(machines(info, statuses, stats));
    expect(cpu!.free).toBe(6 + 8);
    expect(cpu!.total).toBe(24);
    expect(cpu!.rows.map((r) => r.name)).toEqual(["box", "This Mac"]);
    expect(mem!.free).toBe(6 + 32);
    expect(mem!.used).toBeCloseTo((38 / 76) * 100);
    expect(capacity(machines(info, statuses))).toEqual([]);
  });
});

describe("tiles", () => {
  it("counts machines, containers, worktrees and links", () => {
    const { info, statuses, stats } = world();
    const ms = machines(info, statuses, stats);
    const [m, c, w, l] = tiles(info, statuses, ms);
    expect([m!.num, m!.of, m!.cap]).toEqual([2, 3, [{ text: "far", tone: "ko", icon: "alert" }]]);
    expect(m!.bar.map((s) => s.cls)).toEqual(["ok", "ok", "ko"]);
    // shop's web and api, blog' app; the worktree's api is rebuilding, db stopped
    expect(c!.num).toBe(4);
    expect(stopped(info, statuses)).toBe(1);
    expect(c!.cap).toEqual([{ text: "1 stopped", tone: "ko", icon: "alert" }]);
    expect([w!.num, w!.of, w!.cap]).toEqual([1, 2, [{ text: "1 own copy", icon: "own-copy" }]]);
    expect([l!.num, l!.of, l!.cap]).toEqual([1, 2, [{ text: "1 no link", tone: "ko", icon: "alert" }]]);
  });

  it("says the links' kinds when every server is reached", () => {
    const { info, statuses } = world();
    info.agents[1]!.connected = true;
    info.agents[1]!.path = "p2p";
    const t = links(machines(info, statuses));
    expect(t.cap).toEqual([{ text: "1 relayed", wide: "1 p2p · " }]);
    expect(t.bar.map((s) => s.cls)).toEqual(["mid", ""]);
  });

  it("names this Mac alone, and has no Links tile", () => {
    const { info, statuses } = world();
    info.agents = null as unknown as AgentInfo[];
    const ts = tiles(info, statuses, machines(info, statuses));
    expect(ts.map((t) => t.label)).toEqual(["Machines", "Containers", "Worktrees"]);
    expect([ts[0]!.of, ts[0]!.cap]).toEqual([undefined, [{ text: "This Mac", host: "apple" }]]);
  });
});

describe("projects and work", () => {
  it("rows each project, working ones first", () => {
    const { info, statuses } = world();
    const rows = projectRows(info, statuses, ["blog"]);
    expect(rows.map((r) => r.name)).toEqual(["shop", "blog"]);
    const [shop, blog] = rows;
    expect(shop).toMatchObject({
      id: "shop",
      href: "/p/shop/map",
      live: true,
      active: 1,
      total: 2,
      running: 3,
      pinned: false,
    });
    expect(shop!.agents).toEqual([{ slug: "claude", name: "Claude Code" }]);
    expect(shop!.hosts.map((h) => h.name)).toEqual(["This Mac", "box", "far"]);
    expect(blog).toMatchObject({ live: true, running: 1, pinned: true });
  });

  it("lists agents at work in the table's order, and moves the newest live one", () => {
    const { info, statuses } = world();
    const order = projectRows(info, statuses, []);
    const w = workRows(info, statuses, order, NOW);
    expect(w.map((r) => [r.branch, r.live, r.anim, r.since, r.href])).toEqual([
      ["feat/x", "rebuilding api", true, "12 min", "/p/shop/activity"],
      ["main", "starting q", false, "1 h 30", "/p/blog/activity"],
    ]);
  });

  it("folds agents of one kind in one checkout into a row that says what they asked for", () => {
    const { info } = world();
    const shop = (id: number, since: string, doing?: string) => ({
      id,
      client: "claude-code",
      dir: "",
      since,
      instance: "shop.feat-x",
      doing,
    });
    info.codingAgents = [
      shop(1, "2026-12-13T11:48:00Z", "editing api"),
      shop(2, "2026-12-13T11:20:00Z"),
      shop(3, "2026-12-13T11:50:00Z", "running its branch"),
    ];
    const w = workRows(info, {}, [], NOW);
    expect(w.map((r) => [r.n, r.branch, r.live, r.busy, r.anim, r.since])).toEqual([
      [3, "feat/x", "editing api · running its branch", false, false, "40 min"],
    ]);
  });
});

describe("attention", () => {
  it("says each problem in a line, machines with their mark", () => {
    const { info, statuses, stats } = world();
    const ms = machines(info, statuses, stats);
    const problems: Problem[] = [
      { kind: "machine", subject: "far", what: "unreachable", services: 4, since: "2026-12-13T11:42:00Z" },
      { kind: "instance", subject: "shop", instance: "shop", what: "db down", down: ["db"] },
      { kind: "instance", subject: "shop", instance: "shop.feat-x", branch: "feat/x", what: "api exited 1" },
      { kind: "docker", subject: "laptop", what: "Docker isn't reachable" },
    ];
    expect(problemRows(problems, ms).map((p) => [p.machine, p.host, p.subject, p.branch, p.what, p.href])).toEqual([
      [true, "aws", "far", "", "unreachable · 4 services", "/machines/far"],
      [false, "", "shop", "main", "db down", "/p/shop/map"],
      [false, "", "shop", "feat/x", "api exited 1", "/p/shop.feat-x/activity"],
      [true, "apple", "This Mac", "", "Docker isn't reachable", "/machines/laptop"],
    ]);
  });
});

describe("overview", () => {
  it("is its empty state with no project, and solo with this Mac alone", () => {
    const none = overview({
      info: {
        node: "laptop",
        pid: 1,
        agents: null as unknown as AgentInfo[],
        projects: null as unknown as ProjectInfo[],
      },
      statuses: {},
      pins: [],
      now: NOW,
    });
    expect(none.none).toBe(true);
    expect(none.solo).toBe(true);
    const { info, statuses, stats } = world();
    const d = overview({ info, statuses, stats, attention: [], pins: [], now: NOW });
    expect([d.none, d.solo, d.all, d.quiet.length, d.capMachines]).toEqual([false, false, 2, 0, 2]);
  });

  it("puts the projects past the table's seven in Quiet", () => {
    const info: Info = { node: "laptop", pid: 1, agents: [], projects: "abcdefghi".split("").map((n) => proj(n)) };
    const d = overview({ info, statuses: {}, pins: [], now: NOW });
    expect(d.projects).toHaveLength(7);
    expect(d.quiet.map((p) => p.name)).toEqual(["h", "i"]);
  });
});
