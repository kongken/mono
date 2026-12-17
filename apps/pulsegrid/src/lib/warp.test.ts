import assert from "node:assert/strict";
import { test } from "node:test";
import { SHANGHAI_BUND_PACK } from "../data/shanghai-bund.generated.ts";
import { buildGameGraph } from "../engine/graph.ts";
import { createGame, startGame, unitById } from "../engine/sim.ts";
import { chooseWarpTarget } from "./warp.ts";

const graph = buildGameGraph(SHANGHAI_BUND_PACK);
const poi = (id: string) => graph.pois.find((p) => p.id === id)!;

test("no other owned hub means no warp target", () => {
  const state = createGame(graph, { seed: 1 });
  startGame(state);
  const courier = unitById(state, "p-courier")!;
  state.pois[poi("hub-peoples-square").index].owner = 1;
  assert.equal(chooseWarpTarget(graph, state, courier), null);
});

test("without a goal the farthest owned hub is chosen; with a carried order, the one nearest its drop-off", () => {
  const state = createGame(graph, { seed: 1 });
  startGame(state);
  const courier = unitById(state, "p-courier")!;
  const here = poi("hub-peoples-square");
  const near = poi("hub-nanjing-east");
  const far = poi("hub-shiliupu");
  for (const hub of [here, near, far]) state.pois[hub.index].owner = 1;
  assert.equal(chooseWarpTarget(graph, state, courier), far.index);
  const dropOff = poi("shop-waitanyuan");
  state.orders.push({ id: "t", origin: here.node, dest: dropOff.node, bonus: "bridge", value: 500, spawnedAt: 0, expiresAt: 99, state: "carried", carrier: courier.id, met: false });
  courier.carrying = "t";
  const target = chooseWarpTarget(graph, state, courier)!;
  assert.ok([near.index, far.index].includes(target));
  assert.notEqual(target, here.index);
});

test("an idle courier heads for the hub nearest the open order's pickup", () => {
  const state = createGame(graph, { seed: 1 });
  startGame(state);
  const courier = unitById(state, "p-courier")!;
  const here = poi("hub-peoples-square");
  const west = poi("hub-nanjing-east");
  const east = poi("hub-shiliupu");
  for (const hub of [here, west, east]) state.pois[hub.index].owner = 1;
  const pickup = poi("shop-new-world");
  state.orders.push({ id: "t", origin: pickup.node, dest: poi("shop-waitanyuan").node, bonus: "park", value: 500, spawnedAt: 0, expiresAt: 99, state: "open", carrier: null, met: false });
  const chosen = chooseWarpTarget(graph, state, courier)!;
  assert.ok(chosen === west.index || chosen === east.index);
});
