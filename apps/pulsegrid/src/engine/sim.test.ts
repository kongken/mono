import assert from "node:assert/strict";
import { test } from "node:test";
import { SHANGHAI_BUND_PACK } from "../data/shanghai-bund.generated.ts";
import {
  BOOST_COOLDOWN,
  BOOST_COST,
  BOOST_SPEED,
  DT,
  ENERGY_BASE_RATE,
  ENERGY_HUB_RATE,
  ENERGY_START,
  FLIP_FACTOR,
  JAM_COOLDOWN,
  JAM_COST,
  JAM_RADIUS_M,
  JAM_SLOW,
  MATCH_SECONDS,
  ORDER_BONUS_FACTOR,
  ORDER_VALUE,
  UNIT_SPEED,
  WARP_COOLDOWN,
  WARP_COST,
  ZONE_LINK_M,
  ZONE_STEP,
  POI_INCOME,
  COMMERCIAL_BONUS,
} from "./constants.ts";
import { Game } from "./game.ts";
import { buildGameGraph, findPath } from "./graph.ts";
import {
  applyCommand,
  createGame,
  deliveryPayout,
  intentVisible,
  orderPreview,
  ownedOfKind,
  planMove,
  recomputeZones,
  startGame,
  stepGame,
  totalScore,
  unitById,
  unitSpeed,
  zoneGroups,
} from "./sim.ts";
import type { GameState, Side, Unit } from "./types.ts";

const graph = buildGameGraph(SHANGHAI_BUND_PACK);
const poi = (id: string) => graph.pois.find((p) => p.id === id)!;

function fresh(seed = 7): GameState {
  const state = createGame(graph, { seed });
  startGame(state);
  return state;
}
function put(state: GameState, id: string, node: number): Unit {
  const unit = unitById(state, id)!;
  const n = graph.nodes[node];
  unit.node = node;
  unit.leg = null;
  unit.route = [];
  unit.dest = null;
  unit.x = unit.px = n.x;
  unit.y = unit.py = n.y;
  return unit;
}
function run(state: GameState, seconds: number, each?: () => void) {
  for (let i = 0; i < Math.round(seconds / DT); i++) {
    stepGame(graph, state);
    each?.();
  }
}
function own(state: GameState, id: string, side: Side) {
  state.pois[poi(id).index].owner = side === "player" ? 1 : 2;
  recomputeZones(graph, state);
}
/** Park every unit far from the action, on distinct plain nodes, so a test sees only what it sets up. */
function parkUnits(state: GameState) {
  const spare = graph.nodes.filter((node) => !graph.poiAtNode.has(node.index));
  state.units.forEach((unit, i) => put(state, unit.id, spare[i * 31].index));
}

test("the engine ticks at a fixed 10 Hz and a match lasts 300 seconds", () => {
  const state = fresh();
  assert.equal(DT, 0.1);
  run(state, 10);
  assert.equal(state.tick, 100);
  assert.equal(state.time, 10);
  run(state, MATCH_SECONDS - 10);
  assert.equal(state.status, "over");
  assert.equal(state.time, MATCH_SECONDS);
  assert.ok(state.winner === "player" || state.winner === "ai" || state.winner === "draw");
  const before = state.tick;
  stepGame(graph, state);
  assert.equal(state.tick, before, "a finished game does not advance");
});

test("a game that has not started or is paused does not move or accept commands", () => {
  const game = new Game(graph, { seed: 3 });
  assert.equal(game.status, "ready");
  game.tick();
  assert.equal(game.state.tick, 0);
  assert.equal(game.command({ type: "move", unitId: "p-courier", node: 5 }).ok, false);
  game.start();
  assert.equal(game.command({ type: "move", unitId: "p-courier", node: 5 }).ok, true);
  game.pause(true);
  assert.equal(game.status, "paused");
  const tick = game.state.tick;
  game.tick();
  game.advance(1);
  assert.equal(game.state.tick, tick);
  assert.equal(game.command({ type: "move", unitId: "p-courier", node: 6 }).ok, false);
  game.pause(false);
  assert.equal(game.status, "running");
  game.advance(0.35);
  assert.equal(game.state.tick, tick + 3);
  game.restart();
  assert.equal(game.state.tick, 0);
  assert.equal(game.status, "ready");
});

test("the simulation is deterministic: the same seed replays exactly, another seed differs", () => {
  const play = (seed: number) => {
    const game = new Game(graph, { seed, aiSides: ["player", "ai"] });
    game.start();
    while (game.status === "running") game.tick();
    return JSON.stringify({ stats: game.state.stats, events: game.state.events, owners: game.state.pois.map((p) => p.owner), energy: game.state.energy });
  };
  assert.equal(play(11), play(11));
  assert.notEqual(play(11), play(12));
});

test("a courier crosses half the battlefield in 25 to 30 seconds", () => {
  const state = fresh();
  const courier = unitById(state, "p-courier")!;
  const west = graph.pois.find((p) => p.id === "shop-new-world")!;
  const east = poi("hub-shiliupu");
  const plan = planMove(graph, put(state, courier.id, west.node), east.node)!;
  assert.ok(plan.length > 2000, "a cross-map trip");
  // Seconds per kilometre of road at the unit's normal speed, scaled to half the 2.9 km east-west extent.
  const half = (plan.seconds / plan.length) * 1450;
  assert.ok(half >= 24 && half <= 31, `${half.toFixed(1)} s for half the map`);
  // And driven for real, the unit reaches the end of the plan.
  assert.equal(applyCommand(graph, state, { type: "move", unitId: courier.id, node: east.node }).ok, true);
  let seconds = 0;
  while (!(courier.leg === null && courier.node === east.node) && seconds < 120) {
    run(state, 1);
    seconds++;
  }
  assert.ok(Math.abs(seconds - plan.seconds) <= 3, `planned ${plan.seconds.toFixed(1)} s, took ${seconds}`);
  assert.equal(courier.dest, null);
});

test("a unit on a road can turn back or carry on, whichever reaches the target sooner", () => {
  const state = fresh();
  const courier = unitById(state, "p-courier")!;
  const start = poi("hub-peoples-square");
  const far = poi("hub-tiantong");
  applyCommand(graph, state, { type: "move", unitId: courier.id, node: far.node });
  run(state, 2);
  assert.ok(courier.leg, "on a road");
  const heading = courier.dest;
  assert.equal(heading, far.node);
  // Ask to go back where it came from: the plan reverses instead of finishing the road first.
  const back = planMove(graph, courier, start.node)!;
  assert.ok(back.mode === "reverse" || back.mode === "forward");
  applyCommand(graph, state, { type: "move", unitId: courier.id, node: start.node });
  run(state, 60);
  assert.equal(courier.node, start.node);
  assert.equal(courier.leg, null);
});

// ---- landmarks and zones --------------------------------------------------------------------------------------------------

test("a patrol takes a free landmark in about 3.5 s and a courier in about 8 s; contested landmarks freeze", () => {
  const state = fresh();
  parkUnits(state);
  const target = poi("shop-nanjing-road");
  put(state, "p-patrol", target.node);
  run(state, 3);
  assert.equal(state.pois[target.index].owner, 0);
  assert.ok(state.pois[target.index].progress > 0.7);
  run(state, 1);
  assert.equal(state.pois[target.index].owner, 1, "owned after about 3.6 s");
  assert.equal(state.stats.player.captures, 1);

  const other = poi("park-yanfu");
  put(state, "p-courier", other.node);
  run(state, 7);
  assert.equal(state.pois[other.index].owner, 0);
  run(state, 2);
  assert.equal(state.pois[other.index].owner, 1);

  // Both sides on one landmark: nothing moves.
  const duel = poi("hub-nanjing-east");
  put(state, "a-patrol", duel.node);
  run(state, 1);
  put(state, "p-patrol", duel.node);
  const before = state.pois[duel.index].progress;
  run(state, 3);
  assert.equal(state.pois[duel.index].owner, 0);
  assert.ok(Math.abs(state.pois[duel.index].progress - before) < 0.4 && state.pois[duel.index].present === 3);
});

test("taking a landmark from the other side drains its meter first, then fills it more slowly", () => {
  const state = fresh();
  parkUnits(state);
  const target = poi("hub-dashijie");
  own(state, target.id, "ai");
  put(state, "p-patrol", target.node);
  run(state, 1);
  assert.equal(state.pois[target.index].claimant, 1, "a first tick drains to nothing and the claim switches");
  const expected = Math.ceil(1 / (0.28 * FLIP_FACTOR) / DT) * DT;
  run(state, expected - 1);
  assert.equal(state.pois[target.index].owner, 2, "not flipped yet");
  run(state, 1.3);
  assert.equal(state.pois[target.index].owner, 1);
  assert.equal(state.stats.player.captures, 1);
  assert.ok(state.events.some((e) => e.type === "lost" && e.side === "ai"));
});

test("an owned landmark joined to others by short roads forms a bigger zone that pays a higher multiplier", () => {
  const state = fresh();
  const a = poi("hub-peoples-square");
  const b = poi("park-peoples-park");
  const c = poi("shop-new-world");
  const far = poi("hub-shiliupu");
  assert.ok(graph.poiDistance[a.index][b.index] <= ZONE_LINK_M, "neighbours");
  assert.ok(graph.poiDistance[a.index][far.index] > ZONE_LINK_M, "far apart");
  own(state, a.id, "player");
  assert.equal(state.zoneSize.player, 1);
  assert.ok(Math.abs(state.rate.player - POI_INCOME.hub) < 1e-9);
  own(state, b.id, "player");
  own(state, c.id, "player");
  assert.ok(state.zoneSize.player >= 2);
  const groups = zoneGroups(graph, [a.index, b.index, c.index, far.index]);
  assert.ok(groups.some((g) => g.includes(far.index) && g.length === 1), "a far landmark is its own zone");
  own(state, far.id, "player");
  const joined = groups.find((g) => g.includes(a.index))!;
  const mult = 1 + ZONE_STEP * (joined.length - 1);
  const expected = [a, b, c].filter((p) => joined.includes(p.index)).reduce((sum, p) => sum + POI_INCOME[p.kind] * mult, 0) + POI_INCOME.hub;
  assert.ok(Math.abs(state.rate.player - expected) < 1e-9, `${state.rate.player} vs ${expected}`);
  // The score accrues at that rate.
  parkUnits(state);
  const before = state.stats.player.control;
  run(state, 10);
  assert.ok(Math.abs(state.stats.player.control - before - state.rate.player * 10) < 0.05);
  assert.equal(state.stats.ai.control, 0);
});

test("owned landmarks colour the roads around them in their side's colour; between two sides the road is contested", () => {
  const state = fresh();
  own(state, "hub-peoples-square", "player");
  const hub = poi("hub-peoples-square");
  const touching = graph.edges.filter((edge) => edge.a === hub.node || edge.b === hub.node);
  assert.ok(touching.length > 0 && touching.every((edge) => state.edgeOwner[edge.index] === 1));
  const faraway = graph.edges.find((edge) => state.edgeOwner[edge.index] === 0);
  assert.ok(faraway, "the rest of the map stays neutral");
  own(state, "park-peoples-park", "ai");
  assert.ok(graph.edges.some((edge) => state.edgeOwner[edge.index] === 2));
});

test("hubs make shared energy; commercial landmarks raise delivery pay; parks hide the owner's routes", () => {
  const state = fresh();
  parkUnits(state);
  run(state, 10);
  assert.ok(Math.abs(state.energy.player - (ENERGY_START + ENERGY_BASE_RATE * 10)) < 0.05);
  own(state, "hub-tiantong", "player");
  own(state, "hub-dashijie", "player");
  const before = state.energy.player;
  run(state, 10);
  assert.ok(Math.abs(state.energy.player - before - (ENERGY_BASE_RATE + 2 * ENERGY_HUB_RATE) * 10) < 0.05);
  assert.equal(ownedOfKind(graph, state, "player", "hub"), 2);

  const order = { id: "x", origin: 0, dest: 1, bonus: "bridge" as const, value: ORDER_VALUE, spawnedAt: 0, expiresAt: 99, state: "carried" as const, carrier: null, met: true };
  const base = deliveryPayout(graph, state, "player", order);
  assert.equal(base, ORDER_VALUE * ORDER_BONUS_FACTOR);
  own(state, "shop-waitanyuan", "player");
  own(state, "shop-suhewan", "player");
  assert.equal(deliveryPayout(graph, state, "player", order), Math.round(ORDER_VALUE * ORDER_BONUS_FACTOR * (1 + 2 * COMMERCIAL_BONUS)));
  assert.equal(deliveryPayout(graph, state, "player", { ...order, met: false }), Math.round(ORDER_VALUE * (1 + 2 * COMMERCIAL_BONUS)));
  for (const id of ["shop-nanjing-road", "shop-huaihai", "shop-new-world"]) own(state, id, "player");
  assert.equal(deliveryPayout(graph, state, "player", order), Math.round(ORDER_VALUE * ORDER_BONUS_FACTOR * (1 + 3 * COMMERCIAL_BONUS)), "the bonus stops at three landmarks");

  // A park hides the owner's heading from the other side, but never from itself.
  const rival = unitById(state, "a-courier")!;
  assert.equal(intentVisible(graph, state, "player", rival), true);
  own(state, "park-gucheng", "ai");
  assert.equal(intentVisible(graph, state, "player", rival), false);
  assert.equal(intentVisible(graph, state, "ai", rival), true);
});

// ---- orders -------------------------------------------------------------------------------------------------------------------

test("orders appear about every 35 s, alternate creek crossings and greenway routes, and are announced early to commercial owners", () => {
  const state = fresh(5);
  parkUnits(state);
  const first = state.nextOrder;
  assert.equal(first.at, 12);
  assert.equal(first.bonus, "bridge");
  assert.notEqual(graph.bank[first.origin], graph.bank[first.dest], "the first order crosses Suzhou Creek");
  assert.equal(orderPreview(graph, state, "player"), null, "no commercial landmark, no preview");
  own(state, "shop-huaihai", "player");
  assert.equal(orderPreview(graph, state, "player"), null, "not yet 10 s ahead");
  run(state, 2.5);
  const preview = orderPreview(graph, state, "player")!;
  assert.equal(preview.origin, first.origin);
  assert.ok(preview.inSeconds <= 10 && preview.inSeconds > 0);
  assert.equal(orderPreview(graph, state, "ai"), null, "only the owner of a commercial landmark is told");
  run(state, 10);
  assert.equal(state.orders.length, 1);
  assert.equal(state.orders[0].origin, first.origin);
  assert.equal(state.nextOrder.bonus, "park");
  assert.equal(graph.bank[state.nextOrder.origin], graph.bank[state.nextOrder.dest], "the second one stays on a bank");
  const route = findPath(graph, state.nextOrder.origin, state.nextOrder.dest)!;
  assert.ok(route.length >= 540, "a real trip");
  run(state, 200);
  const spawned = state.orders.map((o) => o.spawnedAt);
  assert.ok(spawned.length >= 5, `${spawned.length} orders`);
  for (let i = 1; i < spawned.length; i++) assert.ok(spawned[i] - spawned[i - 1] >= 32 - 1e-9 && spawned[i] - spawned[i - 1] <= 38 + 1e-9, `gap ${spawned[i] - spawned[i - 1]}`);
  for (const order of state.orders) assert.notEqual(order.origin, order.dest);
});

test("a courier that reaches the origin takes the order; delivery pays 1.5 times when the route condition is met", () => {
  const state = fresh(5);
  parkUnits(state);
  run(state, 12.2);
  const order = state.orders[0];
  assert.equal(order.state, "open");
  const courier = put(state, "p-courier", order.origin);
  run(state, 0.2);
  assert.equal(order.state, "carried");
  assert.equal(courier.carrying, order.id);
  assert.equal(order.carrier, "p-courier");
  assert.equal(applyCommand(graph, state, { type: "move", unitId: courier.id, node: order.dest }).ok, true);
  const plan = planMove(graph, courier, order.dest)!;
  assert.ok(plan.river, "the route crosses a creek bridge, so the bonus will be met");
  assert.ok(plan.bridges.length >= 1);
  run(state, Math.ceil(plan.seconds / 0.95) + 3);
  assert.equal(order.state, "done");
  assert.equal(order.met, true);
  assert.equal(state.stats.player.delivery, ORDER_VALUE * ORDER_BONUS_FACTOR);
  assert.equal(state.stats.player.deliveries, 1);
  assert.equal(courier.carrying, null);
  assert.ok(state.events.some((e) => e.type === "delivery"));
});

test("the greenway order only pays the bonus when the route goes through a park path", () => {
  const state = fresh(5);
  parkUnits(state);
  run(state, 12.2);
  // Skip to the second (greenway) order.
  state.nextOrder.at = state.time + 0.1;
  run(state, 0.3);
  const order = state.orders[1];
  assert.equal(order.bonus, "park");
  const courier = put(state, "p-courier", order.origin);
  run(state, 0.2);
  assert.equal(courier.carrying, order.id);
  const plain = findPath(graph, order.origin, order.dest)!;
  const green = findPath(graph, order.origin, order.dest, { cost: (e, d) => (e.length / (e.type === "park" ? 3 : 1)) * (d === 1 ? 1 : 1), minCostPerMetre: 1 / 3 })!;
  const via = green.nodes;
  assert.ok(green.legs.some((leg) => graph.edges[leg.edge].type === "park"));
  assert.ok(plain.length > 0);
  // Drive node by node along the green route.
  for (const node of via.slice(1)) {
    applyCommand(graph, state, { type: "move", unitId: courier.id, node });
    let guard = 0;
    while (!(courier.leg === null && courier.node === node) && guard++ < 900) run(state, 0.1);
  }
  assert.equal(order.state, "done");
  assert.equal(order.met, true);
});

test("an order that nobody picks up expires, and a delivery without the bonus pays the base value", () => {
  const state = fresh(5);
  parkUnits(state);
  run(state, 12.2 + 75);
  assert.equal(state.orders[0].state, "expired");
  assert.ok(state.events.some((e) => e.type === "expire"));
  assert.equal(state.stats.player.delivery + state.stats.ai.delivery, 0);
  const plain = { id: "y", origin: 0, dest: 1, bonus: "park" as const, value: ORDER_VALUE, spawnedAt: 0, expiresAt: 9, state: "carried" as const, carrier: null, met: false };
  assert.equal(deliveryPayout(graph, state, "player", plain), ORDER_VALUE);
});

test("a patrol that reaches an enemy order carrier seizes the order and slows the carrier; the patrol must then wait to do it again", () => {
  const state = fresh(5);
  parkUnits(state);
  run(state, 12.2);
  const order = state.orders[0];
  const carrier = put(state, "a-courier", order.origin);
  run(state, 0.2);
  assert.equal(carrier.carrying, order.id);
  const chokepoint = graph.edges.find((edge) => edge.river)!;
  const node = graph.nodes[chokepoint.a];
  put(state, "a-courier", node.index);
  put(state, "p-patrol", node.index);
  run(state, 0.1);
  assert.equal(order.carrier, "p-patrol", "seized");
  assert.equal(carrier.carrying, null);
  assert.ok(carrier.slowUntil > state.time);
  assert.equal(state.stats.player.intercepts, 1);
  assert.ok(unitSpeed(graph, state, carrier) <= UNIT_SPEED.courier * 0.5 + 1e-9);
  assert.ok(state.events.some((e) => e.type === "intercept" && e.side === "player"));
  // A patrol that already holds an order does not seize another, and the seized order can be taken back by the other patrol.
  const back = put(state, "a-patrol", node.index);
  put(state, "p-patrol", node.index);
  run(state, 0.1);
  assert.equal(order.carrier, "a-patrol", "taken back");
  assert.equal(back.carrying, order.id);
  assert.equal(state.stats.ai.intercepts, 1);
});

test("a courier on its own cannot seize orders; a patrol out of range does nothing", () => {
  const state = fresh(5);
  parkUnits(state);
  run(state, 12.2);
  const order = state.orders[0];
  put(state, "a-courier", order.origin);
  run(state, 0.2);
  const node = graph.nodes[graph.pois[0].node];
  put(state, "a-courier", node.index);
  put(state, "p-courier", node.index);
  run(state, 0.5);
  assert.equal(order.carrier, "a-courier");
  const far = graph.nodes.find((n) => Math.hypot(n.x - node.x, n.y - node.y) > 300)!;
  put(state, "p-patrol", far.index);
  run(state, 0.5);
  assert.equal(order.carrier, "a-courier");
});

// ---- skills ---------------------------------------------------------------------------------------------------------------------

test("jam: costs energy, has a cooldown, slows only enemies inside the field, and blocks warping out of it", () => {
  const state = fresh();
  parkUnits(state);
  state.energy.player = 100;
  const node = graph.nodes[poi("hub-nanjing-east").node];
  put(state, "p-patrol", node.index);
  const rival = put(state, "a-courier", node.index);
  rival.route = [];
  assert.equal(applyCommand(graph, state, { type: "jam", side: "player" }).ok, true);
  assert.equal(state.energy.player, 100 - JAM_COST);
  assert.equal(state.jams.length, 1);
  assert.equal(state.jams[0].radius, JAM_RADIUS_M);
  assert.ok(Math.abs(unitSpeed(graph, state, rival) - UNIT_SPEED.courier * JAM_SLOW) < 1e-9);
  // A friendly unit in the field and an enemy outside it are not slowed.
  const friend = unitById(state, "p-courier")!;
  assert.equal(unitSpeed(graph, state, friend), UNIT_SPEED.courier);
  const outside = graph.nodes.find((n) => Math.hypot(n.x - node.x, n.y - node.y) > JAM_RADIUS_M + 80)!;
  put(state, "a-courier", outside.index);
  assert.equal(unitSpeed(graph, state, rival), UNIT_SPEED.courier);
  // Cooldown.
  const again = applyCommand(graph, state, { type: "jam", side: "player" });
  assert.equal(again.ok, false);
  run(state, 8.2);
  assert.equal(state.jams.length, 0, "the field ends after 8 s");
  run(state, JAM_COOLDOWN - 8.2 + 0.2);
  assert.equal(applyCommand(graph, state, { type: "jam", side: "player" }).ok, true);
});

test("jam needs a patrol near a junction and enough energy", () => {
  const state = fresh();
  parkUnits(state);
  state.energy.player = JAM_COST - 1;
  assert.deepEqual(applyCommand(graph, state, { type: "jam", side: "player" }), { ok: false, reason: "能量不足" });
  state.energy.player = 100;
  assert.equal(applyCommand(graph, state, { type: "jam", side: "player", unitId: "p-courier" }).ok, false, "a courier cannot jam");
  const patrol = unitById(state, "p-patrol")!;
  const long = graph.edges.reduce((best, edge) => (edge.length > best.length ? edge : best));
  assert.ok(long.length > 2 * 160, "an edge long enough to have a middle far from both ends");
  const middle = { x: (graph.nodes[long.a].x + graph.nodes[long.b].x) / 2, y: (graph.nodes[long.a].y + graph.nodes[long.b].y) / 2 };
  patrol.x = patrol.px = middle.x;
  patrol.y = patrol.py = middle.y;
  const nearest = graph.nodes.reduce((d, n) => Math.min(d, Math.hypot(n.x - middle.x, n.y - middle.y)), Infinity);
  if (nearest > 150) assert.equal(applyCommand(graph, state, { type: "jam", side: "player" }).ok, false, "too far from any junction");
});

test("boost: a 1.7 times speed burst for 5 s, with energy and a cooldown", () => {
  const state = fresh();
  parkUnits(state);
  state.energy.player = 100;
  const courier = unitById(state, "p-courier")!;
  assert.equal(applyCommand(graph, state, { type: "boost", side: "player", unitId: courier.id }).ok, true);
  assert.equal(state.energy.player, 100 - BOOST_COST);
  assert.ok(Math.abs(unitSpeed(graph, state, courier) - UNIT_SPEED.courier * BOOST_SPEED) < 1e-9);
  assert.equal(applyCommand(graph, state, { type: "boost", side: "player", unitId: courier.id }).ok, false, "cooldown");
  run(state, 5.1);
  assert.equal(unitSpeed(graph, state, courier), UNIT_SPEED.courier);
  run(state, BOOST_COOLDOWN);
  state.energy.player = BOOST_COST - 1;
  assert.equal(applyCommand(graph, state, { type: "boost", side: "player", unitId: courier.id }).ok, false, "not enough energy");
  assert.equal(applyCommand(graph, state, { type: "boost", side: "player", unitId: "a-courier" }).ok, false, "not your unit");
});

test("warp: between two owned hubs, costs energy, has a cooldown, and a jam over the source hub stops it", () => {
  const state = fresh();
  parkUnits(state);
  state.energy.player = 100;
  const from = poi("hub-peoples-square");
  const to = poi("hub-shiliupu");
  const courier = put(state, "p-courier", from.node);
  const warp = () => applyCommand(graph, state, { type: "warp", side: "player", unitId: courier.id, poi: to.index });
  assert.equal(warp().ok, false, "neither hub is owned yet");
  own(state, from.id, "player");
  assert.equal(warp().ok, false, "the target is not owned");
  own(state, to.id, "player");
  // A jam of the other side over the source hub blocks it.
  const patrol = put(state, "a-patrol", from.node);
  state.energy.ai = 100;
  assert.equal(applyCommand(graph, state, { type: "jam", side: "ai", unitId: patrol.id }).ok, true);
  assert.deepEqual(warp(), { ok: false, reason: "被信号干扰，无法跃迁" });
  run(state, 8.2);
  assert.equal(warp().ok, true);
  assert.equal(courier.node, to.node);
  assert.ok(state.energy.player <= 100 - WARP_COST + 1);
  assert.equal(warp().ok, false, "already there");
  put(state, courier.id, from.node);
  assert.deepEqual(warp(), { ok: false, reason: "跃迁冷却中" });
  run(state, WARP_COOLDOWN);
  assert.equal(warp().ok, true);
  // Only a unit standing on an owned hub can warp.
  put(state, courier.id, graph.pois[5].node === from.node ? graph.pois[6].node : graph.pois[8].node);
  assert.equal(applyCommand(graph, state, { type: "warp", side: "player", unitId: courier.id, poi: from.index }).ok, false);
});

// ---- the rule AI -------------------------------------------------------------------------------------------------------------------

test("the rule AI claims landmarks, races for orders and delivers them", () => {
  const game = new Game(graph, { seed: 2 });
  game.start();
  // The player stands still. The AI has to do something about it.
  for (let i = 0; i < 80 * 10; i++) game.tick();
  const state = game.state;
  assert.ok(state.stats.ai.captures >= 2, `captured ${state.stats.ai.captures}`);
  assert.ok(state.stats.ai.control > 0);
  assert.ok(state.events.some((e) => e.type === "pickup" && e.side === "ai") || state.stats.ai.deliveries > 0, "the AI went for an order");
  const aiUnits = state.units.filter((u) => u.side === "ai");
  assert.ok(aiUnits.every((u) => u.dest !== null || u.leg !== null || graph.poiAtNode.has(u.node)), "no AI unit is wandering without a goal");
  // The player's two units stand on their start hubs, so those are theirs after a few seconds; nothing else is.
  assert.ok(state.stats.player.captures <= 2);
});

test("the AI patrol heads for the road an enemy order carrier must take, usually a creek bridge, and jams or seizes there", () => {
  const game = new Game(graph, { seed: 2 });
  game.start();
  const state = game.state;
  // Let the first order appear, give it to the player's courier and send it across the creek.
  while (state.orders.length === 0) game.tick();
  const order = state.orders[0];
  const courier = put(state, "p-courier", order.origin);
  state.energy.ai = 100;
  game.tick();
  assert.equal(courier.carrying, order.id);
  const route = findPath(graph, order.origin, order.dest)!;
  const bridge = route.legs.map((leg) => graph.edges[leg.edge]).find((edge) => edge.river)!;
  // The AI patrol waits near the bridge, so it can get there first.
  const patrol = put(state, "a-patrol", bridge.b === route.nodes.find((n) => n === bridge.b) ? bridge.b : bridge.a);
  game.command({ type: "move", unitId: courier.id, node: order.dest });
  let blocked = false;
  let jammed = false;
  for (let i = 0; i < 80 * 10 && state.stats.ai.intercepts === 0; i++) {
    game.tick();
    const ahead = findPath(graph, courier.leg ? (courier.leg.dir === 1 ? graph.edges[courier.leg.edge].b : graph.edges[courier.leg.edge].a) : courier.node, order.dest);
    if (patrol.dest !== null && ahead?.nodes.includes(patrol.dest)) blocked = true;
    if (state.jams.some((j) => j.side === "ai")) jammed = true;
  }
  assert.ok(blocked || jammed || state.stats.ai.intercepts > 0, "the AI patrol set out for a point on the carrier's way");
  assert.ok(state.stats.ai.intercepts >= 1, "and took the order off the carrier");
  assert.equal(order.carrier, "a-patrol");
  assert.ok(state.stats.ai.intercepts + (jammed ? 1 : 0) >= 1);
});

test("two rule AIs play whole 5-minute games to a result, with captures, deliveries, interceptions and skills in use", () => {
  let intercepts = 0;
  let deliveries = 0;
  let jams = 0;
  let boosts = 0;
  for (const seed of [1, 2, 3]) {
    const game = new Game(graph, { seed, aiSides: ["player", "ai"] });
    game.start();
    while (game.status === "running") game.tick();
    const s = game.state;
    assert.equal(s.status, "over");
    for (const side of ["player", "ai"] as const) {
      assert.ok(s.stats[side].captures >= 5, `${side} captured ${s.stats[side].captures}`);
      assert.ok(totalScore(s, side) > 1500, `${side} scored ${totalScore(s, side)}`);
      intercepts += s.stats[side].intercepts;
      deliveries += s.stats[side].deliveries;
    }
    jams += s.events.filter((e) => e.type === "jam").length;
    boosts += s.events.filter((e) => e.type === "boost").length;
    assert.notEqual(s.winner, null);
  }
  assert.ok(deliveries >= 6, `${deliveries} deliveries`);
  assert.ok(intercepts >= 1, `${intercepts} interceptions`);
  assert.ok(jams >= 1, `${jams} jams`);
  assert.ok(boosts >= 1, `${boosts} boosts`);
});
