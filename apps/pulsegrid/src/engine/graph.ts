import { EDGE_SPEED, FLOW_SPEED, MAX_EDGE_SPEED } from "./constants.ts";
import { rulesFor } from "./areas.ts";
import type { Arc, AreaRules, Dir, GEdge, GNode, GPoi, GameGraph, GraphPack, Leg, Pt } from "./types.ts";

const M_PER_DEG_LAT = 110574;
const M_PER_DEG_LNG_AT_EQUATOR = 111320;

/** Local flat projection around the area's centre: metres east (x) and north (y). */
export function makeProjection(centre: { lng: number; lat: number }) {
  const kx = Math.cos((centre.lat * Math.PI) / 180) * M_PER_DEG_LNG_AT_EQUATOR;
  return {
    project: (lng: number, lat: number): Pt => ({ x: (lng - centre.lng) * kx, y: (lat - centre.lat) * M_PER_DEG_LAT }),
    unproject: (p: Pt): [number, number] => [centre.lng + p.x / kx, centre.lat + p.y / M_PER_DEG_LAT],
  };
}

export function buildGameGraph(pack: GraphPack, rules: AreaRules = rulesFor(pack)): GameGraph {
  const { bbox } = pack.meta.area;
  const projection = makeProjection({ lng: (bbox.west + bbox.east) / 2, lat: (bbox.south + bbox.north) / 2 });
  const nodes: GNode[] = pack.nodes.map((node, index) => ({ index, id: node.id, lng: node.lng, lat: node.lat, ...projection.project(node.lng, node.lat) }));
  const nodeIndex = new Map(nodes.map((node) => [node.id, node.index]));
  const need = (id: string): number => {
    const index = nodeIndex.get(id);
    if (index === undefined) throw new Error(`graph pack names an unknown node ${id}`);
    return index;
  };

  const edges: GEdge[] = pack.edges.map((edge, index) => {
    const a = need(edge.a);
    const b = need(edge.b);
    const pts: Pt[] = [nodes[a], ...(edge.shape ?? []).map(([lng, lat]) => projection.project(lng, lat)), nodes[b]].map((p) => ({ x: p.x, y: p.y }));
    const cum = [0];
    for (let i = 1; i < pts.length; i++) cum.push(cum[i - 1] + Math.hypot(pts[i].x - pts[i - 1].x, pts[i].y - pts[i - 1].y));
    return { index, a, b, type: edge.t, river: edge.river === 1, flow: edge.flow ?? 0, name: edge.name ?? "", length: cum[cum.length - 1], pts, cum };
  });

  const adj: Arc[][] = nodes.map(() => []);
  for (const edge of edges) {
    adj[edge.a].push({ to: edge.b, edge: edge.index, dir: 1 });
    adj[edge.b].push({ to: edge.a, edge: edge.index, dir: -1 });
  }

  const pois: GPoi[] = pack.pois.map((poi, index) => ({ index, id: poi.id, kind: poi.kind, name: poi.name, nameEn: poi.nameEn, node: need(poi.node), lng: poi.lng, lat: poi.lat }));
  const poiAtNode = new Map(pois.map((poi) => [poi.node, poi.index]));

  const graph: GameGraph = {
    pack,
    rules,
    nodes,
    nodeIndex,
    edges,
    adj,
    pois,
    poiAtNode,
    poiDistance: [],
    bank: new Int8Array(nodes.length),
    toLngLat: projection.unproject,
  };
  graph.poiDistance = pois.map((poi) => {
    const dist = lengthsFrom(graph, poi.node);
    return pois.map((other) => dist[other.node]);
  });
  graph.bank = classifyBanks(graph);
  return graph;
}

/** Network distance in metres from one node to every node (Dijkstra on length). */
export function lengthsFrom(graph: GameGraph, from: number): Float64Array {
  const dist = new Float64Array(graph.nodes.length).fill(Infinity);
  dist[from] = 0;
  const heap = new MinHeap();
  heap.push(from, 0);
  while (heap.size > 0) {
    const { id, key } = heap.pop();
    if (key > dist[id]) continue;
    for (const arc of graph.adj[id]) {
      const next = key + graph.edges[arc.edge].length;
      if (next < dist[arc.to]) {
        dist[arc.to] = next;
        heap.push(arc.to, next);
      }
    }
  }
  return dist;
}

/**
 * Which bank of the map's water every node is on: the groups of nodes left when the water bridges are taken away.
 * The biggest group (Suzhou Creek's south bank) is 0, the second (its north bank) is 1; anything smaller joins the
 * nearest. On a map where the water does not split the roads there is one group and every node is 0.
 */
export function classifyBanks(graph: GameGraph): Int8Array {
  const group = new Int32Array(graph.nodes.length).fill(-1);
  const sizes: number[] = [];
  for (const start of graph.nodes) {
    if (group[start.index] !== -1) continue;
    const id = sizes.length;
    let size = 0;
    const stack = [start.index];
    group[start.index] = id;
    while (stack.length > 0) {
      const at = stack.pop()!;
      size++;
      for (const arc of graph.adj[at]) {
        if (graph.edges[arc.edge].river || group[arc.to] !== -1) continue;
        group[arc.to] = id;
        stack.push(arc.to);
      }
    }
    sizes.push(size);
  }
  const order = sizes.map((size, id) => ({ size, id })).sort((x, y) => y.size - x.size || x.id - y.id);
  const bank = new Int8Array(graph.nodes.length).fill(-1);
  const south = order[0]?.id;
  const north = order[1]?.id;
  for (const node of graph.nodes) bank[node.index] = group[node.index] === south ? 0 : group[node.index] === north ? 1 : -1;
  // Stragglers take the bank of the closest node that has one.
  for (const node of graph.nodes) {
    if (bank[node.index] !== -1) continue;
    let best = Infinity;
    for (const other of graph.nodes) {
      if (bank[other.index] === -1) continue;
      const d = Math.hypot(other.x - node.x, other.y - node.y);
      if (d < best) {
        best = d;
        bank[node.index] = bank[other.index];
      }
    }
  }
  return bank;
}

// ---- positions --------------------------------------------------------------------------------------------------

/** The point `along` metres from the start of an edge walked in direction `dir`. */
export function pointOnEdge(edge: GEdge, dir: Dir, along: number): Pt {
  const s = dir === 1 ? along : edge.length - along;
  const clamped = Math.max(0, Math.min(edge.length, s));
  let i = 1;
  while (i < edge.cum.length - 1 && edge.cum[i] < clamped) i++;
  const from = edge.pts[i - 1];
  const to = edge.pts[i];
  const span = edge.cum[i] - edge.cum[i - 1];
  const t = span === 0 ? 0 : (clamped - edge.cum[i - 1]) / span;
  return { x: from.x + (to.x - from.x) * t, y: from.y + (to.y - from.y) * t };
}

/** The shape of an edge as walked in direction `dir`. */
export function edgePoints(edge: GEdge, dir: Dir): Pt[] {
  return dir === 1 ? edge.pts : [...edge.pts].reverse();
}

export function nearestNode(graph: GameGraph, p: Pt): { node: number; distance: number } {
  let best = -1;
  let bestD = Infinity;
  for (const node of graph.nodes) {
    const d = Math.hypot(node.x - p.x, node.y - p.y);
    if (d < bestD) {
      bestD = d;
      best = node.index;
    }
  }
  return { node: best, distance: bestD };
}

// ---- speed and cost -----------------------------------------------------------------------------------------------

/** How fast a unit moves on an edge in one direction compared to a plain street. */
export function edgeSpeedFactor(edge: GEdge, dir: Dir): number {
  const flow = edge.flow !== 0 && edge.flow === dir ? FLOW_SPEED : 1;
  return EDGE_SPEED[edge.type] * flow;
}

// ---- A* ---------------------------------------------------------------------------------------------------------------

export interface PathOptions {
  /** Cost of walking the whole edge in a direction; defaults to the travel time at unit speed (length / factor). */
  cost?: (edge: GEdge, dir: Dir) => number;
  /** A lower bound of the cost per metre of straight-line distance, so the estimate never overshoots. */
  minCostPerMetre?: number;
}

export interface Path {
  nodes: number[];
  legs: Leg[];
  /** The cost the search minimised. */
  cost: number;
  /** Length in metres. */
  length: number;
  /** Travel time in seconds at 1 m/s per speed factor, i.e. length divided by the factors; multiply by 1 / unit speed. */
  effort: number;
}

class MinHeap {
  private ids: number[] = [];
  private keys: number[] = [];
  get size() {
    return this.ids.length;
  }
  push(id: number, key: number) {
    let i = this.ids.length;
    this.ids.push(id);
    this.keys.push(key);
    while (i > 0) {
      const parent = (i - 1) >> 1;
      if (this.keys[parent] <= this.keys[i]) break;
      this.swap(i, parent);
      i = parent;
    }
  }
  pop(): { id: number; key: number } {
    const top = { id: this.ids[0], key: this.keys[0] };
    const lastId = this.ids.pop()!;
    const lastKey = this.keys.pop()!;
    if (this.ids.length > 0) {
      this.ids[0] = lastId;
      this.keys[0] = lastKey;
      let i = 0;
      for (;;) {
        const l = 2 * i + 1;
        const r = l + 1;
        let m = i;
        if (l < this.ids.length && this.keys[l] < this.keys[m]) m = l;
        if (r < this.ids.length && this.keys[r] < this.keys[m]) m = r;
        if (m === i) break;
        this.swap(i, m);
        i = m;
      }
    }
    return top;
  }
  private swap(i: number, j: number) {
    [this.ids[i], this.ids[j]] = [this.ids[j], this.ids[i]];
    [this.keys[i], this.keys[j]] = [this.keys[j], this.keys[i]];
  }
}

/**
 * A* from one node to another. The default cost is travel time (length over the road's speed factor), so a faster
 * main road or greenway can beat a shorter street. The straight-line estimate is divided by the best speed factor
 * any road gives, which keeps it a true lower bound; a custom `cost` must pass a matching `minCostPerMetre`.
 */
export function findPath(graph: GameGraph, from: number, to: number, options: PathOptions = {}): Path | null {
  const cost = options.cost ?? ((edge: GEdge, dir: Dir) => edge.length / edgeSpeedFactor(edge, dir));
  const perMetre = options.minCostPerMetre ?? 1 / MAX_EDGE_SPEED;
  const goal = graph.nodes[to];
  const estimate = (node: number) => Math.hypot(graph.nodes[node].x - goal.x, graph.nodes[node].y - goal.y) * perMetre;
  const best = new Float64Array(graph.nodes.length).fill(Infinity);
  const came: (Arc & { from: number })[] = new Array(graph.nodes.length);
  const closed = new Uint8Array(graph.nodes.length);
  best[from] = 0;
  const heap = new MinHeap();
  heap.push(from, estimate(from));
  while (heap.size > 0) {
    const { id } = heap.pop();
    if (closed[id]) continue;
    closed[id] = 1;
    if (id === to) break;
    for (const arc of graph.adj[id]) {
      if (closed[arc.to]) continue;
      const edge = graph.edges[arc.edge];
      const next = best[id] + cost(edge, arc.dir);
      if (next < best[arc.to]) {
        best[arc.to] = next;
        came[arc.to] = { ...arc, from: id };
        heap.push(arc.to, next + estimate(arc.to));
      }
    }
  }
  if (best[to] === Infinity) return null;
  const nodes = [to];
  const legs: Leg[] = [];
  let length = 0;
  let effort = 0;
  for (let at = to; at !== from; ) {
    const step = came[at];
    const edge = graph.edges[step.edge];
    legs.push({ edge: step.edge, dir: step.dir });
    length += edge.length;
    effort += edge.length / edgeSpeedFactor(edge, step.dir);
    at = step.from;
    nodes.push(at);
  }
  nodes.reverse();
  legs.reverse();
  return { nodes, legs, cost: best[to], length, effort };
}

/** Whether a set of legs uses a water bridge or a park greenway, and the water bridge names. */
export function routeFeatures(graph: GameGraph, legs: Leg[]): { river: boolean; park: boolean; bridges: string[] } {
  const bridges: string[] = [];
  let park = false;
  for (const leg of legs) {
    const edge = graph.edges[leg.edge];
    if (edge.river) bridges.push(edge.name || graph.rules.waterBridge);
    if (edge.type === "park") park = true;
  }
  return { river: bridges.length > 0, park, bridges };
}
