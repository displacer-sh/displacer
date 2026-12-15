/**
 * Routes as the daemon's layout lays them, from its road networks
 * (maplayout.Options.Roads). The app re-derives them when a container stands
 * somewhere new before the daemon's next layout arrives, and the website's
 * hero lays every route of its demo with them. A route between machines goes
 * out of its tile along its host's trunk to the band's port, along the band
 * in its lane, and in at the far end. A route on one machine goes through
 * its gutters. The seeds, costs and tie-breaks match the daemon's, so a route
 * laid here is the one the daemon's next layout draws. Types are in
 * roads.d.ts.
 *
 * @module
 */

/** Map px per layout unit: four cells 13 px flat to flat (ui/src/map/geom.ts PXU). */
var PXU = 4 * 13 * Math.sqrt(3);
var S3 = Math.sqrt(3);
var MASK = (1n << 64n) - 1n;
var PRIME = 0x100000001b3n;

/** hash01 is FNV-1a 64 over the parts, each followed by a zero byte, as a number in [0, 1). */
export function hash01(...parts) {
  let h = 0xcbf29ce484222325n;
  for (const s of parts) {
    for (let i = 0; i < s.length; i++)
      h = ((h ^ BigInt(s.charCodeAt(i))) * PRIME) & MASK;
    h = (h * PRIME) & MASK;
  }
  return Number(h >> 11n) / 2 ** 53;
}

const pairOf = (a, b) => [a, b].sort().join("|");
const hypot = (x, y) => {
  x = Math.abs(x);
  y = Math.abs(y);
  if (x < y) [x, y] = [y, x];
  if (x === 0) return 0;
  const q = y / x;
  return x * Math.sqrt(1 + q * q);
};
const r4 = (v) => {
  const r = (Math.sign(v) * Math.round(Math.abs(v) * 1e4)) / 1e4;
  return r === 0 ? 0 : r;
};
const DX = [2, 1, -1, -2, -1, 1];
const DY = [0, 1, 1, 0, -1, -1];
const less = (a, b) => a[0] < b[0] || (a[0] === b[0] && a[1] < b[1]);

/** A binary heap of [cost, vertex], least first. */
class Heap {
  constructor() {
    this.a = [];
  }
  get size() {
    return this.a.length;
  }
  push(it) {
    const a = this.a;
    a.push(it);
    let i = a.length - 1;
    while (i > 0) {
      const p = (i - 1) >> 1;
      if (!less(a[i], a[p])) break;
      [a[i], a[p]] = [a[p], a[i]];
      i = p;
    }
  }
  pop() {
    const a = this.a;
    const top = a[0];
    const last = a.pop();
    if (a.length) {
      a[0] = last;
      let i = 0;
      for (;;) {
        const l = 2 * i + 1;
        const r = l + 1;
        let m = i;
        if (l < a.length && less(a[l], a[m])) m = l;
        if (r < a.length && less(a[r], a[m])) m = r;
        if (m === i) break;
        [a[i], a[m]] = [a[m], a[i]];
        i = m;
      }
    }
    return top;
  }
}

function shortest(n, src, seed) {
  const N = n.pts.length;
  const d = new Array(N).fill(Infinity);
  const prev = new Array(N).fill(-1);
  const pq = new Heap();
  for (const v of [...src].sort((a, b) => a - b)) {
    d[v] = 0;
    pq.push([0, v]);
  }
  while (pq.size) {
    const [dv, v] = pq.pop();
    if (dv > d[v]) continue;
    for (const w of n.adj[v] ?? []) {
      const a = n.vertices[Math.min(v, w)];
      const b = n.vertices[Math.max(v, w)];
      const k = `${a[0]},${a[1]}:${b[0]},${b[1]}`;
      const ck = seed + "\0" + k;
      let h = n.cost.get(ck);
      if (h === undefined) {
        h = hash01(seed, k);
        n.cost.set(ck, h);
      }
      const c =
        d[v] +
        hypot(n.pts[v][0] - n.pts[w][0], n.pts[v][1] - n.pts[w][1]) *
          (1 + n.noise * h);
      if (c < d[w] - 1e-12 || (Math.abs(c - d[w]) <= 1e-12 && v < prev[w])) {
        d[w] = c;
        prev[w] = v;
        pq.push([c, w]);
      }
    }
  }
  return { d, prev };
}

const walk = (prev, v) => {
  const out = [];
  for (; v >= 0; v = prev[v]) {
    out.push(v);
    if (out.length > prev.length) break;
  }
  return out;
};

const unit = ([x, y]) => {
  const l = hypot(x, y);
  return l === 0 ? [0, 0] : [x / l, y / l];
};

/** offsetPath moves a polyline sideways by o, mitring its corners. */
export function offsetPath(p, o) {
  const norm = (j) => {
    const [x, y] = unit([p[j + 1][0] - p[j][0], p[j + 1][1] - p[j][1]]);
    return [-y, x];
  };
  return p.map((pt, i) => {
    let n1 = i > 0 ? norm(i - 1) : [0, 0];
    let n2 = i + 1 < p.length ? norm(i) : [0, 0];
    if (!n1[0] && !n1[1]) n1 = n2;
    if (!n2[0] && !n2[1]) n2 = n1;
    const n = unit([n1[0] + n2[0], n1[1] + n2[1]]);
    const k = Math.max(0.5, n[0] * n1[0] + n[1] * n1[1]);
    return [pt[0] + (n[0] * o) / k, pt[1] + (n[1] * o) / k];
  });
}

/** roads answers a router over the layout's road networks. `where` says where a container stands now. */
export function roads(layout, where) {
  const tr = layout.units.tileRadius;
  const bw = layout.units.bandWidth;
  const nets = {};
  for (const h of layout.hosts ?? []) {
    const rd = h.roads;
    if (!rd) continue;
    nets[h.id] = {
      ...rd,
      idx: new Map(rd.vertices.map((v, i) => [v[0] + "," + v[1], i])),
      pts: rd.vertices.map(([x, y]) => [((x ?? 0) * S3) / 6, (y ?? 0) / 2]),
      cost: new Map(),
    };
  }
  const corners = (n, [q, r]) => {
    const out = {};
    for (let c = 0; c < 6; c++) {
      const i = n.idx.get(3 * q + DX[c] + "," + (q + 2 * r + DY[c]));
      if (i !== undefined) out[c] = i;
    }
    return out;
  };
  const tile = ([q, r], k) => {
    const a = (k * 60 * Math.PI) / 180;
    return [
      0.8660254037844386 * q + tr * Math.cos(a),
      q / 2 + r + tr * Math.sin(a),
    ];
  };
  const trunks = new Map();
  const leave = (hid, ax, band) => {
    const n = nets[hid];
    const port = n?.ports[band];
    if (!n || port === undefined) return null;
    const tk = band + "|" + hid;
    let t = trunks.get(tk);
    if (!t) trunks.set(tk, (t = shortest(n, [port], "trunk|" + tk)));
    const cs = corners(n, ax);
    let best = Infinity;
    let bc = -1;
    for (let k = 0; k < 6; k++) {
      const c = cs[k];
      if (c !== undefined && t.d[c] < best - 1e-12) {
        best = t.d[c];
        bc = k;
      }
    }
    if (bc < 0) return null;
    return [tile(ax, bc), ...walk(t.prev, cs[bc]).map((v) => n.pts[v])];
  };
  const local = (hid, aa, ab, id) => {
    const n = nets[hid];
    if (!n) return null;
    const ca = corners(n, aa);
    const cb = corners(n, ab);
    const { d, prev } = shortest(n, Object.values(ca), "route|" + id);
    let best = Infinity;
    let bk = -1;
    for (let k = 0; k < 6; k++) {
      const c = cb[k];
      if (c !== undefined && d[c] < best - 1e-12) {
        best = d[c];
        bk = k;
      }
    }
    if (bk < 0) return null;
    const vs = walk(prev, cb[bk]).reverse();
    let ak = 0;
    for (let k = 0; k < 6; k++)
      if (ca[k] === vs[0]) {
        ak = k;
        break;
      }
    return [tile(aa, ak), ...vs.map((v) => n.pts[v]), tile(ab, bk)];
  };
  const toPx = (ps) =>
    ps.map(([x, y]) => [+(r4(x) * PXU).toFixed(2), +(r4(y) * PXU).toFixed(2)]);
  const bands = {};
  for (const b of layout.bands ?? []) bands[pairOf(b.a, b.b)] = b;
  const all = (layout.routes ?? []).map((r) => [r.from, r.to]);

  return (from, to) => {
    const A = where(from);
    const B = where(to);
    if (!A || !B) return null;
    if (A.host === B.host) {
      const p = local(A.host, A.ax, B.ax, from + "->" + to);
      return p && { path: toPx(p), local: true };
    }
    const pair = pairOf(A.host, B.host);
    const band = bands[pair];
    if (!band) return { unrouted: true };
    const lanes = all
      .filter(([f, t]) => {
        const F = where(f);
        const T = where(t);
        return F && T && pairOf(F.host, T.host) === pair;
      })
      .map(([f, t]) => f + ">" + t);
    const i = lanes.indexOf(from + ">" + to);
    const n = lanes.length;
    const gap = n > 1 ? Math.min(0.035, (bw * 0.8) / (n - 1)) : 0;
    const path = band.path;
    const mid = offsetPath(path, (i - (n - 1) / 2) * gap);
    const core = path.slice();
    if (band.a !== A.host) {
      mid.reverse();
      core.reverse();
    }
    const out = leave(A.host, A.ax, band.id);
    const inn = leave(B.host, B.ax, band.id);
    if (!out || !inn) return { unrouted: true };
    inn.reverse();
    return {
      path: toPx([...out, ...mid, ...inn]),
      rest: toPx([...out, ...core, ...inn]),
      band: band.id,
    };
  };
}
