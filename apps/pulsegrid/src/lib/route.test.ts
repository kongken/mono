import assert from "node:assert/strict";
import { test } from "node:test";
import { SHANGHAI_BUND_PACK } from "../data/shanghai-bund.generated.ts";
import { buildGameGraph } from "../engine/graph.ts";
import { createGame, planMove, startGame, unitById } from "../engine/sim.ts";
import { formatEta, pickNode, planLine, summarisePlan, unitRouteLine } from "./route.ts";

const graph = buildGameGraph(SHANGHAI_BUND_PACK);
const poi = (id: string) => graph.pois.find((p) => p.id === id)!;

test("the preview line starts at the unit and ends on the destination node", () => {
  const state = createGame(graph, { seed: 3 });
  startGame(state);
  const courier = unitById(state, "p-courier")!;
  const dest = poi("shop-nanjing-road");
  const plan = planMove(graph, courier, dest.node)!;
  const line = planLine(graph, courier, plan);
  assert.ok(line.length >= 2);
  const end = graph.nodes[dest.node];
  assert.ok(Math.abs(line[line.length - 1][0] - end.lng) < 1e-6 && Math.abs(line[line.length - 1][1] - end.lat) < 1e-6);
  const start = graph.nodes[courier.node];
  assert.ok(Math.abs(line[0][0] - start.lng) < 1e-6);
  assert.deepEqual(unitRouteLine(graph, courier), [graph.toLngLat({ x: courier.x, y: courier.y })], "an idle unit has no route to draw");
});

test("a unit part-way along a road gets a line from where it is", () => {
  const state = createGame(graph, { seed: 3 });
  startGame(state);
  const courier = unitById(state, "p-courier")!;
  const edge = graph.edges.find((e) => e.length > 120)!;
  courier.node = -1;
  courier.leg = { edge: edge.index, dir: 1, along: 40 };
  const here = { x: edge.pts[0].x, y: edge.pts[0].y };
  courier.x = here.x;
  courier.y = here.y;
  const plan = planMove(graph, courier, edge.b)!;
  const line = planLine(graph, courier, plan);
  const b = graph.nodes[edge.b];
  assert.ok(Math.abs(line[line.length - 1][0] - b.lng) < 1e-6);
  // The first point is on the road 40 m in, not at its start.
  const first = graph.nodes[edge.a];
  assert.ok(Math.abs(line[0][0] - first.lng) > 1e-7 || Math.abs(line[0][1] - first.lat) > 1e-7);
});

test("a preview names the destination and says whether a carried order's bonus is earned", () => {
  const state = createGame(graph, { seed: 3 });
  startGame(state);
  const courier = unitById(state, "p-courier")!;
  const dest = poi("shop-nanjing-road");
  const plain = summarisePlan(graph, state, courier, planMove(graph, courier, dest.node)!);
  assert.equal(plain.destination, dest.name);
  assert.equal(plain.bonus.state, "none");
  assert.equal(plain.payout, null);
  assert.ok(plain.seconds > 0 && plain.metres > 0);

  // A bridge order from the south bank to the north bank: a route over a creek bridge earns the bonus.
  const south = graph.pois.find((p) => graph.bank[p.node] === 0 && p.kind !== "park")!;
  const north = graph.pois.find((p) => graph.bank[p.node] === 1 && p.kind !== "park")!;
  state.orders.push({ id: "t1", origin: south.node, dest: north.node, bonus: "bridge", value: 500, spawnedAt: 0, expiresAt: 99, state: "carried", carrier: courier.id, met: false });
  courier.carrying = "t1";
  courier.node = south.node;
  const crossing = summarisePlan(graph, state, courier, planMove(graph, courier, north.node)!);
  assert.equal(crossing.bonus.state, "earned");
  assert.equal(crossing.payout, 750);
  assert.match(crossing.bonus.text, /苏州河桥梁/);
  state.orders[0].met = true;
  assert.equal(summarisePlan(graph, state, courier, planMove(graph, courier, north.node)!).bonus.state, "met");
});

test("ETAs read in seconds, then minutes", () => {
  assert.equal(formatEta(0.2), "1 秒");
  assert.equal(formatEta(37.4), "37 秒");
  assert.equal(formatEta(65), "1 分 05 秒");
});

test("a pointer picks the nearest node inside the radius and nothing outside it", () => {
  const nodes = [
    { index: 0, x: 100, y: 100 },
    { index: 1, x: 130, y: 100 },
    { index: 2, x: 400, y: 400 },
  ];
  assert.equal(pickNode(nodes, { x: 118, y: 100 }, 28), 1);
  assert.equal(pickNode(nodes, { x: 112, y: 100 }, 28), 0);
  assert.equal(pickNode(nodes, { x: 250, y: 250 }, 28), null);
  assert.equal(pickNode(nodes, { x: 250, y: 250 }, 400), 1);
  assert.equal(pickNode([], { x: 0, y: 0 }, 50), null);
});
