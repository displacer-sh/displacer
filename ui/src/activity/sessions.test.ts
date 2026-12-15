import { describe, expect, it } from "vitest";
import type { Event } from "../api/gen/controller";
import type { CodingAgent, ProjectInfo } from "../api/gen/daemon";
import { quiet, sessionsOf } from "./sessions";
import { callsOf, isFold } from "./view";

const t0 = Date.parse("2026-12-12T13:00:00Z");
const ms = (min: number) => t0 + min * 60_000;
const at = (min: number, project: string, e: Partial<Event>): Event => ({
  time: new Date(ms(min)).toISOString(),
  project,
  message: "",
  ...e,
});
const projects = [
  { name: "shop", project: "shop", instance: "base" },
  { name: "shop.feat", project: "shop", instance: "feat", branch: "feat/billing" },
] as ProjectInfo[];
const connect = (min: number, agent = "claude-code") =>
  at(min, "shop.feat", { kind: "coding", outcome: "started", agent });
const disconnect = (min: number, agent = "claude-code") =>
  at(min, "shop.feat", { kind: "coding", outcome: "done", agent });

describe("sessionsOf", () => {
  const cases: {
    name: string;
    events: Event[];
    agents?: CodingAgent[];
    now: number;
    want: number;
    agent?: string;
    branch?: string;
    outcome?: string;
    chips?: string[];
    open?: boolean;
  }[] = [
    {
      name: "a pause cuts a session",
      now: 120,
      want: 2,
      branch: "",
      outcome: "done",
      chips: ["move queue "],
      events: [
        at(0, "shop", { kind: "rebuild", service: "web", to: "laptop", outcome: "started" }),
        at(1, "shop", { kind: "rebuild", service: "web", to: "laptop", outcome: "done" }),
        at(50, "shop", { kind: "running", service: "queue", to: "devbox" }),
        at(51, "shop", { kind: "move", service: "queue", to: "pg", outcome: "started" }),
        at(52, "shop", { kind: "move", service: "queue", to: "pg", outcome: "done" }),
      ],
    },
    {
      name: "an agent holds its session open",
      now: 90,
      want: 1,
      agent: "claude-code",
      branch: "feat/billing",
      outcome: "done",
      chips: ["fork db ", "rebuild api "],
      events: [
        connect(0),
        at(1, "shop.feat", { kind: "fork", service: "db", to: "devbox", outcome: "started" }),
        at(2, "shop.feat", { kind: "fork", service: "db", to: "devbox", outcome: "done" }),
        at(70, "shop.feat", { kind: "rebuild", service: "api", to: "laptop", outcome: "started" }),
        at(71, "shop.feat", { kind: "rebuild", service: "api", to: "laptop", outcome: "done" }),
        disconnect(80),
      ],
    },
    {
      name: "a failure fails the session",
      now: 30,
      want: 1,
      agent: "claude-code",
      branch: "feat/billing",
      outcome: "failed",
      chips: ["rebuild api ko"],
      events: [
        connect(0),
        at(1, "shop.feat", { kind: "rebuild", service: "api", to: "laptop", outcome: "started" }),
        at(2, "shop.feat", { kind: "build", service: "api", to: "laptop" }),
        at(3, "shop.feat", { kind: "note", service: "api", outcome: "failed", error: "exited 1" }),
        disconnect(4),
      ],
    },
    {
      name: "a retry that works clears the failure",
      now: 30,
      want: 1,
      branch: "feat/billing",
      outcome: "done",
      chips: ["move api "],
      events: [
        at(0, "shop.feat", { kind: "move", service: "api", to: "devbox", outcome: "started" }),
        at(1, "shop.feat", { kind: "move", service: "api", outcome: "failed", step: "copy", error: "no space" }),
        at(5, "shop.feat", { kind: "move", service: "api", to: "devbox", outcome: "started" }),
        at(6, "shop.feat", { kind: "move", service: "api", to: "devbox", outcome: "done" }),
      ],
    },
    {
      name: "work in progress is live",
      now: 5,
      want: 1,
      agent: "cursor",
      branch: "feat/billing",
      outcome: "live",
      open: true,
      chips: ["fork db live"],
      agents: [
        { id: 1, client: "cursor", instance: "shop.feat", since: new Date(t0).toISOString(), dir: "" } as CodingAgent,
      ],
      events: [at(0, "shop.feat", { kind: "fork", service: "db", to: "devbox", outcome: "started" })],
    },
    {
      name: "work in progress long silent is not live",
      now: 60,
      want: 1,
      branch: "feat/billing",
      outcome: "done",
      chips: ["fork db "],
      events: [at(0, "shop.feat", { kind: "fork", service: "db", to: "devbox", outcome: "started" })],
    },
    {
      name: "a service asked for is new",
      now: 60,
      want: 1,
      branch: "feat/billing",
      outcome: "done",
      chips: ["new pdf "],
      events: [
        at(0, "shop.feat", { kind: "need", service: "pdf", step: "edit" }),
        at(0.5, "shop.feat", { kind: "build", service: "pdf", to: "laptop" }),
        at(1, "shop.feat", { kind: "running", service: "pdf", to: "laptop" }),
      ],
    },
    {
      name: "daemon-wide events are no one's session",
      now: 60,
      want: 0,
      events: [{ time: new Date(t0).toISOString(), message: "linked to agent devbox (direct)", kind: "link" }],
    },
  ];
  for (const c of cases) {
    it(c.name, () => {
      const ss = sessionsOf(c.events, c.agents ?? [], projects, ms(c.now));
      expect(ss).toHaveLength(c.want);
      if (!c.want) return;
      const s = ss[0]!;
      expect({ agent: s.agent, branch: s.branch, outcome: s.outcome, open: s.open }).toEqual({
        agent: c.agent ?? "",
        branch: c.branch,
        outcome: c.outcome,
        open: c.open ?? false,
      });
      expect(s.changes.map((ch) => `${ch.kind} ${ch.svc} ${ch.state}`)).toEqual(c.chips);
    });
  }

  it("knows where a move came from after a running event", () => {
    const ss = sessionsOf(
      [
        at(0, "shop", { kind: "running", service: "queue", to: "devbox" }),
        at(90, "shop", { kind: "move", service: "queue", to: "pg", outcome: "started" }),
        at(91, "shop", { kind: "move", service: "queue", to: "pg", outcome: "done" }),
      ],
      [],
      projects,
      ms(180),
    );
    expect(ss).toHaveLength(2);
    expect(ss[0]!.changes.map((c) => [c.from, c.to])).toEqual([["devbox", "pg"]]);
  });

  it("gives agents that connect in the same millisecond sessions of their own IDs", () => {
    const ss = sessionsOf([connect(0, "a"), connect(0, "b"), connect(0, "c")], [], projects, ms(5));
    expect(ss).toHaveLength(3);
    expect(new Set(ss.map((s) => s.id)).size).toBe(3);
  });

  it("calls a session quiet when it's over and did nothing", () => {
    const left = sessionsOf([connect(0), disconnect(2)], [], projects, ms(60));
    const open = sessionsOf([connect(0)], [], projects, ms(5));
    const built = sessionsOf(
      [connect(0), at(1, "shop.feat", { kind: "build", outcome: "started", service: "api" }), disconnect(2)],
      [],
      projects,
      ms(60),
    );
    expect(left.map(quiet)).toEqual([true]);
    expect(open.map(quiet)).toEqual([false]);
    expect(built.map(quiet)).toEqual([false]);
  });

  it("puts an agent's calls in its session, in any order given", () => {
    const call = (min: number, tool: string, error = "") =>
      at(min, "shop.feat", { kind: "call", agent: "claude-code", call: { agent: "claude-code", tool, ms: 10, error } });
    const ss = sessionsOf(
      [call(3, "displacer_redeploy", "exited 1"), connect(0), call(1, "displacer_status"), disconnect(5)],
      [],
      projects,
      ms(30),
    );
    expect(ss).toHaveLength(1);
    expect(ss[0]!.calls.map((e) => e.call?.tool)).toEqual(["displacer_status", "displacer_redeploy"]);
  });
});

describe("callsOf", () => {
  it("folds a run of three read-only calls and keeps the rest", () => {
    const call = (min: number, tool: string, error = "") =>
      at(min, "shop.feat", { kind: "call", call: { agent: "codex", tool, ms: 10, error } });
    const [s] = sessionsOf(
      [
        connect(0, "codex"),
        call(1, "displacer_status"),
        call(2, "displacer_logs"),
        call(3, "displacer_status"),
        call(4, "displacer_redeploy"),
        call(5, "displacer_status"),
        call(6, "displacer_status", "boom"),
      ],
      [],
      projects,
      ms(10),
    );
    const rows = callsOf(s!);
    expect(rows.map((r) => (isFold(r) ? `fold ${r.kids.length}` : r.tool))).toEqual([
      "fold 3",
      "displacer_redeploy",
      "displacer_status",
      "displacer_status",
    ]);
  });
});
