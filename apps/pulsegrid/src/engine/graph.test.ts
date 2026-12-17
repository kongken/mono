import assert from "node:assert/strict";
import { statSync } from "node:fs";
import { test } from "node:test";
import { SHANGHAI_BUND_PACK as pack } from "../data/shanghai-bund.generated.ts";
import { buildGameGraph, classifyBanks, edgePoints, edgeSpeedFactor, findPath, lengthsFrom, nearestNode, pointOnEdge, routeFeatures } from "./graph.ts";
import { EDGE_SPEED, FLOW_SPEED } from "./constants.ts";
import type { GameGraph } from "./types.ts";

const graph = buildGameGraph(pack);
const { bbox } = pack.meta.area;

test("node ids are unique and every node lies inside the battlefield", () => {
  const ids = new Set(pack.nodes.map((node) => node.id));
  assert.equal(ids.size, pack.nodes.length);
  for (const node of pack.nodes) {
    assert.ok(node.lat >= bbox.south && node.lat <= bbox.north && node.lng >= bbox.west && node.lng <= bbox.east, `${node.id} is outside the bounding box`);
  }
  for (const edge of pack.edges) for (const [lng, lat] of edge.shape ?? []) assert.ok(lat >= bbox.south - 0.001 && lat <= bbox.north + 0.001 && lng >= bbox.west - 0.001 && lng <= bbox.east + 0.001);
});

test("the pack has 150 to 300 junctions and stays well under 200 KB", () => {
  assert.ok(pack.nodes.length >= 150 && pack.nodes.length <= 300, `${pack.nodes.length} nodes`);
  assert.equal(pack.meta.stats.nodes, pack.nodes.length);
  assert.equal(pack.meta.stats.edges, pack.edges.length);
  const bytes = statSync(new URL("../data/shanghai-bund.generated.ts", import.meta.url)).size;
  assert.ok(bytes < 200 * 1024, `${bytes} bytes`);
});

test("edges refer to known nodes, have a known type, no duplicates, and a length that matches their shape", () => {
  const seen = new Set<string>();
  for (const [i, edge] of pack.edges.entries()) {
    assert.ok(["bridge", "arterial", "park", "street"].includes(edge.t));
    const key = [edge.a, edge.b].sort().join("|");
    assert.ok(!seen.has(key), `duplicate edge ${key}`);
    seen.add(key);
    assert.notEqual(edge.a, edge.b);
    const g = graph.edges[i];
    assert.ok(Math.abs(g.length - edge.l) <= Math.max(2, edge.l * 0.02), `${edge.a}-${edge.b}: pack says ${edge.l} m, shape is ${g.length.toFixed(1)} m`);
    assert.ok(g.length >= 3, "no zero-length edges");
  }
});

test("the biggest strongly connected component is the whole graph, in both directions", () => {
  for (const origin of [0, 77, graph.nodes.length - 1]) {
    const dist = lengthsFrom(graph, origin);
    for (const node of graph.nodes) assert.ok(Number.isFinite(dist[node.index]), `${node.id} is not reachable from ${graph.nodes[origin].id}`);
  }
  for (const node of graph.nodes) assert.ok(graph.adj[node.index].length >= 1);
});

test("Suzhou Creek bridges are the chokepoints between two banks", () => {
  const river = graph.edges.filter((edge) => edge.river);
  assert.ok(river.length >= 6, `${river.length} creek bridges`);
  for (const edge of river) assert.equal(edge.type, "bridge");
  const names = river.map((edge) => edge.name).join(" ");
  assert.match(names, /外白渡桥/);
  assert.match(names, /四川路桥/);
  assert.match(names, /乍浦路桥/);
  assert.match(names, /河南/);
  assert.match(names, /福建/);
  // Without the creek bridges the graph falls into exactly two banks, and all of them join across the bridges.
  const banks = new Set(graph.bank);
  assert.deepEqual([...banks].sort(), [0, 1]);
  for (const edge of river) assert.notEqual(graph.bank[edge.a], graph.bank[edge.b], `${edge.name} does not cross`);
  const bankNodes = [0, 1].map((bank) => graph.nodes.filter((node) => graph.bank[node.index] === bank).length);
  assert.ok(bankNodes[0] >= 40 && bankNodes[1] >= 40, `banks hold ${bankNodes.join(" and ")} junctions`);
});

test("landmark quotas, unique bound nodes, and every bank has some of each", () => {
  const kinds = (kind: string) => pack.pois.filter((poi) => poi.kind === kind).length;
  assert.ok(pack.pois.length >= 18 && pack.pois.length <= 22);
  assert.ok(kinds("hub") >= 5 && kinds("hub") <= 7, `hubs ${kinds("hub")}`);
  assert.ok(kinds("commercial") >= 7 && kinds("commercial") <= 8, `commercial ${kinds("commercial")}`);
  assert.ok(kinds("park") >= 5 && kinds("park") <= 6, `parks ${kinds("park")}`);
  assert.equal(new Set(pack.pois.map((poi) => poi.id)).size, pack.pois.length);
  assert.equal(new Set(pack.pois.map((poi) => poi.node)).size, pack.pois.length, "two landmarks share a node");
  const ids = new Set(pack.nodes.map((node) => node.id));
  for (const poi of pack.pois) {
    assert.ok(ids.has(poi.node), `${poi.id} is bound to an unknown node`);
    assert.ok(poi.lat >= bbox.south && poi.lat <= bbox.north && poi.lng >= bbox.west && poi.lng <= bbox.east, `${poi.id} is outside the area`);
    const bound = graph.nodes[graph.nodeIndex.get(poi.node)!];
    const d = Math.hypot(...[bound.lng - poi.lng, bound.lat - poi.lat].map((v, i) => v * (i === 0 ? 95000 : 110574)));
    assert.ok(d < 300, `${poi.id} is bound ${d.toFixed(0)} m away`);
  }
  const banks = graph.pois.map((poi) => graph.bank[poi.node]);
  assert.ok(banks.includes(0) && banks.includes(1));
  // The playable edge types all exist, and the flow marks are few.
  for (const type of ["bridge", "arterial", "park", "street"] as const) assert.ok(pack.edges.some((edge) => edge.t === type), `no ${type} edge`);
  assert.ok(pack.edges.filter((edge) => edge.flow).length <= 14);
  assert.ok(graph.edges.filter((edge) => edge.flow !== 0).every((edge) => edge.type === "arterial"));
});

test("the pack records where its data came from and under which licence", () => {
  assert.equal(pack.meta.source.license, "ODbL 1.0");
  assert.match(pack.meta.source.attribution, /OpenStreetMap/);
  assert.match(pack.meta.source.retrieved, /^\d{4}-\d{2}-\d{2}$/);
  assert.match(pack.meta.source.inputSha256, /^[0-9a-f]{64}$/);
});

// ---- A* ------------------------------------------------------------------------------------------------------------------

/** Plain Dijkstra on travel effort, to check A* against. */
function dijkstraEffort(g: GameGraph, from: number, to: number, cost = (e: GameGraph["edges"][number], dir: 1 | -1) => e.length / edgeSpeedFactor(e, dir)): number {
  const dist = new Array<number>(g.nodes.length).fill(Infinity);
  const done = new Array<boolean>(g.nodes.length).fill(false);
  dist[from] = 0;
  for (;;) {
    let at = -1;
    for (let i = 0; i < dist.length; i++) if (!done[i] && (at === -1 || dist[i] < dist[at])) at = i;
    if (at === -1 || dist[at] === Infinity) break;
    done[at] = true;
    if (at === to) break;
    for (const arc of g.adj[at]) dist[arc.to] = Math.min(dist[arc.to], dist[at] + cost(g.edges[arc.edge], arc.dir));
  }
  return dist[to];
}

test("A* finds the cheapest road: same cost as Dijkstra on many pairs, and the path is walkable", () => {
  let checked = 0;
  for (let i = 0; i < graph.nodes.length; i += 17) {
    for (let j = 5; j < graph.nodes.length; j += 41) {
      if (i === j) continue;
      const path = findPath(graph, i, j)!;
      assert.ok(path, "reachable");
      assert.ok(Math.abs(path.cost - dijkstraEffort(graph, i, j)) < 1e-6, `${i}->${j}`);
      assert.equal(path.nodes[0], i);
      assert.equal(path.nodes[path.nodes.length - 1], j);
      let at = i;
      for (const leg of path.legs) {
        const edge = graph.edges[leg.edge];
        assert.equal(leg.dir === 1 ? edge.a : edge.b, at);
        at = leg.dir === 1 ? edge.b : edge.a;
      }
      assert.equal(at, j);
      checked++;
    }
  }
  assert.ok(checked > 100);
  assert.equal(findPath(graph, 3, 3)!.legs.length, 0);
});

test("a faster greenway or main road can beat a shorter street, and a custom cost reroutes", () => {
  // Find a pair for which the fastest road is not the shortest one.
  let found = false;
  for (let i = 0; i < graph.nodes.length && !found; i += 7) {
    const dist = lengthsFrom(graph, i);
    for (let j = i + 1; j < graph.nodes.length && !found; j += 9) {
      const path = findPath(graph, i, j)!;
      if (path.length > dist[j] + 20) found = true;
    }
  }
  assert.ok(found, "the speed factors never change a route");
  // Forbidding the creek bridges (a huge cost) separates the banks.
  const a = graph.pois.find((poi) => poi.id === "hub-nanjing-east")!.node;
  const b = graph.pois.find((poi) => poi.id === "hub-tiantong")!.node;
  const via = findPath(graph, a, b)!;
  assert.ok(routeFeatures(graph, via.legs).river, "the way across the creek is a bridge");
  const blocked = findPath(graph, a, b, { cost: (edge, dir) => (edge.river ? 1e9 : edge.length / edgeSpeedFactor(edge, dir)) })!;
  assert.ok(blocked.cost >= 1e9);
  const avoid = findPath(graph, a, a, {})!;
  assert.equal(avoid.cost, 0);
});

test("edge speed factors: greenways are fastest, a flow mark helps one way only", () => {
  assert.ok(EDGE_SPEED.park > EDGE_SPEED.arterial && EDGE_SPEED.arterial > EDGE_SPEED.street);
  const flow = graph.edges.find((edge) => edge.flow !== 0)!;
  const along = flow.flow as 1 | -1;
  assert.equal(edgeSpeedFactor(flow, along), EDGE_SPEED.arterial * FLOW_SPEED);
  assert.equal(edgeSpeedFactor(flow, along === 1 ? -1 : 1), EDGE_SPEED.arterial);
});

test("positions along an edge follow its shape from either end; the nearest node is found", () => {
  for (const edge of graph.edges.slice(0, 60)) {
    const start = pointOnEdge(edge, 1, 0);
    const end = pointOnEdge(edge, 1, edge.length);
    assert.ok(Math.hypot(start.x - graph.nodes[edge.a].x, start.y - graph.nodes[edge.a].y) < 0.01);
    assert.ok(Math.hypot(end.x - graph.nodes[edge.b].x, end.y - graph.nodes[edge.b].y) < 0.01);
    const back = pointOnEdge(edge, -1, 0);
    assert.ok(Math.hypot(back.x - end.x, back.y - end.y) < 0.01);
    assert.equal(edgePoints(edge, -1)[0], edge.pts[edge.pts.length - 1]);
  }
  const node = graph.nodes[40];
  assert.deepEqual(nearestNode(graph, { x: node.x + 3, y: node.y - 2 }).node, 40);
  assert.equal(classifyBanks(graph).length, graph.nodes.length);
});
