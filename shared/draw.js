/**
 * Displacer's drawing maths, shared by the website and the app's UI so both
 * draw the same dots: the organic noise, the ragged fade a dot field ends in,
 * the pointer's glow falloff, the Crescent mark's six dot sizes and the whole
 * halftone disc. These are pure functions: numbers in, numbers or SVG path
 * data out. The Mac app draws the disc natively by the same rule.
 *
 * The website also inlines this file as page script with each `export `
 * taken off. So keep it to plain functions and `var`s, and don't use a name
 * the page's own code uses.
 *
 * @module
 */

/**
 * fnv is FNV-1a over a string, as a number in [0, 1). FNV-1a leaves a
 * string's last bytes in the low bits, so it folds them up before scaling.
 * Otherwise neighbouring keys would get the same offset.
 */
export function fnv(s) {
  var h = 2166136261;
  for (var i = 0; i < s.length; i++) { h ^= s.charCodeAt(i); h = Math.imul(h, 16777619) >>> 0; }
  h ^= h >>> 15; h = Math.imul(h, 2246822519) >>> 0; h ^= h >>> 13; h = Math.imul(h, 3266489917) >>> 0; h ^= h >>> 16;
  return (h >>> 0) / 4294967296;
}

/**
 * vnoise is a smooth value noise on a lattice `s` apart, seeded by {@link fnv}.
 * The same input gives the same number on every build and in every browser.
 */
export function vnoise(x, y, s, salt) {
  var gx = x / s, gy = y / s, i = Math.floor(gx), j = Math.floor(gy), u = gx - i, w = gy - j;
  u = u * u * (3 - 2 * u); w = w * w * (3 - 2 * w);
  var a = fnv(salt + "|" + i + "|" + j), b = fnv(salt + "|" + (i + 1) + "|" + j);
  var c = fnv(salt + "|" + i + "|" + (j + 1)), d = fnv(salt + "|" + (i + 1) + "|" + (j + 1));
  return a + (b - a) * u + (c - a) * w + (a - b - c + d) * u * w;
}

/**
 * A dot field's fade, in pitches. A pitch is the grid's spacing: the map's
 * 13 px cell, or a dot field's `--pitch`. Dots shrink and thin out over
 * FADE_BAND pitches. Where that starts wanders inward by up to FADE_AMP, with
 * a value noise on a lattice FADE_LAT apart, so no edge is a straight line. A
 * field reaches FADE_AMP + FADE_BAND past its edge to spend the fade. A faded
 * dot keeps at least FADE_FLOOR of its size.
 */
export var FADE_BAND = 6, FADE_AMP = 3.5, FADE_LAT = 4, FADE_FLOOR = 0.3;

/**
 * fade is a dot's strength, 0 to 1, when it's `depth` inside its field's edge,
 * or 0 where the edge has thinned it out. `depth`, `x` and `y` are in the
 * units of the pitch `p`. `key` names the dot's cell (`"q|r"`) for the
 * thinning hash. A dot's radius is its full size times
 * FADE_FLOOR + (1 - FADE_FLOOR) * strength.
 */
export function fade(depth, x, y, p, key) {
  var wob = 0.65 * vnoise(x, y, FADE_LAT * p, "fa") + 0.35 * vnoise(x, y, FADE_LAT * p * 0.45, "fb");
  var s = Math.max(0, Math.min(1, (depth - FADE_AMP * p * wob) / (FADE_BAND * p)));
  s = s * s * (3 - 2 * s);
  return s <= 0 || fnv(key + "|thin") > s * 1.15 ? 0 : s;
}

/**
 * The pointer's glow, in px at the map's 13 px pitch (GLOW_PITCH). Dots within
 * GLOW_R of the pointer swell by up to GLOW_GROW and brighten. Another pitch
 * `p` scales both by `p / GLOW_PITCH`.
 */
export var GLOW_PITCH = 13, GLOW_R = 46, GLOW_GROW = 1.4;

/** glowAt is the glow's strength `d` from the pointer: (1 - d / r)², or 0 at `r` and beyond. */
export function glowAt(d, r) { return d >= r ? 0 : Math.pow(1 - d / r, 2); }

/** The Crescent mark's six dot sizes, largest first, as fractions of the pitch. */
export var HT_SIZES = [0.39, 0.34, 0.29, 0.25, 0.2, 0.15];

/** htDot is one dot as SVG path data: two arcs from its left edge, rounded to hundredths. */
export function htDot(x, y, r) {
  var q = function (v) { return Math.round(v * 100) / 100; };
  return "M" + q(x - r) + " " + q(y) + "a" + q(r) + " " + q(r) + " 0 1 0 " + q(2 * r) + " 0a" + q(r) + " " + q(r) + " 0 1 0 " + q(-2 * r) + " 0Z";
}

/**
 * ringsDisc is the whole halftone disc: `rings` rings one unit apart, with 6k
 * dots on ring k, around one centre dot. Like the mark's dots, they're largest
 * on the right and step down evenly through the six sizes to the left. Nothing
 * is cut out, so it reads whole where an edge crops it. Returns the disc's
 * viewBox as `box` (`[x, y, w, h]`) and its path data as `d`.
 */
export function ringsDisc(rings) {
  var d = htDot(0, 0, HT_SIZES[2]);
  for (var ring = 1; ring <= rings; ring++) {
    var n = 6 * ring;
    for (var i = 0; i < n; i++) {
      var t = (i * 2 * Math.PI) / n, x = ring * Math.cos(t), y = ring * Math.sin(t);
      d += htDot(x, y, HT_SIZES[Math.min(5, Math.max(0, Math.floor(((rings - x) / (2 * rings)) * 6)))]);
    }
  }
  var m = rings + 0.5;
  return { box: [-m, -m, 2 * m, 2 * m], d: d };
}
