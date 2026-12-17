import { describe, expect, it } from "vitest";
import type { MapView, MapWorktree } from "../api/gen/daemon";
import { DOT, FLASH_MS, dot, fieldOf, fnv, ground, landing, sparkAt } from "./field";
import { base, count, downFor, elsewhere, landings, movingTo, placed, second, shown, synced } from "./format";
import { PXU, RR, W, along, cxy, dpath, glide, hexpts, inPoly, legs, pairOf, px, type XY } from "./geom";
import { hash01, offsetPath } from "../../../shared/roads.js";

const wt = (over: Partial<MapWorktree>): MapWorktree => ({
  key: "feat-x",
  instance: "shop.feat-x",
  branch: "feat-x",
  hue: "wt1",
  own: 0,
  borrowed: 3,
  uses: [],
  ...over,
});

describe("downFor", () => {
  const now = Date.parse("2026-12-13T12:00:00Z");
  it.each([
    ["2026-12-13T11:59:20Z", "40 s"],
    ["2026-12-13T11:48:00Z", "12 min"],
    ["2026-12-13T10:00:00Z", "2 h"],
    ["2026-12-13T06:40:00Z", "5 h 20 min"],
    ["2026-12-10T12:00:00Z", "3 days"],
    [undefined, ""],
    ["nonsense", ""],
  ])("%s is %s", (iso, want) => expect(downFor(iso, now)).toBe(want));
});

describe("words", () => {
  it("counts in the singular for one", () => {
    expect(count(1, "container")).toBe("1 container");
    expect(count(3, "container")).toBe("3 containers");
    expect(count(2, "own copy", "own copies")).toBe("2 own copies");
  });
  it.each([
    [wt({ branch: "claude/xyz" }), "worktree · branch claude/xyz"],
    [wt({ dir: "/src/shop-feat-x/" }), "worktree · shop-feat-x"],
    [wt({}), "worktree"],
  ])("a worktree row's second line is %#: %s", (w, want) => expect(second(w)).toBe(want));
  it("takes a path's last part", () => expect(base("/a/b/c")).toBe("c"));
  it("reads a move from busy", () => {
    expect(movingTo("moving to devbox with its data")).toBe("devbox");
    expect(movingTo("rebuilding")).toBeNull();
  });
  it("says what a move and a sync did", () => {
    expect(placed({ service: "db", from: "laptop", to: "devbox", duration: "2s" }, "moved")).toBe(
      "db: moved laptop → devbox in 2s",
    );
    expect(placed({ service: "db", from: "", to: "devbox", duration: "" }, "forked")).toBe("db: forked on devbox");
    expect(synced({ duration: "" })).toBe("sync: nothing to do");
    expect(synced({ forked: ["api"], redeployed: ["web"], duration: "3s" })).toBe(
      "sync: forked api; redeployed web in 3s",
    );
  });
});

describe("shown", () => {
  const d = { worktrees: [wt({ key: "main", main: true }), wt({ key: "feat-x" })] };
  it("is the worktree the map's ID named", () => expect(shown({ ...d, shown: "feat-x" }, "main")).toBe("feat-x"));
  it("else the one shown last", () => expect(shown(d, "feat-x")).toBe("feat-x"));
  it("else main, when the last is gone and the daemon sent no worktrees", () =>
    expect(shown({ ...d, worktrees: null as unknown as MapWorktree[] }, "x")).toBe("main"));
});

type Placed = Pick<MapView, "layout" | "containers">;
const map = (hosts: Record<string, string>, busy: Record<string, string> = {}): Placed =>
  ({
    layout: { containers: Object.entries(hosts).map(([id, host]) => ({ id, host })) },
    containers: Object.fromEntries(Object.keys(hosts).map((id) => [id, { id, busy: busy[id] }])),
  }) as unknown as Placed;

describe("landings", () => {
  it("is a container that stands somewhere new and serves there", () => {
    expect(landings(map({ db: "laptop", api: "laptop" }), map({ db: "devbox", api: "laptop" }))).toEqual(["db"]);
  });
  it("waits while it is still on its way", () => {
    expect(landings(map({ db: "laptop" }), map({ db: "devbox" }, { db: "moving to devbox" }))).toEqual([]);
  });
  it("is when its move clears where it stood already", () => {
    expect(landings(map({ db: "devbox" }, { db: "moving to devbox" }), map({ db: "devbox" }))).toEqual(["db"]);
  });
  it("is nothing new or unchanged", () => {
    expect(landings(map({}), map({ db: "devbox" }))).toEqual([]);
    expect(landings(map({ db: "devbox" }), map({ db: "devbox" }))).toEqual([]);
  });
});

describe("elsewhere", () => {
  it("is the machines named but not drawn", () => {
    const d = {
      hosts: { a: { id: "a", name: "a" }, b: { id: "b", name: "b" } },
      layout: { hosts: [{ id: "a" }] },
    } as unknown as MapView;
    expect(elsewhere(d).map((h) => h.id)).toEqual(["b"]);
  });
});

describe("geometry", () => {
  it("puts cells and units on the same grid", () => {
    expect(cxy(2, 0)).toEqual([2 * W, 0]);
    expect(px([1, 0])[0]).toBeCloseTo(PXU);
    expect(PXU).toBeCloseTo(4 * W * Math.sqrt(3));
  });
  it("names a pair either way round", () => expect(pairOf("b", "a")).toBe(pairOf("a", "b")));
  it("finds points in a hexagon", () => {
    const h = hexpts(0, 0, 10);
    expect(inPoly(h, 0, 0)).toBe(true);
    expect(inPoly(h, 20, 0)).toBe(false);
  });
  it("drops straight runs and rounds corners", () => {
    const d = dpath([
      [0, 0],
      [10, 0],
      [20, 0],
      [20, 10],
    ]);
    expect(d.startsWith("M0.0 0.0L16.0 0.0Q20.0 0.0")).toBe(true);
    expect(dpath([[0, 0]])).toBe("");
  });
  it("walks along a glide", () => {
    const g = glide([
      [0, 0],
      [10, 0],
      [10, 10],
    ]);
    expect(g.L).toBe(20);
    expect(along(g, 15)).toEqual([10, 5]);
    expect(along(g, 99)).toEqual([10, 10]);
  });
  it("dots a band through the hub as two legs out from the hub", () => {
    const pts: XY[] = [
      [0, 0],
      [50, 50],
      [100, 0],
    ];
    expect(legs(pts, [50, 50])).toEqual([
      [
        [50, 50],
        [0, 0],
      ],
      [
        [50, 50],
        [100, 0],
      ],
    ]);
    expect(legs(pts, null)).toEqual([pts]);
    expect(legs(pts, [7, 7])).toEqual([pts]);
  });
});

describe("roads", () => {
  it("hashes as FNV-1a 64 with a zero after each part", () => {
    const h = hash01("a", "b");
    expect(h).toBeGreaterThanOrEqual(0);
    expect(h).toBeLessThan(1);
    expect(hash01("a", "b")).toBe(h);
    expect(hash01("ab")).not.toBe(h);
  });
  it("offsets a path sideways", () => {
    const p = offsetPath(
      [
        [0, 0],
        [10, 0],
      ],
      2,
    );
    expect(p[0]![1]).toBeCloseTo(2);
    expect(p[1]![1]).toBeCloseTo(2);
  });
});

describe("the field", () => {
  const sq: XY[] = [
    [0, 0],
    [100, 0],
    [100, 100],
    [0, 100],
  ];
  const f = fieldOf(sq, [sq], 0);
  it("is the same on every run", () => {
    expect(fnv("x|1")).toBe(fnv("x|1"));
    expect(ground(f)).toBe(ground(fieldOf(sq, [sq], 0)));
  });
  it("fills its box to the edge with full dots, and has none past it", () => {
    const [bx, by, bw, bh] = f.box;
    for (let r = Math.ceil(by / (1.5 * RR)); r * 1.5 * RR <= by + bh; r++)
      for (let q = Math.ceil(bx / W - r / 2); W * (q + r / 2) <= bx + bw; q++) expect(dot(f, q, r)).toBe(DOT);
    expect(dot(f, -40, 0)).toBe(0);
  });
  it("lights a landing nearest first, inside the territories, for 760 ms", () => {
    const sp = landing(f, [50, 50], 10);
    expect(sp.length).toBeGreaterThan(0);
    const near = sp.reduce((a, b) => (a.t0 < b.t0 ? a : b));
    const far = sp.reduce((a, b) => (a.t0 > b.t0 ? a : b));
    expect(Math.hypot(near.x - 50, near.y - 50)).toBeLessThan(Math.hypot(far.x - 50, far.y - 50));
    for (const s of sp) {
      expect(sparkAt(s, 0)).toBe(0);
      expect(sparkAt(s, FLASH_MS)).toBe(0);
      expect(s.x >= 0 && s.x <= 100 && s.y >= 0 && s.y <= 100).toBe(true);
    }
    expect(Math.max(...sp.map((s) => sparkAt(s, s.t0 + 90)))).toBeGreaterThan(0.5);
  });
});
