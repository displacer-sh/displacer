/**
 * Routes as the daemon's layout lays them, from its road networks
 * (maplayout.Options.Roads). The app re-derives them when a container stands
 * somewhere new before the daemon's next layout arrives, and the website's
 * hero lays every route of its demo with them. A route meets a tile at the
 * middle of one of its lower walls and keeps clear of other tiles where it
 * can. A route between machines goes out of its tile along its host's trunk
 * to the band's port, along the band in its lane, and in at the far end. A
 * route on one machine goes through its gutters. maplayout.Roads documents
 * the rules. The seeds, costs and tie-breaks match the daemon's, so a route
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
/** WALL_TIE: one wall's gutter must be this much nearer to win (maplayout wallTie). */
const WALL_TIE = 1e-3;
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

function shortest(n, src, seed, crowd) {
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
          (1 + n.noise * h) *
          (1 + (crowd.get(Math.min(v, w) + "," + Math.max(v, w)) ?? 0));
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
      trunks: new Map(),
      rimSet: new Set(rd.rim ?? []),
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
  const centre = ([q, r]) => [0.8660254037844386 * q, q / 2 + r];
  // Where a route meets a tile (maplayout's doors.go): the middle of one of
  // its lower walls, straight out to the gutter beside it.
  const vpt = ([q, r], c) => [
    ((3 * q + DX[c]) * S3) / 6,
    (q + 2 * r + DY[c]) / 2,
  ];
  const gutterMid = (ax, w) => {
    const a = vpt(ax, w);
    const b = vpt(ax, (w + 1) % 6);
    return [a[0] + (b[0] - a[0]) * 0.5, a[1] + (b[1] - a[1]) * 0.5];
  };
  const wallMid = (ax, w) => {
    const c = centre(ax);
    const a = ((30 + 60 * w) * Math.PI) / 180;
    const r = tr * 0.8660254037844386;
    return [c[0] + r * Math.cos(a), c[1] + r * Math.sin(a)];
  };
  const far = (p, q) => hypot(p[0] - q[0], p[1] - q[1]);
  const onSeg = (p, a, b, eps) => {
    const e = [b[0] - a[0], b[1] - a[1]];
    const u = Math.min(
      1,
      Math.max(0, ((p[0] - a[0]) * e[0] + (p[1] - a[1]) * e[1]) / (e[0] * e[0] + e[1] * e[1])),
    );
    return far(p, [a[0] + e[0] * u, a[1] + e[1] * u]) <= eps;
  };
  // The walls a route may meet a tile at: its lower walls, and any on the
  // territory's outline (both corners on the rim).
  const opensOf = (n, cs) => {
    const o = [true, true, true, false, false, false];
    for (let w = 3; w < 6; w++) {
      const u = cs[w];
      const v = cs[(w + 1) % 6];
      o[w] = u !== undefined && v !== undefined && n.rimSet.has(u) && n.rimSet.has(v);
    }
    return o;
  };
  const openAt = (o, k) => o[(k + 5) % 6] || o[k];
  const wallAt = (k, o, p, ax) => {
    const lo = (k + 5) % 6;
    const hi = k;
    if (!o[lo]) return hi;
    if (!o[hi]) return lo;
    return far(gutterMid(ax, hi), p) < far(gutterMid(ax, lo), p) - WALL_TIE
      ? hi
      : lo;
  };
  const door = (n, cs, d, next, ax) => {
    const o = opensOf(n, cs);
    let best = Infinity;
    let k = -1;
    for (let c = 0; c < 6; c++) {
      const v = cs[c];
      if (v !== undefined && openAt(o, c) && d[v] < best - 1e-12) {
        best = d[v];
        k = c;
      }
    }
    if (k < 0) return null;
    return { w: wallAt(k, o, next(cs[k]), ax), k };
  };
  // A gutter costs more for each container beside it (Roads.crowd, by the
  // wall of that container's slot it runs along).
  const ids = (layout.containers ?? []).map((c) => c.id).sort();
  const crowdOn = (hid) => {
    const n = nets[hid];
    const occ = [];
    for (const id of ids) {
      const s = where(id);
      if (s && s.host === hid) occ.push(s.ax);
    }
    const key = occ.map((a) => a.join(",")).join(";");
    if (n.crowdKey === key) return n.crowdMap;
    // A gutter along the outline (both ends on the rim) costs rimCost more.
    const m = new Map();
    const rim = n.rimSet;
    n.adj.forEach((vs, u) => {
      for (const v of vs ?? [])
        if (u < v && rim.has(u) && rim.has(v)) m.set(u + "," + v, n.rimCost ?? 0);
    });
    for (const ax of occ) {
      const cs = corners(n, ax);
      for (let w = 0; w < 6; w++) {
        const u = cs[w];
        const v = cs[(w + 1) % 6];
        if (u === undefined || v === undefined) continue;
        const e = Math.min(u, v) + "," + Math.max(u, v);
        m.set(e, (m.get(e) ?? 0) + (n.crowd?.[w] ?? 0));
      }
    }
    n.crowdKey = key;
    n.crowdMap = m;
    n.trunks = new Map();
    return m;
  };
  const leave = (hid, ax, band, portAt) => {
    const n = nets[hid];
    const port = n?.ports[band];
    if (!n || !port?.length) return null;
    const crowd = crowdOn(hid);
    const tk = band + "|" + hid;
    let t = n.trunks.get(tk);
    if (!t) n.trunks.set(tk, (t = shortest(n, port, "trunk|" + tk, crowd)));
    const cs = corners(n, ax);
    const next = (v) => (t.prev[v] >= 0 ? n.pts[t.prev[v]] : portAt);
    const dr = door(n, cs, t.d, next, ax);
    // A port on the gutter at the door is met straight from the wall.
    if (dr && onSeg(portAt, vpt(ax, dr.w), vpt(ax, (dr.w + 1) % 6), WALL_TIE))
      return [wallMid(ax, dr.w), gutterMid(ax, dr.w)];
    if (dr)
      return [
        wallMid(ax, dr.w),
        gutterMid(ax, dr.w),
        ...walk(t.prev, cs[dr.k]).map((v) => n.pts[v]),
      ];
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
    const oa = opensOf(n, ca);
    let src = [];
    for (let c = 0; c < 6; c++) if (ca[c] !== undefined && openAt(oa, c)) src.push(ca[c]);
    if (!src.length) src = Object.values(ca);
    const { d, prev } = shortest(n, src, "route|" + id, crowdOn(hid));
    const next = (v) => (prev[v] >= 0 ? n.pts[prev[v]] : centre(aa));
    const db = door(n, cb, d, next, ab);
    if (!db) return null;
    const vs = walk(prev, cb[db.k]).reverse();
    let ak = -1;
    for (let k = 0; k < 6; k++)
      if (ca[k] === vs[0]) {
        ak = k;
        break;
      }
    const to = vs.length > 1 ? n.pts[vs[1]] : gutterMid(ab, db.w);
    let start;
    if (ak >= 0 && openAt(oa, ak)) {
      const wa = wallAt(ak, oa, to, aa);
      start = [wallMid(aa, wa), gutterMid(aa, wa)];
    } else start = [tile(aa, Math.max(ak, 0))];
    return [
      ...start,
      ...vs.map((v) => n.pts[v]),
      gutterMid(ab, db.w),
      wallMid(ab, db.w),
    ];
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
    const out = leave(A.host, A.ax, band.id, core[0]);
    const inn = leave(B.host, B.ax, band.id, core[core.length - 1]);
    if (!out || !inn) return { unrouted: true };
    inn.reverse();
    return {
      path: toPx([...out, ...mid, ...inn]),
      rest: toPx([...out, ...core, ...inn]),
      band: band.id,
    };
  };
}
