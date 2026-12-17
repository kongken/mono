import assert from "node:assert/strict";
import { test } from "node:test";
import { SHANGHAI_BUND_PACK } from "../data/shanghai-bund.generated.ts";
import { DT, JAM_COST, WARP_COST } from "../engine/constants.ts";
import { buildGameGraph } from "../engine/graph.ts";
import { createGame, recomputeZones, startGame, stepGame, unitById } from "../engine/sim.ts";
import { formatClock, makeHud, makeSummary, unitStatus } from "./hud.ts";

const graph = buildGameGraph(SHANGHAI_BUND_PACK);
const poi = (id: string) => graph.pois.find((p) => p.id === id)!;

test("the clock counts down in whole seconds and never goes below 0:00", () => {
  assert.equal(formatClock(300), "5:00");
  assert.equal(formatClock(299.95), "5:00");
  assert.equal(formatClock(272), "4:32");
  assert.equal(formatClock(0.1), "0:01");
  assert.equal(formatClock(0), "0:00");
  assert.equal(formatClock(-3), "0:00");
});

test("the HUD snapshot reports score, rate, energy, orders and skill state", () => {
  const state = createGame(graph, { seed: 5 });
  startGame(state);
  const hud0 = makeHud(graph, state);
  assert.equal(hud0.clock, "5:00");
  assert.equal(hud0.energy, 40);
  assert.equal(hud0.orders.length, 0);
  assert.equal(hud0.skills.boost.reason, "先选中一个单位");
  assert.equal(hud0.skills.warp.reason, "先选中一个单位");
  state.pois[poi("hub-peoples-square").index].owner = 1;
  recomputeZones(graph, state);
  for (let i = 0; i < 130; i++) stepGame(graph, state);
  const courier = unitById(state, "p-courier")!;
  const hud = makeHud(graph, state, courier);
  assert.equal(hud.status, "running");
  assert.equal(hud.clock, "4:47");
  assert.ok(hud.rate.player > 0 && hud.control.player > 0 && hud.total.player === hud.control.player + hud.delivery.player);
  assert.equal(hud.orders.length, 1, "the first order has appeared at 12 s");
  assert.equal(hud.orders[0].state, "open");
  assert.match(hud.orders[0].bonus, /苏州河/);
  assert.ok(hud.orders[0].payout >= 750);
  assert.ok(hud.orders[0].secondsLeft > 70);
  assert.equal(hud.skills.boost.cost, 20);
  assert.equal(hud.skills.boost.reason, null, "20 energy of 40+ is there");
  // By now both units have taken the hubs they started on, so a courier standing on one can warp to the other.
  assert.equal(hud.owned.player, 2);
  assert.equal(hud.skills.warp.reason, null);
});

test("skills say why they cannot be used", () => {
  const state = createGame(graph, { seed: 5 });
  startGame(state);
  state.energy.player = JAM_COST - 1;
  assert.equal(makeHud(graph, state).skills.jam.reason, "能量不足");
  state.energy.player = 100;
  assert.equal(makeHud(graph, state).skills.jam.reason, null);
  const patrol = unitById(state, "p-patrol")!;
  patrol.x += 0;
  state.ready.player.jam = state.time + 5;
  assert.equal(makeHud(graph, state).skills.jam.reason, "冷却中");
  assert.equal(makeHud(graph, state).skills.jam.cooldown, 5);
  // Warp: two hubs, standing on one.
  const a = poi("hub-peoples-square");
  const b = poi("hub-tiantong");
  state.pois[a.index].owner = 1;
  state.pois[b.index].owner = 1;
  const courier = unitById(state, "p-courier")!;
  assert.equal(makeHud(graph, state, courier).skills.warp.reason, null);
  courier.leg = { edge: 0, dir: 1, along: 3 };
  assert.equal(makeHud(graph, state, courier).skills.warp.reason, "需要停在己方枢纽站");
  state.energy.player = WARP_COST - 1;
  courier.leg = null;
  assert.equal(makeHud(graph, state, courier).skills.warp.reason, "能量不足");
  assert.ok(DT > 0);
});

test("unit status says what the unit is doing", () => {
  const state = createGame(graph, { seed: 5 });
  startGame(state);
  const courier = unitById(state, "p-courier")!;
  assert.match(unitStatus(graph, state, courier), /占领 人民广场站/);
  state.pois[poi("hub-peoples-square").index].owner = 1;
  assert.match(unitStatus(graph, state, courier), /驻守/);
  courier.route = [{ edge: 0, dir: 1 }];
  assert.equal(unitStatus(graph, state, courier), "移动中");
  courier.route = [];
  courier.carrying = "o1";
  assert.equal(unitStatus(graph, state, courier), "带单送货");
});

test("the end summary adds up and lists the landmarks each side holds", () => {
  const state = createGame(graph, { seed: 5 });
  startGame(state);
  for (let i = 0; i < 400; i++) stepGame(graph, state);
  const summary = makeSummary(graph, state);
  assert.equal(summary.player.total, summary.player.control + summary.player.delivery);
  assert.equal(summary.ai.total, summary.ai.control + summary.ai.delivery);
  assert.equal(summary.winner, null, "still running");
  assert.ok(summary.player.pois.length >= 1);
  assert.ok(summary.player.pois.every((name) => graph.pois.some((p) => p.name === name)));
  assert.deepEqual(summary.player.pois.filter((name) => summary.ai.pois.includes(name)), []);
});
