import { describe, expect, it } from "vitest";
import { Lines, parse } from "./stream";

describe("Lines", () => {
  it.each([
    { name: "whole lines", chunks: ['{"a":1}\n{"b":2}\n'], want: ['{"a":1}', '{"b":2}'] },
    { name: "a line split across chunks", chunks: ['{"a"', ":1}\n"], want: ['{"a":1}'] },
    { name: "a partial last line waits", chunks: ['{"a":1}\n{"b"'], want: ['{"a":1}'] },
    { name: "blank lines skipped", chunks: ["\n\n{}\n"], want: ["{}"] },
  ])("$name", ({ chunks, want }) => {
    const l = new Lines();
    expect(chunks.flatMap((c) => l.push(c))).toEqual(want);
  });
});

describe("parse", () => {
  it.each([
    { line: '{"type":"stats","seq":3}', want: { type: "stats", seq: 3 } },
    { line: '{"seq":3}', want: undefined },
    { line: "not json", want: undefined },
    { line: '"stats"', want: undefined },
  ])("$line", ({ line, want }) => {
    expect(parse(line)).toEqual(want);
  });
});
