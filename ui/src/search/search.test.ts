import { describe, expect, it } from "vitest";
import type { ServiceStatus, Status } from "../api/gen/controller";
import type { Info, Stats } from "../api/gen/daemon";
import { imageName, items, liveText } from "./items";
import { find, score } from "./rank";

const svc = (service: string, placement: string, more: Partial<ServiceStatus> = {}) =>
  ({
    service,
    placement,
    state: "running",
    forked: false,
    ports: [5432],
    image: "library/postgres:16",
    ...more,
  }) as ServiceStatus;

const info: Info = {
  node: "laptop",
  pid: 1,
  agents: [
    { name: "devbox", addr: "", connected: true, path: "p2p" },
    { name: "pg", addr: "", connected: false },
  ],
  projects: [
    { name: "shop", project: "shop", instance: "base", dir: "", file: "", state: "up" },
    { name: "shop.feat-x", project: "shop", instance: "feat-x", branch: "feat-x", dir: "", file: "", state: "up" },
  ],
};
const statuses: Record<string, Status> = {
  shop: { services: [svc("db", "laptop"), svc("api", "devbox", { ports: [] })] } as unknown as Status,
  "shop.feat-x": {
    services: [svc("db", "devbox", { forked: true }), svc("api", "devbox", { changed: "2 files" })],
  } as unknown as Status,
};
const GB = 1 << 30;
const stats = {
  seq: 1,
  every: 0,
  machines: [
    { name: "laptop", samples: [{ memTotal: 16 * GB, memUsed: 15 * GB, cpus: 8, cpuPercent: 50 }] },
    { name: "devbox", samples: [{ memTotal: 32 * GB, memUsed: 8 * GB, cpus: 4, cpuPercent: 25 }] },
  ],
} as unknown as Stats;
const x = items({ info, statuses, stats, pins: [] });

describe("items", () => {
  it("lists a base's services and a worktree's own copies", () => {
    expect(x.services.map((s) => s.key)).toEqual(["service:shop/db", "service:shop/api", "service:shop.feat-x/db"]);
    const db = x.services[0]!;
    expect(db).toMatchObject({
      nodeName: "This Mac",
      image: "postgres",
      addr: "db:5432",
      owners: ["feat-x"],
      usedBy: ["main"],
    });
    expect(x.services[1]?.usedBy).toEqual(["main", "feat-x"]);
  });

  it("orders machines up first, most memory free first", () => {
    expect(x.machines.map((m) => [m.node, m.link, m.down, m.low])).toEqual([
      ["devbox", "p2p", false, false],
      ["laptop", "local", false, true],
      ["pg", "unreachable", true, false],
    ]);
    expect(x.machines[0]?.memFree).toBe(24);
  });

  it("suggests an own copy of a changed service", () => {
    expect(x.suggested[0]).toMatchObject({ key: "fork:shop.feat-x/api", fork: { id: "shop.feat-x", service: "api" } });
  });

  it("takes Go's null for an empty list", () => {
    const empty = { services: null } as unknown as Status;
    const bare = { ...stats, machines: [{ name: "devbox", samples: null }] } as unknown as Stats;
    const y = items({ info, statuses: { shop: empty, "shop.feat-x": empty }, stats: bare, pins: [] });
    expect(y.services).toEqual([]);
    expect(y.machines[0]?.memTotal).toBe(0);
  });

  it("names images and live work", () => {
    expect(imageName("ghcr.io/acme/api:1.2")).toBe("api");
    expect(liveText({ services: [svc("db", "x", { busy: "moving to devbox" })] } as unknown as Status)).toBe(
      "moving db → devbox",
    );
  });
});

describe("find", () => {
  it.each([
    { name: "db", text: "", word: "db", want: 100, why: "equal" },
    { name: "dbx", text: "", word: "db", want: 80, why: "a prefix" },
    { name: "feat-db", text: "", word: "db", want: 60, why: "the start of a part" },
    { name: "ndb", text: "", word: "db", want: 40, why: "inside" },
    { name: "api", text: "postgres", word: "post", want: 10, why: "only in its other words" },
    { name: "api", text: "", word: "db", want: 0, why: "missing" },
  ])("scores $name for $word as $want ($why)", ({ name, text, word, want }) => {
    expect(score({ name, text }, [word])).toBe(want);
  });

  it("shows recent, suggested and go to before anything is typed", () => {
    const r = find("", x, ["machine:devbox"]);
    expect(r.groups.map((g) => g.title)).toEqual(["Recent", "Suggested", "Go to"]);
  });

  it("puts the closest kind first and offers actions on a service", () => {
    const r = find("db", x, []);
    expect(r.mode).toBe("find");
    expect(r.groups[0]).toMatchObject({ title: "Services", count: 2 });
    expect(r.groups.at(-1)?.rows.map((row) => row.act)).toEqual(["move", "logs"]);
  });

  it("moves a service to the machines it could go to", () => {
    const r = find("move db to", x, []);
    expect(r.mode).toBe("move");
    expect(r.service?.key).toBe("service:shop/db");
    expect(r.groups[0]?.rows.map((row) => (row.item?.kind === "machine" ? row.item.node : ""))).toEqual(["devbox"]);
  });

  it("offers Activity when nothing matches", () => {
    expect(find("zzz", x, [])).toMatchObject({ mode: "none", groups: [{ rows: [{ act: "look", query: "zzz" }] }] });
  });
});
