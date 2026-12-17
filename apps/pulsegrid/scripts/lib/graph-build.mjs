// The pure part of the PulseGrid graph builder: raw OpenStreetMap elements (the JSON an Overpass export gives)
// plus the landmark seed in, a compact static graph pack out. No file, network or clock access here, so the same
// input always gives the same pack and the steps can be unit-tested (scripts/build-graph.test.mjs).
//
// Steps: filter passable ways -> classify edges (bridge / arterial / street / park) -> mark the bridges that cross
// the area's water (Suzhou Creek for Shanghai, the moat Shaji Yong for Guangzhou) -> contract degree-2 nodes ->
// merge close junctions -> prune short dead ends -> keep the largest strongly connected component -> bind the
// landmarks to graph nodes -> simplify edge shapes and number the nodes.
//
// The seed file may carry a `build` section for what is particular to the area (see `waterOf` and `classifyWay`):
//   "build": { "water": { "names": ["沙基涌"], "label": "沙基涌" }, "footBridges": true, "excludeViaducts": true, "excludeHighways": ["trunk"], "params": { "mergeM": 20 } }
// A seed without one behaves exactly as the first (Shanghai) map did, so its committed pack stays reproducible.

const EARTH_RADIUS_M = 6371008.8;
const rad = (degrees) => (degrees * Math.PI) / 180;

/** Great-circle distance in metres between two [lng, lat] points. */
export function distanceM(a, b) {
  const dLat = rad(b[1] - a[1]);
  const dLng = rad(b[0] - a[0]);
  const h = Math.sin(dLat / 2) ** 2 + Math.cos(rad(a[1])) * Math.cos(rad(b[1])) * Math.sin(dLng / 2) ** 2;
  return 2 * EARTH_RADIUS_M * Math.asin(Math.min(1, Math.sqrt(h)));
}

export function polylineLengthM(points) {
  let total = 0;
  for (let i = 1; i < points.length; i++) total += distanceM(points[i - 1], points[i]);
  return total;
}

export const DEFAULTS = {
  /** Junctions closer than this (metres) become one logical junction. */
  mergeM: 28,
  /** Two junctions joined by an edge shorter than this (metres) become one, even if they are not that close in a straight line. */
  shortEdgeM: 70,
  /** A dead end shorter than this (metres) is dropped. */
  deadEndM: 120,
  /** Shape points closer than this (metres) to the straight line between their neighbours are dropped. */
  shapeToleranceM: 3,
  /** At most this many arterial edges keep a one-way "flow" mark; the longest ones win. */
  maxFlowEdges: 12,
  /** A flow mark needs an edge at least this long (metres). */
  minFlowM: 140,
  /** A landmark binds to a graph node at most this far away (metres). */
  maxBindM: 260,
  /** A park's footpaths that touch no street are joined to the nearest street junction within this distance (metres), by up to `maxGates` gates spaced `gateSpacingM` apart. */
  gateM: 90,
  maxGates: 3,
  gateSpacingM: 130,
  /** Residential and unclassified streets are part of the map only when this is true (otherwise tertiary and above, plus named pedestrian streets). */
  minorStreets: true,
  /** A bridge segment within this distance of the creek centre line counts as crossing it (metres). */
  creekToleranceM: 12,
};

export const EDGE_TYPES = ["bridge", "arterial", "park", "street"];
/** When two parallel edges join one pair of junctions, the more important type survives. */
const TYPE_RANK = { bridge: 4, arterial: 3, park: 2, street: 1 };

const ARTERIAL = new Set(["primary", "secondary", "trunk"]);
const STREET = new Set(["tertiary", "unclassified", "residential", "living_street", "pedestrian"]);
const FOOT = new Set(["footway", "path", "cycleway", "pedestrian"]);
const ELEVATED_ONLY = new Set(["motorway", "motorway_link", "trunk_link", "primary_link", "secondary_link", "tertiary_link"]);
const OFF_LIMITS_ACCESS = new Set(["private", "no", "customers"]);

class Fail extends Error {}
const fail = (message) => {
  throw new Fail(message);
};

// ---------------------------------------------------------------------------------------------------------------
// Graph container

class Graph {
  constructor() {
    this.nodes = new Map(); // id -> { id, lng, lat }
    this.edges = new Map(); // id -> { id, a, b, type, river, flow, name, pts }
    this.adj = new Map(); // node id -> Set of edge ids
    this.nextEdge = 1;
  }

  addNode(id, lng, lat) {
    if (!this.nodes.has(id)) {
      this.nodes.set(id, { id, lng, lat });
      this.adj.set(id, new Set());
    }
    return this.nodes.get(id);
  }

  degree(id) {
    return this.adj.get(id).size;
  }

  other(edge, id) {
    return edge.a === id ? edge.b : edge.a;
  }

  findEdge(a, b) {
    for (const eid of this.adj.get(a)) {
      const edge = this.edges.get(eid);
      if (this.other(edge, a) === b) return edge;
    }
    return undefined;
  }

  /** Add an edge a->b whose shape runs from a to b. A second edge between the same pair merges into the first. */
  addEdge({ a, b, type, river = false, flow = 0, name = "", pts }) {
    if (a === b) return undefined;
    const existing = this.findEdge(a, b);
    if (existing) {
      const candidate = { type, river, flow: existing.a === a ? flow : -flow, name, pts: existing.a === a ? pts : [...pts].reverse() };
      this.mergeParallel(existing, candidate);
      return existing;
    }
    const edge = { id: this.nextEdge++, a, b, type, river, flow, name, pts };
    this.edges.set(edge.id, edge);
    this.adj.get(a).add(edge.id);
    this.adj.get(b).add(edge.id);
    return edge;
  }

  /** `candidate` is oriented like `edge`. The shorter shape and the more important type win. */
  mergeParallel(edge, candidate) {
    if (TYPE_RANK[candidate.type] > TYPE_RANK[edge.type]) edge.type = candidate.type;
    edge.river = edge.river || candidate.river;
    edge.flow = edge.flow === candidate.flow ? edge.flow : 0;
    if (!edge.name) edge.name = candidate.name;
    if (polylineLengthM(candidate.pts) < polylineLengthM(edge.pts)) edge.pts = candidate.pts;
  }

  removeEdge(id) {
    const edge = this.edges.get(id);
    if (!edge) return;
    this.adj.get(edge.a).delete(id);
    this.adj.get(edge.b).delete(id);
    this.edges.delete(id);
  }

  removeNode(id) {
    for (const eid of [...this.adj.get(id)]) this.removeEdge(eid);
    this.adj.delete(id);
    this.nodes.delete(id);
  }

  /** The edge's shape and one-way flow as seen when walking from `from`. */
  oriented(edge, from) {
    return edge.a === from ? { pts: edge.pts, flow: edge.flow } : { pts: [...edge.pts].reverse(), flow: -edge.flow };
  }
}

// ---------------------------------------------------------------------------------------------------------------
// Step 1: ways -> raw graph

/** What a way is for the game, or null when it is not passable enough to be part of the map. */
export function classifyWay(tags, parks, midpoint, minorStreets = true, extra = {}) {
  const highway = tags.highway;
  if (!highway) return null;
  // An elevated road (the "bridge" of a viaduct) is not the street grid and crosses no water of the map.
  if (extra.excludeViaducts && tags.bridge === "viaduct") return null;
  // A map may leave out a whole road class (the dual-carriageway ring road and its ramps are not the street grid).
  if (extra.excludeHighways?.includes(highway)) return null;
  const tunnel = Boolean(tags.tunnel) && tags.tunnel !== "no";
  if (tags.area === "yes" || tags.indoor === "yes") return null;
  if (OFF_LIMITS_ACCESS.has(tags.access) || tags.motor_vehicle === "private" || tags.foot === "no") return null;
  const bridge = Boolean(tags.bridge) && tags.bridge !== "no";
  if (ELEVATED_ONLY.has(highway)) return null;
  if (tunnel && !FOOT.has(highway)) return null; // road tunnels bypass the street grid; only a park's own underpass is kept
  if (bridge && (highway === "trunk" || highway === "motorway")) return null; // viaducts: not part of the street grid
  if (tags.layer && Number(tags.layer) >= 2) return null;

  if (FOOT.has(highway)) {
    if (["sidewalk", "elevator", "link"].includes(tags.footway)) return null;
    if (highway === "pedestrian" && tags.name && !tunnel) return bridge ? "bridge" : "street"; // a named pedestrian street (Nanjing Road)
    const inPark = parks.some((park) => distanceM(park.centre, midpoint) <= park.radiusM);
    if (inPark && !bridge) return "park";
    return null; // other footpaths, steps and gated estate paths are not part of the map
  }
  if (!ARTERIAL.has(highway) && !STREET.has(highway)) return null;
  // Estate lanes are mapped as unnamed or numbered ("lòng") residential ways; they are not part of the street grid.
  if (!minorStreets && (highway === "residential" || highway === "unclassified" || highway === "living_street")) return null;
  if ((highway === "residential" || highway === "unclassified" || highway === "living_street") && (!tags.name || /[弄巷]$/.test(tags.name))) return null;
  if (bridge) return "bridge";
  return ARTERIAL.has(highway) ? "arterial" : "street";
}

/** The side of the line through segment (p1,p2) a point q lies on, in a local flat metric. */
function segmentsIntersect(p1, p2, q1, q2) {
  const cross = (o, a, b) => (a[0] - o[0]) * (b[1] - o[1]) - (a[1] - o[1]) * (b[0] - o[0]);
  const d1 = cross(q1, q2, p1);
  const d2 = cross(q1, q2, p2);
  const d3 = cross(p1, p2, q1);
  const d4 = cross(p1, p2, q2);
  return ((d1 > 0 && d2 < 0) || (d1 < 0 && d2 > 0)) && ((d3 > 0 && d4 < 0) || (d3 < 0 && d4 > 0));
}

function pointSegmentM(p, a, b) {
  const kx = Math.cos(rad(p[1])) * 111320;
  const ky = 110574;
  const ax = (a[0] - p[0]) * kx;
  const ay = (a[1] - p[1]) * ky;
  const bx = (b[0] - p[0]) * kx;
  const by = (b[1] - p[1]) * ky;
  const dx = bx - ax;
  const dy = by - ay;
  const len2 = dx * dx + dy * dy;
  const t = len2 === 0 ? 0 : Math.max(0, Math.min(1, -(ax * dx + ay * dy) / len2));
  return Math.hypot(ax + t * dx, ay + t * dy);
}

/** The water the area's bridges are told apart by: waterway names to look for, a label for messages, and how the lines are read. */
export function waterOf(seed) {
  const water = seed.build?.water;
  if (!water) return { names: ["苏州河"], label: "Suzhou Creek (waterway named 苏州河)", legacy: true };
  if (!Array.isArray(water.names) || water.names.length === 0) fail("the seed's build.water needs a non-empty names list");
  return { names: water.names, label: `${water.label ?? water.names.join("/")} (waterway named ${water.names.join(" or ")})`, legacy: false };
}

/** `creeks` is a list of centre lines (each a list of [lng, lat]); a segment crosses the water when it crosses any of them. */
function crossesCreek(a, b, creeks, toleranceM) {
  for (const creek of creeks) {
    for (let i = 1; i < creek.length; i++) {
      if (segmentsIntersect(a, b, creek[i - 1], creek[i])) return true;
    }
  }
  // A bridge segment that ends on the bank just before the water still belongs to the crossing.
  const mid = [(a[0] + b[0]) / 2, (a[1] + b[1]) / 2];
  for (const creek of creeks) {
    for (let i = 1; i < creek.length; i++) {
      if (pointSegmentM(mid, creek[i - 1], creek[i]) <= toleranceM) return true;
    }
  }
  return false;
}

function isFootBridge(tags) {
  if (!FOOT.has(tags.highway) || !tags.bridge || tags.bridge === "no" || tags.bridge === "viaduct") return false;
  if (tags.area === "yes" || tags.indoor === "yes" || OFF_LIMITS_ACCESS.has(tags.access) || tags.foot === "no") return false;
  return Boolean(tags.name);
}

function flowOf(tags) {
  const oneway = tags.oneway;
  if (oneway === "yes" || oneway === "1" || oneway === "true") return 1;
  if (oneway === "-1" || oneway === "reverse") return -1;
  return 0;
}

export function rawGraph(osm, seed, options) {
  const { south, west, north, east } = seed.area.bbox;
  const inside = (n) => n.lat >= south && n.lat <= north && n.lon >= west && n.lon <= east;
  const nodes = new Map();
  for (const element of osm.elements) if (element.type === "node") nodes.set(element.id, element);
  const parks = seed.pois
    .filter((poi) => poi.kind === "park" && poi.radiusM)
    .map((poi) => ({ centre: [poi.lng, poi.lat], radiusM: poi.radiusM }));

  // The water's centre lines (the OSM ways with the configured names), each in the order of its nodes. The first
  // map used only the last way of that name; a seed with a `build.water` section uses all of them.
  const water = waterOf(seed);
  const lines = [];
  for (const element of osm.elements) {
    if (element.type === "way" && element.tags?.waterway && water.names.includes(element.tags.name)) {
      lines.push(element.nodes.map((id) => nodes.get(id)).filter(Boolean).map((n) => [n.lon, n.lat]));
    }
  }
  const usable = lines.filter((line) => line.length >= 2);
  const creek = water.legacy ? (usable.length > 0 ? [usable[usable.length - 1]] : []) : usable;
  if (creek.length === 0) fail(`the input has no ${water.label}; the bridges could not be told apart`);
  const extra = { excludeViaducts: Boolean(seed.build?.excludeViaducts), excludeHighways: seed.build?.excludeHighways ?? [] };
  const footBridges = Boolean(seed.build?.footBridges);

  const graph = new Graph();
  const used = { ways: 0, skipped: 0 };
  for (const element of osm.elements) {
    if (element.type !== "way" || !element.tags || element.tags.waterway) continue;
    const members = element.nodes.map((id) => nodes.get(id));
    if (members.some((n) => !n)) {
      used.skipped++;
      continue;
    }
    const mid = members[Math.floor(members.length / 2)];
    let type = classifyWay(element.tags, parks, [mid.lon, mid.lat], options.minorStreets, extra);
    // A named footbridge over the water is a way across it (the old moat bridges are footbridges); one over a road is not.
    if (!type && footBridges && isFootBridge(element.tags) && members.some((n, i) => i > 0 && crossesCreek([members[i - 1].lon, members[i - 1].lat], [n.lon, n.lat], creek, options.creekToleranceM))) type = "bridge";
    if (!type) {
      used.skipped++;
      continue;
    }
    used.ways++;
    const flow = type === "arterial" ? flowOf(element.tags) : 0;
    for (let i = 1; i < members.length; i++) {
      const a = members[i - 1];
      const b = members[i];
      if (!inside(a) || !inside(b)) continue;
      const pa = [a.lon, a.lat];
      const pb = [b.lon, b.lat];
      const river = type === "bridge" && crossesCreek(pa, pb, creek, options.creekToleranceM);
      graph.addNode(`o${a.id}`, a.lon, a.lat);
      graph.addNode(`o${b.id}`, b.lon, b.lat);
      graph.addEdge({ a: `o${a.id}`, b: `o${b.id}`, type, river, flow, name: element.tags.name ?? "", pts: [pa, pb] });
    }
  }
  return { graph, used };
}

/**
 * Park footpaths are mapped as their own network: their gates are rarely a node shared with a street. A group of
 * connected nodes that holds park edges but is not joined to the street network gets up to `maxGates` gate edges
 * (type park) to the nearest street nodes, spaced apart so the park has more than one way in.
 */
export function joinParkGates(graph, options) {
  const ids = [...graph.nodes.keys()];
  const arcs = [];
  for (const edge of graph.edges.values()) arcs.push([edge.a, edge.b], [edge.b, edge.a]);
  const components = stronglyConnectedComponents(ids, arcs);
  const streetEdges = (component) => {
    const set = new Set(component);
    return [...graph.edges.values()].filter((edge) => set.has(edge.a) && edge.type !== "park").length;
  };
  const main = components.reduce((best, component) => (streetEdges(component) > streetEdges(best) ? component : best), components[0]);
  const mainSet = new Set(main);
  const mainNodes = main.map((id) => graph.nodes.get(id)).filter((node) => [...graph.adj.get(node.id)].some((eid) => graph.edges.get(eid).type !== "park"));
  let gates = 0;
  for (const component of components) {
    if (component === main) continue;
    const set = new Set(component);
    if (![...graph.edges.values()].some((edge) => set.has(edge.a) && edge.type === "park")) continue;
    const candidates = [];
    for (const id of component) {
      const from = graph.nodes.get(id);
      for (const to of mainNodes) {
        const d = distanceM([from.lng, from.lat], [to.lng, to.lat]);
        if (d <= options.gateM) candidates.push({ from, to, d });
      }
    }
    candidates.sort((x, y) => x.d - y.d || (x.from.id + x.to.id < y.from.id + y.to.id ? -1 : 1));
    const chosen = [];
    for (const candidate of candidates) {
      if (chosen.length >= options.maxGates) break;
      if (chosen.some((c) => distanceM([c.from.lng, c.from.lat], [candidate.from.lng, candidate.from.lat]) < options.gateSpacingM)) continue;
      if (chosen.some((c) => c.to.id === candidate.to.id)) continue;
      chosen.push(candidate);
    }
    for (const { from, to } of chosen) {
      graph.addEdge({ a: from.id, b: to.id, type: "park", pts: [[from.lng, from.lat], [to.lng, to.lat]] });
      gates++;
    }
    if (chosen.length > 0) for (const id of component) mainSet.add(id);
  }
  return gates;
}

// ---------------------------------------------------------------------------------------------------------------
// Steps 2-4: simplification

/** Replace every degree-2 node whose two edges are of one type by one longer edge. Returns how many nodes went. */
export function contractDegreeTwo(graph) {
  let removed = 0;
  let changed = true;
  while (changed) {
    changed = false;
    for (const id of [...graph.nodes.keys()]) {
      if (!graph.nodes.has(id) || graph.degree(id) !== 2) continue;
      const [e1, e2] = [...graph.adj.get(id)].map((eid) => graph.edges.get(eid));
      if (e1.type !== e2.type) continue;
      const x = graph.other(e1, id);
      const y = graph.other(e2, id);
      if (x === y) continue;
      const first = graph.oriented(e1, x); // x -> id
      const second = graph.oriented(e2, id); // id -> y
      const flow = first.flow === second.flow ? first.flow : 0;
      const merged = {
        a: x,
        b: y,
        type: e1.type,
        river: e1.river || e2.river,
        flow,
        name: e1.name || e2.name,
        pts: [...first.pts, ...second.pts.slice(1)],
      };
      graph.removeNode(id);
      graph.addEdge(merged);
      removed++;
      changed = true;
    }
  }
  return removed;
}

function unionFind(keys) {
  const parent = new Map(keys.map((key) => [key, key]));
  const find = (key) => {
    let root = key;
    while (parent.get(root) !== root) root = parent.get(root);
    while (parent.get(key) !== root) {
      const next = parent.get(key);
      parent.set(key, root);
      key = next;
    }
    return root;
  };
  return { find, union: (a, b) => parent.set(find(a), find(b)) };
}

/** Junctions closer than `mergeM`, or joined by an edge not much longer than that, become one junction. */
export function mergeCloseJunctions(graph, mergeM, shortEdgeM = mergeM * 1.3) {
  const junctions = [...graph.nodes.values()].filter((node) => graph.degree(node.id) !== 2);
  const sets = unionFind(junctions.map((node) => node.id));
  const isJunction = new Set(junctions.map((node) => node.id));
  for (let i = 0; i < junctions.length; i++) {
    for (let j = i + 1; j < junctions.length; j++) {
      if (distanceM([junctions[i].lng, junctions[i].lat], [junctions[j].lng, junctions[j].lat]) < mergeM) sets.union(junctions[i].id, junctions[j].id);
    }
  }
  for (const edge of graph.edges.values()) {
    if (isJunction.has(edge.a) && isJunction.has(edge.b) && polylineLengthM(edge.pts) < shortEdgeM) sets.union(edge.a, edge.b);
  }
  const groups = new Map();
  for (const node of junctions) {
    const root = sets.find(node.id);
    if (!groups.has(root)) groups.set(root, []);
    groups.get(root).push(node);
  }
  const target = new Map(); // old id -> new id
  let merged = 0;
  const created = [];
  for (const [root, members] of groups) {
    if (members.length === 1) {
      target.set(members[0].id, members[0].id);
      continue;
    }
    merged += members.length - 1;
    const lng = members.reduce((sum, n) => sum + n.lng, 0) / members.length;
    const lat = members.reduce((sum, n) => sum + n.lat, 0) / members.length;
    const id = `m${root}`;
    created.push({ id, lng, lat });
    for (const member of members) target.set(member.id, id);
  }
  if (merged === 0) return 0;
  const oldEdges = [...graph.edges.values()];
  for (const edge of oldEdges) graph.removeEdge(edge.id);
  for (const node of [...graph.nodes.values()]) if (target.has(node.id) && target.get(node.id) !== node.id) graph.removeNode(node.id);
  for (const node of created) graph.addNode(node.id, node.lng, node.lat);
  for (const edge of oldEdges) {
    const a = target.get(edge.a) ?? edge.a;
    const b = target.get(edge.b) ?? edge.b;
    if (a === b) continue;
    const pts = edge.pts.map((p) => [...p]);
    pts[0] = [graph.nodes.get(a).lng, graph.nodes.get(a).lat];
    pts[pts.length - 1] = [graph.nodes.get(b).lng, graph.nodes.get(b).lat];
    graph.addEdge({ a, b, type: edge.type, river: edge.river, flow: edge.flow, name: edge.name, pts });
  }
  return merged;
}

/** Drop isolated nodes and dead ends shorter than `deadEndM`, repeatedly. Returns how many nodes went. */
export function pruneDeadEnds(graph, deadEndM) {
  let removed = 0;
  let changed = true;
  while (changed) {
    changed = false;
    for (const id of [...graph.nodes.keys()]) {
      if (!graph.nodes.has(id)) continue;
      const degree = graph.degree(id);
      if (degree === 0) {
        graph.removeNode(id);
        removed++;
        changed = true;
      } else if (degree === 1) {
        const edge = graph.edges.get([...graph.adj.get(id)][0]);
        if (polylineLengthM(edge.pts) < deadEndM) {
          graph.removeNode(id);
          removed++;
          changed = true;
        }
      }
    }
  }
  return removed;
}

/**
 * Strongly connected components of a directed graph (Kosaraju). `arcs` is a list of [from, to]. The game graph is
 * bidirectional, so its components are plain connected components, but the check is made on directed arcs so the
 * "every node reaches every other node" guarantee does not depend on that.
 */
export function stronglyConnectedComponents(nodeIds, arcs) {
  const out = new Map(nodeIds.map((id) => [id, []]));
  const back = new Map(nodeIds.map((id) => [id, []]));
  for (const [from, to] of arcs) {
    out.get(from).push(to);
    back.get(to).push(from);
  }
  const order = [];
  const seen = new Set();
  for (const start of nodeIds) {
    if (seen.has(start)) continue;
    seen.add(start);
    const stack = [[start, 0]];
    while (stack.length > 0) {
      const top = stack[stack.length - 1];
      const next = out.get(top[0])[top[1]++];
      if (next === undefined) {
        order.push(top[0]);
        stack.pop();
      } else if (!seen.has(next)) {
        seen.add(next);
        stack.push([next, 0]);
      }
    }
  }
  const components = [];
  const assigned = new Set();
  for (const start of order.reverse()) {
    if (assigned.has(start)) continue;
    const component = [];
    const stack = [start];
    assigned.add(start);
    while (stack.length > 0) {
      const id = stack.pop();
      component.push(id);
      for (const next of back.get(id)) {
        if (!assigned.has(next)) {
          assigned.add(next);
          stack.push(next);
        }
      }
    }
    components.push(component);
  }
  return components;
}

export function keepLargestComponent(graph) {
  const arcs = [];
  for (const edge of graph.edges.values()) arcs.push([edge.a, edge.b], [edge.b, edge.a]);
  const components = stronglyConnectedComponents([...graph.nodes.keys()], arcs);
  components.sort((x, y) => y.length - x.length || (x[0] < y[0] ? -1 : 1));
  const keep = new Set(components[0] ?? []);
  let removed = 0;
  for (const id of [...graph.nodes.keys()]) {
    if (!keep.has(id)) {
      graph.removeNode(id);
      removed++;
    }
  }
  return removed;
}

// ---------------------------------------------------------------------------------------------------------------
// Step 5: landmarks

export function bindPois(graph, pois, maxBindM) {
  const taken = new Set();
  const bound = [];
  const nodes = [...graph.nodes.values()];
  const parkNodes = new Set();
  for (const edge of graph.edges.values()) {
    if (edge.type !== "park") continue;
    parkNodes.add(edge.a);
    parkNodes.add(edge.b);
  }
  for (const poi of pois) {
    const at = [poi.lng, poi.lat];
    const ranked = nodes
      .map((node) => ({ node, d: distanceM(at, [node.lng, node.lat]) }))
      .sort((x, y) => x.d - y.d || (x.node.id < y.node.id ? -1 : 1));
    // A park is bound to its greenway when one is reasonably near; every other landmark to the closest junction.
    let pool = ranked.filter((entry) => !taken.has(entry.node.id) && entry.d <= maxBindM);
    if (poi.kind === "park") {
      const green = pool.filter((entry) => parkNodes.has(entry.node.id));
      if (green.length > 0 && green[0].d <= pool[0].d + 120) pool = green;
    }
    const choice = pool[0];
    if (!choice) fail(`landmark ${poi.id} (${poi.name}) has no free graph node within ${maxBindM} m`);
    taken.add(choice.node.id);
    bound.push({ poi, node: choice.node.id, distanceM: choice.d });
  }
  return bound;
}

// ---------------------------------------------------------------------------------------------------------------
// Step 6: output

/** Douglas-Peucker on a [lng, lat] polyline; the first and last point always stay. */
export function simplifyShape(points, toleranceM) {
  if (points.length <= 2) return points;
  const keep = new Array(points.length).fill(false);
  keep[0] = keep[points.length - 1] = true;
  const stack = [[0, points.length - 1]];
  while (stack.length > 0) {
    const [lo, hi] = stack.pop();
    let worst = -1;
    let worstD = toleranceM;
    for (let i = lo + 1; i < hi; i++) {
      const d = pointSegmentM(points[i], points[lo], points[hi]);
      if (d > worstD) {
        worst = i;
        worstD = d;
      }
    }
    if (worst >= 0) {
      keep[worst] = true;
      stack.push([lo, worst], [worst, hi]);
    }
  }
  return points.filter((_, i) => keep[i]);
}

const round5 = (value) => Math.round(value * 1e5) / 1e5;

export function buildPack(osm, seed, overrides = {}) {
  const options = { ...DEFAULTS, ...(seed.build?.params ?? {}), ...overrides };
  const { graph, used } = rawGraph(osm, seed, options);
  const gates = joinParkGates(graph, options);
  const report = { gates, rawNodes: graph.nodes.size, rawEdges: graph.edges.size, waysUsed: used.ways, waysSkipped: used.skipped, steps: [] };
  const log = (name, value) => report.steps.push({ step: name, ...value });

  log("contract", { removed: contractDegreeTwo(graph) });
  for (let round = 0; round < 6; round++) {
    const merged = mergeCloseJunctions(graph, options.mergeM, options.shortEdgeM);
    const pruned = pruneDeadEnds(graph, options.deadEndM);
    const contracted = contractDegreeTwo(graph);
    log("merge-prune-contract", { round, merged, pruned, contracted });
    if (merged === 0 && pruned === 0 && contracted === 0) break;
  }
  log("largest-component", { removed: keepLargestComponent(graph) });
  contractDegreeTwo(graph);

  const bound = bindPois(graph, seed.pois, options.maxBindM);

  // Number the nodes in a stable order (west to east, then south to north).
  const ordered = [...graph.nodes.values()].sort((x, y) => x.lng - y.lng || x.lat - y.lat);
  const width = String(ordered.length).length;
  const ids = new Map(ordered.map((node, i) => [node.id, `n${String(i + 1).padStart(Math.max(width, 3), "0")}`]));

  // Keep the one-way "flow" mark on a few long arterial edges only.
  const flowCandidates = [...graph.edges.values()]
    .filter((edge) => edge.type === "arterial" && edge.flow !== 0 && polylineLengthM(edge.pts) >= options.minFlowM)
    .sort((x, y) => polylineLengthM(y.pts) - polylineLengthM(x.pts) || x.id - y.id)
    .slice(0, options.maxFlowEdges);
  const flowKeep = new Set(flowCandidates.map((edge) => edge.id));

  const edges = [...graph.edges.values()].map((edge) => {
    const a = ids.get(edge.a);
    const b = ids.get(edge.b);
    const forward = a < b;
    const pts = forward ? edge.pts : [...edge.pts].reverse();
    const flow = flowKeep.has(edge.id) ? (forward ? edge.flow : -edge.flow) : 0;
    const shape = simplifyShape(pts, options.shapeToleranceM).slice(1, -1).map(([lng, lat]) => [round5(lng), round5(lat)]);
    const entry = { a: forward ? a : b, b: forward ? b : a, t: edge.type, l: Math.round(polylineLengthM(pts)) };
    if (edge.river) entry.river = 1;
    if (flow !== 0) entry.flow = flow;
    if (edge.name) entry.name = edge.name;
    if (shape.length > 0) entry.shape = shape;
    return entry;
  });
  edges.sort((x, y) => (x.a < y.a ? -1 : x.a > y.a ? 1 : x.b < y.b ? -1 : x.b > y.b ? 1 : 0));

  const nodes = ordered.map((node) => ({ id: ids.get(node.id), lng: round5(node.lng), lat: round5(node.lat) }));
  const pois = bound.map(({ poi, node }) => {
    const entry = { id: poi.id, kind: poi.kind, name: poi.name, nameEn: poi.nameEn, lat: poi.lat, lng: poi.lng, node: ids.get(node) };
    return entry;
  });

  const stats = {
    nodes: nodes.length,
    edges: edges.length,
    byType: Object.fromEntries(EDGE_TYPES.map((type) => [type, edges.filter((edge) => edge.t === type).length])),
    riverBridges: edges.filter((edge) => edge.river).length,
    flowEdges: edges.filter((edge) => edge.flow).length,
    totalKm: Math.round(edges.reduce((sum, edge) => sum + edge.l, 0) / 100) / 10,
    pois: { total: pois.length, hub: pois.filter((p) => p.kind === "hub").length, commercial: pois.filter((p) => p.kind === "commercial").length, park: pois.filter((p) => p.kind === "park").length },
  };
  return {
    pack: { nodes, edges, pois, stats },
    report: {
      ...report,
      bound: bound.map(({ poi, node, distanceM: d }) => ({ id: poi.id, node: ids.get(node), distanceM: Math.round(d) })),
      options,
    },
  };
}

export { Fail };
