/**
 * The Machines pages' drawings as SVG markup, for `{@html}`: a machine's
 * capacity glyph (a hexagon of 37 cells on one shared scale, 2 GB a cell,
 * your containers lit), a CPU trace, the hub's raised hexagon and the
 * outline drawings of the next steps. The markup holds only numbers and
 * fixed classes. Nothing a daemon answers is put into it.
 *
 * @module
 */

/** glyphPitch is the distance between cell centres. */
export const glyphPitch = 10;
/** glyphCells is the cells in a capacity glyph: the centre and three rings. */
export const glyphCells = 37;
/** gbPerCell is the memory one cell stands for. */
export const gbPerCell = 2;

/** glyphR is a cell's circumradius, leaving a clean gutter. */
const glyphR = (glyphPitch / Math.sqrt(3)) * 0.8;
/** glyphApo is the outer hexagon's apothem. */
const glyphApo = 3 * glyphPitch + (glyphR * Math.sqrt(3)) / 2 + 3.2;
/** glyphOut is the outer hexagon's circumradius. */
const glyphOut = (glyphApo * 2) / Math.sqrt(3);

const f2 = (v: number) => v.toFixed(2);

/** hexD is a flat-top hexagon's path. */
export function hexD(x: number, y: number, r: number): string {
  let d = "";
  for (let k = 0; k < 6; k++) {
    const a = (60 * k * Math.PI) / 180;
    d += `${k ? "L" : "M"}${f2(x + r * Math.cos(a))} ${f2(y + r * Math.sin(a))}`;
  }
  return d + "Z";
}

/**
 * cellOrder lights cells from the centre out: within a ring the nearer
 * first, and among equals one per 120 degrees, so any count stays compact.
 */
export function cellOrder(): [number, number][] {
  const round = (v: number, p: number) => Math.round(v * p) / p;
  const cs: { ring: number; d: number; a120: number; a: number; x: number; y: number }[] = [];
  for (let q = -3; q <= 3; q++) {
    for (let r = -3; r <= 3; r++) {
      const ring = Math.max(Math.abs(q), Math.abs(r), Math.abs(q + r));
      if (ring > 3) continue;
      const x = glyphPitch * q * Math.cos(Math.PI / 6);
      const y = -glyphPitch * (q * Math.sin(Math.PI / 6) + r);
      const a = ((((Math.atan2(-y, x) * 180) / Math.PI - 90 + 720) % 360) + 360) % 360;
      cs.push({ ring, d: round(Math.hypot(x, y), 100), a120: round(a % 120, 10), a: round(a, 10), x, y });
    }
  }
  cs.sort((a, b) => a.ring - b.ring || a.d - b.d || a.a120 - b.a120 || a.a - b.a);
  return cs.map((c) => [c.x, c.y]);
}

const order = cellOrder();

/** GlyphState is how a capacity glyph is drawn: up, down (outlines, a red edge) or wait (the newest cell edged). */
export type GlyphState = "" | "down" | "wait";

/**
 * glyphCounts is how many cells a machine of gb shows and how many of them
 * are yours. A cell stands for gbPerCell of memory, but every container
 * you run there gets one, and every machine shows at least one: a small
 * server (1.9 GB is no whole cell) still shows what it runs.
 */
export function glyphCounts(gb: number, yours: number): { cells: number; yours: number } {
  yours = Math.min(glyphCells, Math.max(0, yours));
  return { cells: Math.min(glyphCells, Math.max(1, Math.floor(gb / gbPerCell), yours)), yours };
}

/** capacityGlyph is a machine of gb with yours of its cells lit. */
export function capacityGlyph(gb: number, yours: number, state: GlyphState = "", size = ""): string {
  const counts = glyphCounts(gb, yours);
  const lit = counts.cells;
  yours = counts.yours;
  const vb = glyphOut + 1.5;
  const cls = ["th", state === "down" ? "down" : "", size].filter(Boolean).join(" ");
  let s =
    `<svg class="${cls}" viewBox="${(-vb).toFixed(1)} ${(-glyphApo - 1.5).toFixed(1)} ${(2 * vb).toFixed(1)} ` +
    `${(2 * glyphApo + 3).toFixed(1)}" aria-hidden="true"><path class="tg" d="${hexD(0, 0, glyphOut)}"/>`;
  order.forEach(([x, y], i) => {
    let k = i < yours ? "ty" : i < lit ? "tf" : "tx";
    if (state === "wait" && i === yours - 1) k += " tw";
    s += `<path class="${k}" d="${hexD(x, y, glyphR)}"/>`;
  });
  return s + "</svg>";
}

/** sparkPath is a trace of percentages, oldest first, in a 132 × 22 box; "" under two points. */
export function sparkPath(vals: number[]): string {
  if (vals.length < 2) return "";
  const w = 132;
  const h = 22;
  return vals
    .map((v, i) => {
      const x = (i * w) / (vals.length - 1);
      const y = h - 1 - (Math.max(0, Math.min(100, v)) / 100) * (h - 2);
      return `${i ? "L" : "M"}${x.toFixed(1)} ${y.toFixed(1)}`;
    })
    .join("");
}

/** spark is a CPU or memory trace as a line over an area; an empty box with under two points. */
export function spark(vals: number[]): string {
  const l = sparkPath(vals);
  const body = l ? `<path class="sa" d="${l}L132 22L0 22Z"/><path class="sl" d="${l}"/>` : "";
  return `<svg class="spk" viewBox="0 0 132 22" preserveAspectRatio="none" aria-hidden="true">${body}</svg>`;
}

/** hubGlyph is the hub: a raised hexagon (the Crescent sits on it, drawn by the page). */
export function hubGlyph(): string {
  const r = 15;
  const h = 6.5;
  const p = (k: number): [number, number] => {
    const a = (60 * k * Math.PI) / 180;
    return [r * Math.cos(a), r * Math.sin(a)];
  };
  const quad = (a: [number, number], b: [number, number]) =>
    `M${f2(a[0])} ${f2(a[1])}L${f2(b[0])} ${f2(b[1])}L${f2(b[0])} ${f2(b[1] - h)}L${f2(a[0])} ${f2(a[1] - h)}Z`;
  const bx = r + 1.5;
  const by = (r * Math.sqrt(3)) / 2 + 1.5 + h;
  return (
    `<svg viewBox="${f2(-bx)} ${f2(-by)} ${f2(2 * bx)} ${f2(2 * by)}" aria-hidden="true">` +
    `<path class="sd sd-r" d="${quad(p(0), p(1))}"/><path class="sd sd-f" d="${quad(p(1), p(2))}"/>` +
    `<path class="sd sd-l" d="${quad(p(2), p(3))}"/><path class="hf" transform="translate(0 ${-h})" d="${hexD(0, 0, r)}"/></svg>`
  );
}

/** Illustration names a next step's drawing. */
export type Illustration = "pair" | "team" | "hub";

/** illustration is a next step's outline drawing. */
export function illustration(kind: Illustration): string {
  let b = `<svg class="ill" viewBox="-40 -36 80 72" aria-hidden="true">`;
  switch (kind) {
    case "pair": {
      b += `<path class="io dash" d="${hexD(0, 0, 34)}"/><g transform="translate(0 -6)">`;
      for (const [x, y] of [
        [-8.5, -9],
        [8.5, -9],
        [-17, 6],
        [0, 6],
        [17, 6],
        [-8.5, 21],
        [8.5, 21],
      ] as const)
        b += `<path class="is" d="${hexD(x, y, 7.2)}"/>`;
      b += `</g>`;
      break;
    }
    case "team":
      b +=
        `<path class="io" d="${hexD(-14, -10, 17)}"/><path class="io" d="${hexD(16, -4, 12)}"/>` +
        `<path class="io" d="${hexD(2, 16, 21)}"/><path class="is f" d="${hexD(-14, -10, 4.5)}"/>` +
        `<path class="is f" d="${hexD(2, 16, 4.5)}"/><path class="is" d="${hexD(16, -4, 4.5)}"/>`;
      break;
    case "hub": {
      const r = 24;
      const h = 10;
      let side = "";
      for (const [k0, k1] of [
        [0, 1],
        [1, 2],
        [2, 3],
      ] as const) {
        const a0 = (60 * k0 * Math.PI) / 180;
        const a1 = (60 * k1 * Math.PI) / 180;
        const ax = r * Math.cos(a0);
        const ay = r * Math.sin(a0) + 8;
        const bx = r * Math.cos(a1);
        const by = r * Math.sin(a1) + 8;
        const n = (v: number) => v.toFixed(1);
        side += `M${n(ax)} ${n(ay)}L${n(bx)} ${n(by)}L${n(bx)} ${n(by - h)}L${n(ax)} ${n(ay - h)}Z`;
      }
      b += `<path class="io" d="${side}"/><path class="io" d="${hexD(0, 8 - h, r)}"/>`;
      break;
    }
  }
  return b + `</svg>`;
}

/** emptyGlyph is the outline of a machine with nothing of yours on it: slots cells, eight when unknown. */
export const emptyGlyph = (slots: number): string => capacityGlyph((slots || 8) * gbPerCell, 0, "", "lg");
