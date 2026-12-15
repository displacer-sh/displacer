import { describe, expect, it } from "vitest";
import type { AppUpdate } from "../api/gen/daemon";
import { disc, idle, list, minor, paragraphs, poster, row, since, type Install } from "./model";

const offer = (kind: string, version = "0.4.1", current = "0.2.3"): AppUpdate => ({
  kind,
  current,
  version,
  channel: true,
  appcast: "https://get.example/appcast.xml",
  notes: [
    { version: "0.4", items: [{ title: "Machines move with you", body: "One.\n\nTwo." }] },
    { version: "0.3", items: [{ title: "Sealed environments", body: "Three." }] },
  ],
});

describe("row", () => {
  const cases: [string, AppUpdate | undefined, Install, string | undefined][] = [
    ["nothing offered", undefined, idle, undefined],
    ["a patch is never in the sidebar", offer("patch", "0.2.4"), idle, undefined],
    ["a minor", offer("minor"), idle, "0.4 is out"],
    ["a major", offer("major", "1.0.0"), idle, "1.0 is out"],
    ["downloading", offer("minor"), { phase: "downloading", progress: 0.62 }, "Getting 0.4"],
    ["ready", offer("minor"), { phase: "ready", progress: 1 }, "Restart for 0.4"],
    ["failed", offer("minor"), { phase: "failed", progress: 0, error: "x" }, "Update stopped"],
  ];
  it.each(cases)("%s", (_, o, i, label) => {
    expect(row(o, i)?.label).toBe(label);
  });

  it("shows the download's progress", () => {
    expect(row(offer("minor"), { phase: "downloading", progress: 0.624 })?.end).toBe("62%");
  });
});

describe("poster", () => {
  it("names every minor the update brings, oldest first", () => {
    const p = poster(offer("minor"), idle, true);
    expect(p.headline).toBe("0.4 is out");
    expect(p.sentence).toBe("You have 0.2.3. This update brings everything from 0.3 and 0.4.");
    expect(p.act).toBe("update");
  });

  it("offers no button where the app can't install", () => {
    expect(poster(offer("minor"), idle, false).act).toBe("none");
  });

  it("prints the disc as far as the download got", () => {
    expect(poster(offer("minor"), { phase: "downloading", progress: 0.3 }, true).done).toBe(0.3);
  });

  it("says why it stopped and where you still are", () => {
    const p = poster(offer("minor"), { phase: "failed", progress: 0, error: "The network connection was lost" }, true);
    expect(p.sentence).toBe("The network connection was lost. You're still on 0.2.3.");
    expect(p.act).toBe("retry");
  });
});

describe("words", () => {
  it("cuts a version to its minor", () => expect(minor("0.10.3")).toBe("0.10"));
  it("lists", () =>
    expect([list(["a"]), list(["a", "b"]), list(["a", "b", "c"])]).toEqual(["a", "a and b", "a, b and c"]));
  it("splits paragraphs", () => expect(paragraphs("One.\n\nTwo.\n")).toEqual(["One.", "Two."]));
  it("says how long ago", () =>
    expect([since(10_000), since(12 * 60_000), since(3 * 3_600_000), since(50 * 3_600_000)]).toEqual([
      "just now",
      "12 min ago",
      "3 h ago",
      "2 days ago",
    ]));
});

describe("disc", () => {
  it("prints every dot when done", () => {
    const d = disc(4, 1);
    expect(d.trace).toBe("");
    expect(d.on).not.toBe("");
  });

  it("leaves the light side as a trace part way", () => {
    const d = disc(4, 0.5);
    expect(d.trace).not.toBe("");
    expect(d.on).not.toBe("");
  });
});
