import {
  BOOST_COOLDOWN,
  BOOST_COST,
  BOOST_SECONDS,
  BOOST_SPEED,
  CAPTURE_RATE,
  CARRY_SPEED,
  COMMERCIAL_BONUS,
  COMMERCIAL_BONUS_MAX,
  DELIVER_M,
  DT,
  ENERGY_BASE_RATE,
  ENERGY_HUB_RATE,
  ENERGY_MAX,
  ENERGY_START,
  FLIP_FACTOR,
  HIT_SLOW,
  HIT_SLOW_SECONDS,
  INTERCEPT_COOLDOWN,
  INTERCEPT_M,
  JAM_ANCHOR_M,
  JAM_COOLDOWN,
  JAM_COST,
  JAM_RADIUS_M,
  JAM_SECONDS,
  JAM_SLOW,
  MATCH_SECONDS,
  MIN_ORDER_M,
  ORDER_BONUS_FACTOR,
  ORDER_CARRY_SECONDS,
  ORDER_FIRST_AT,
  ORDER_INTERVAL,
  ORDER_JITTER,
  ORDER_OPEN_SECONDS,
  ORDER_PREVIEW_SECONDS,
  ORDER_VALUE,
  PICKUP_M,
  POI_INCOME,
  SIDE_OWNER,
  SIDES,
  UNIT_SPEED,
  WARP_COOLDOWN,
  WARP_COST,
  ZONE_LINK_M,
  ZONE_RADIUS_M,
  ZONE_STEP,
} from "./constants.ts";
import { edgeSpeedFactor, findPath, nearestNode, pointOnEdge, routeFeatures, type Path } from "./graph.ts";
import { randomInt } from "./rng.ts";
import type {
  Command,
  CommandResult,
  GameEvent,
  GameEventType,
  GameGraph,
  GameState,
  Leg,
  Order,
  OwnerId,
  PoiKind,
  PoiState,
  Side,
  Unit,
  UnitKind,
} from "./types.ts";

const sideOfOwner = (owner: OwnerId): Side | null => (owner === 1 ? "player" : owner === 2 ? "ai" : null);

function makeUnit(graph: GameGraph, side: Side, kind: UnitKind): Unit {
  const start = graph.rules.starts[side][kind];
  const poi = graph.pois.find((p) => p.id === start);
  if (!poi) throw new Error(`start landmark ${start} is not in the graph`);
  const node = graph.nodes[poi.node];
  return {
    id: `${side === "player" ? "p" : "a"}-${kind}`,
    side,
    kind,
    node: node.index,
    leg: null,
    route: [],
    dest: null,
    carrying: null,
    boostUntil: 0,
    slowUntil: 0,
    interceptReadyAt: 0,
    x: node.x,
    y: node.y,
    px: node.x,
    py: node.y,
  };
}

export function createGame(graph: GameGraph, options: { seed?: number } = {}): GameState {
  const seed = (options.seed ?? 1) >>> 0;
  const state: GameState = {
    seed,
    rng: seed ^ 0x9e3779b9,
    tick: 0,
    time: 0,
    status: "ready",
    units: [],
    pois: graph.pois.map((): PoiState => ({ owner: 0, claimant: 0, progress: 0, present: 0 })),
    orders: [],
    orderCount: 0,
    nextOrder: { at: ORDER_FIRST_AT, origin: 0, dest: 0, bonus: "bridge" },
    energy: { player: ENERGY_START, ai: ENERGY_START },
    stats: {
      player: { control: 0, delivery: 0, intercepts: 0, deliveries: 0, captures: 0 },
      ai: { control: 0, delivery: 0, intercepts: 0, deliveries: 0, captures: 0 },
    },
    jams: [],
    jamCount: 0,
    ready: { player: { jam: 0, boost: 0, warp: 0 }, ai: { jam: 0, boost: 0, warp: 0 } },
    edgeOwner: new Uint8Array(graph.edges.length),
    rate: { player: 0, ai: 0 },
    zoneSize: { player: 0, ai: 0 },
    events: [],
    zoneVersion: 0,
    winner: null,
  };
  for (const side of SIDES) for (const kind of ["courier", "patrol"] as const) state.units.push(makeUnit(graph, side, kind));
  state.nextOrder = scheduleOrder(graph, state, ORDER_FIRST_AT);
  return state;
}

export function startGame(state: GameState): void {
  if (state.status !== "ready") return;
  state.status = "running";
  emit(state, "start", null, "对局开始");
}

export const unitById = (state: GameState, id: string): Unit | undefined => state.units.find((unit) => unit.id === id);

export function emit(state: GameState, type: GameEventType, side: Side | null, text: string): void {
  const event: GameEvent = { t: state.time, type, side, text };
  state.events.push(event);
}

// ---- helpers ------------------------------------------------------------------------------------------------------

export function ownedPois(state: GameState, side: Side): number[] {
  const owner = SIDE_OWNER[side];
  const result: number[] = [];
  state.pois.forEach((poi, index) => {
    if (poi.owner === owner) result.push(index);
  });
  return result;
}

export function ownedOfKind(graph: GameGraph, state: GameState, side: Side, kind: PoiKind): number {
  return ownedPois(state, side).filter((index) => graph.pois[index].kind === kind).length;
}

export function isJammed(state: GameState, unit: Unit): boolean {
  return state.jams.some((jam) => jam.side !== unit.side && jam.until > state.time && Math.hypot(unit.x - jam.x, unit.y - jam.y) <= jam.radius);
}

/** Metres per second this unit moves right now. */
export function unitSpeed(graph: GameGraph, state: GameState, unit: Unit): number {
  let speed = UNIT_SPEED[unit.kind];
  if (unit.leg) speed *= edgeSpeedFactor(graph.edges[unit.leg.edge], unit.leg.dir);
  if (unit.carrying) speed *= CARRY_SPEED[unit.kind];
  if (state.time < unit.boostUntil) speed *= BOOST_SPEED;
  if (state.time < unit.slowUntil) speed *= HIT_SLOW;
  if (isJammed(state, unit)) speed *= JAM_SLOW;
  return speed;
}

/** Whether `viewer` can see where `unit` is heading: always for its own units, and for the other side's unless it holds a park. */
export function intentVisible(graph: GameGraph, state: GameState, viewer: Side, unit: Unit): boolean {
  return unit.side === viewer || ownedOfKind(graph, state, unit.side, "park") === 0;
}

// ---- planning a move -----------------------------------------------------------------------------------------------

export interface MovePlan {
  /** `node`: from a junction; `forward`: finish the road under the unit first; `reverse`: turn back first. */
  mode: "stay" | "node" | "forward" | "reverse";
  /** The unit's current road leg after the plan (it is reversed in `reverse` mode), if it is on a road. */
  leg: (Leg & { along: number }) | null;
  legs: Leg[];
  dest: number;
  length: number;
  /** Seconds at the unit's normal speed (boosts, jams and slowdowns not counted). */
  seconds: number;
  river: boolean;
  park: boolean;
  bridges: string[];
  path: Path | null;
}

export function planMove(graph: GameGraph, unit: Unit, dest: number): MovePlan | null {
  const speed = UNIT_SPEED[unit.kind] * (unit.carrying ? CARRY_SPEED[unit.kind] : 1);
  const finish = (mode: MovePlan["mode"], leg: MovePlan["leg"], legs: Leg[], extraEffort: number, extraLength: number, path: Path | null): MovePlan => {
    const features = routeFeatures(graph, [...(leg ? [{ edge: leg.edge, dir: leg.dir }] : []), ...legs]);
    const path0 = path;
    const effort = (path0?.effort ?? 0) + extraEffort;
    return { mode, leg, legs, dest, length: (path0?.length ?? 0) + extraLength, seconds: effort / speed, ...features, path: path0 };
  };
  if (unit.leg === null) {
    if (unit.node === dest) return finish("stay", null, [], 0, 0, null);
    const path = findPath(graph, unit.node, dest);
    return path ? finish("node", null, path.legs, 0, 0, path) : null;
  }
  const { edge: edgeIndex, dir, along } = unit.leg;
  const edge = graph.edges[edgeIndex];
  const ahead = dir === 1 ? edge.b : edge.a;
  const behind = dir === 1 ? edge.a : edge.b;
  const forwardFactor = edgeSpeedFactor(edge, dir);
  const backFactor = edgeSpeedFactor(edge, dir === 1 ? -1 : 1);
  const pathAhead = findPath(graph, ahead, dest);
  const pathBehind = findPath(graph, behind, dest);
  const ahead_effort = pathAhead ? (edge.length - along) / forwardFactor + pathAhead.effort : Infinity;
  const behind_effort = pathBehind ? along / backFactor + pathBehind.effort : Infinity;
  if (ahead_effort === Infinity && behind_effort === Infinity) return null;
  if (ahead_effort <= behind_effort) {
    return finish("forward", { edge: edgeIndex, dir, along }, pathAhead!.legs, (edge.length - along) / forwardFactor, edge.length - along, pathAhead);
  }
  const turned = { edge: edgeIndex, dir: (dir === 1 ? -1 : 1) as 1 | -1, along: edge.length - along };
  return finish("reverse", turned, pathBehind!.legs, along / backFactor, along, pathBehind);
}

function applyPlan(unit: Unit, plan: MovePlan): void {
  if (plan.mode === "stay") {
    unit.route = [];
    unit.dest = null;
    return;
  }
  if (plan.leg) {
    unit.leg = plan.leg;
    unit.node = -1;
  }
  unit.route = [...plan.legs];
  unit.dest = plan.dest;
}

// ---- commands ----------------------------------------------------------------------------------------------------------

export function applyCommand(graph: GameGraph, state: GameState, command: Command): CommandResult {
  if (state.status !== "running") return { ok: false, reason: "对局未在进行" };
  switch (command.type) {
    case "move": {
      const unit = unitById(state, command.unitId);
      if (!unit) return { ok: false, reason: "没有这个单位" };
      if (command.node < 0 || command.node >= graph.nodes.length) return { ok: false, reason: "没有这个路口" };
      const plan = planMove(graph, unit, command.node);
      if (!plan) return { ok: false, reason: "无法到达" };
      applyPlan(unit, plan);
      return { ok: true };
    }
    case "boost": {
      const unit = unitById(state, command.unitId);
      if (!unit || unit.side !== command.side) return { ok: false, reason: "没有这个单位" };
      if (state.time < state.ready[command.side].boost) return { ok: false, reason: "冲刺冷却中" };
      if (state.energy[command.side] < BOOST_COST) return { ok: false, reason: "能量不足" };
      state.energy[command.side] -= BOOST_COST;
      state.ready[command.side].boost = state.time + BOOST_COOLDOWN;
      unit.boostUntil = state.time + BOOST_SECONDS;
      emit(state, "boost", command.side, `${command.side === "player" ? "我方" : "对手"}${unit.kind === "courier" ? "信使" : "巡逻车"}极速冲刺`);
      return { ok: true };
    }
    case "jam": {
      const patrol = command.unitId ? unitById(state, command.unitId) : state.units.find((unit) => unit.side === command.side && unit.kind === "patrol");
      if (!patrol || patrol.side !== command.side || patrol.kind !== "patrol") return { ok: false, reason: "干扰需要巡逻车" };
      if (state.time < state.ready[command.side].jam) return { ok: false, reason: "干扰冷却中" };
      if (state.energy[command.side] < JAM_COST) return { ok: false, reason: "能量不足" };
      const anchor = nearestNode(graph, { x: patrol.x, y: patrol.y });
      if (anchor.distance > JAM_ANCHOR_M) return { ok: false, reason: "巡逻车不在路口附近" };
      const node = graph.nodes[anchor.node];
      state.energy[command.side] -= JAM_COST;
      state.ready[command.side].jam = state.time + JAM_COOLDOWN;
      state.jams = state.jams.filter((jam) => jam.side !== command.side);
      state.jams.push({ id: ++state.jamCount, side: command.side, node: node.index, x: node.x, y: node.y, until: state.time + JAM_SECONDS, radius: JAM_RADIUS_M });
      emit(state, "jam", command.side, `${command.side === "player" ? "我方" : "对手"}释放了信号干扰`);
      return { ok: true };
    }
    case "warp": {
      const unit = unitById(state, command.unitId);
      if (!unit || unit.side !== command.side) return { ok: false, reason: "没有这个单位" };
      const target = graph.pois[command.poi];
      if (!target || target.kind !== "hub") return { ok: false, reason: "只能跃迁到枢纽站" };
      const owner = SIDE_OWNER[command.side];
      if (state.pois[target.index].owner !== owner) return { ok: false, reason: "目标枢纽未被占领" };
      const here = unit.leg === null ? graph.poiAtNode.get(unit.node) : undefined;
      if (here === undefined || graph.pois[here].kind !== "hub" || state.pois[here].owner !== owner) return { ok: false, reason: "需要停在己方枢纽站" };
      if (here === target.index) return { ok: false, reason: "已经在这个枢纽" };
      if (isJammed(state, unit)) return { ok: false, reason: "被信号干扰，无法跃迁" };
      if (state.time < state.ready[command.side].warp) return { ok: false, reason: "跃迁冷却中" };
      if (state.energy[command.side] < WARP_COST) return { ok: false, reason: "能量不足" };
      state.energy[command.side] -= WARP_COST;
      state.ready[command.side].warp = state.time + WARP_COOLDOWN;
      const node = graph.nodes[target.node];
      unit.node = node.index;
      unit.leg = null;
      unit.route = [];
      unit.dest = null;
      unit.x = unit.px = node.x;
      unit.y = unit.py = node.y;
      emit(state, "warp", command.side, `${command.side === "player" ? "我方" : "对手"}跃迁到${target.name}`);
      return { ok: true };
    }
  }
}

// ---- orders ---------------------------------------------------------------------------------------------------------------

function parkBonusRoute(graph: GameGraph, from: number, to: number): boolean {
  const plain = findPath(graph, from, to);
  if (!plain) return false;
  const greener = findPath(graph, from, to, {
    cost: (edge, dir) => (edge.length / edgeSpeedFactor(edge, dir)) * (edge.type === "park" ? 0.35 : 1),
    minCostPerMetre: 0.35 / 1.5,
  });
  if (!greener || !routeFeatures(graph, greener.legs).park) return false;
  return greener.effort <= plain.effort * 1.5;
}

/**
 * Whether an order between two landmarks is a water bridge order. On a map whose water splits it into two banks
 * (Suzhou Creek) that is: the ends are on different banks, so the way over a bridge is forced. On a map where the
 * water only partly separates the districts it is: the fastest route between the ends uses a water bridge, so the
 * bonus comes on the normal way there and the player can still lose it by choosing another route.
 */
function crossesWater(graph: GameGraph, o: number, d: number): boolean {
  if (graph.rules.crossing === "banks") return graph.bank[o] !== graph.bank[d];
  const path = findPath(graph, o, d);
  return path ? routeFeatures(graph, path.legs).river : false;
}

/** Choose the next order: alternately one that crosses the map's water and one that stays on one side with a greenway option. */
export function scheduleOrder(graph: GameGraph, state: GameState, after: number): GameState["nextOrder"] {
  const at = after;
  const wantCross = state.orderCount % 2 === 0;
  const count = graph.pois.length;
  const pick = (cross: boolean, strict: boolean) => {
    for (let attempt = 0; attempt < 80; attempt++) {
      const origin = randomInt(state, 0, count - 1);
      const dest = randomInt(state, 0, count - 1);
      if (origin === dest) continue;
      const o = graph.pois[origin].node;
      const d = graph.pois[dest].node;
      if (graph.poiDistance[origin][dest] < MIN_ORDER_M * (strict ? 1 : 0.6)) continue;
      if (crossesWater(graph, o, d) !== cross) continue;
      if (!cross && !parkBonusRoute(graph, o, d)) continue;
      return { at, origin: o, dest: d, bonus: cross ? ("bridge" as const) : ("park" as const) };
    }
    return null;
  };
  return pick(wantCross, true) ?? pick(wantCross, false) ?? pick(!wantCross, false) ?? { at, origin: graph.pois[0].node, dest: graph.pois[count - 1].node, bonus: "bridge" };
}

const nameOfNode = (graph: GameGraph, node: number): string => {
  const poi = graph.poiAtNode.get(node);
  return poi === undefined ? graph.nodes[node].id : graph.pois[poi].name;
};

export const orderLabel = (graph: GameGraph, order: Pick<Order, "origin" | "dest">): string => `${nameOfNode(graph, order.origin)} → ${nameOfNode(graph, order.dest)}`;

function spawnOrder(graph: GameGraph, state: GameState): void {
  const next = state.nextOrder;
  const order: Order = {
    id: `o${++state.orderCount}`,
    origin: next.origin,
    dest: next.dest,
    bonus: next.bonus,
    value: ORDER_VALUE,
    spawnedAt: state.time,
    expiresAt: state.time + ORDER_OPEN_SECONDS,
    state: "open",
    carrier: null,
    met: false,
  };
  state.orders.push(order);
  emit(state, "order", null, `新订单：${orderLabel(graph, order)}`);
  const gap = ORDER_INTERVAL + randomInt(state, -ORDER_JITTER, ORDER_JITTER);
  state.nextOrder = scheduleOrder(graph, state, state.time + gap);
}

export function deliveryPayout(graph: GameGraph, state: GameState, side: Side, order: Order): number {
  const commercial = Math.min(COMMERCIAL_BONUS_MAX, ownedOfKind(graph, state, side, "commercial"));
  return Math.round(order.value * (order.met ? ORDER_BONUS_FACTOR : 1) * (1 + COMMERCIAL_BONUS * commercial));
}

/** The origin of the next order, if `side` may know it already: it holds a commercial landmark and the order is at most ORDER_PREVIEW_SECONDS away. */
export function orderPreview(graph: GameGraph, state: GameState, side: Side): { origin: number; inSeconds: number } | null {
  if (ownedOfKind(graph, state, side, "commercial") === 0) return null;
  const inSeconds = state.nextOrder.at - state.time;
  if (inSeconds > ORDER_PREVIEW_SECONDS || inSeconds <= 0) return null;
  return { origin: state.nextOrder.origin, inSeconds };
}

export const bonusLabel = (graph: GameGraph, bonus: Order["bonus"]): string => (bonus === "bridge" ? `途经${graph.rules.waterBridge}` : "穿行公园绿道");

// ---- the tick -------------------------------------------------------------------------------------------------------------

function moveUnit(graph: GameGraph, state: GameState, unit: Unit): void {
  unit.px = unit.x;
  unit.py = unit.y;
  let timeLeft = DT;
  let guard = 0;
  while (timeLeft > 1e-9 && guard++ < 64) {
    if (!unit.leg) {
      const next = unit.route.shift();
      if (!next) {
        unit.dest = null;
        break;
      }
      unit.leg = { ...next, along: 0 };
      unit.node = -1;
    }
    const leg = unit.leg;
    const edge = graph.edges[leg.edge];
    const speed = unitSpeed(graph, state, unit);
    const room = edge.length - leg.along;
    const travel = speed * timeLeft;
    if (travel < room) {
      leg.along += travel;
      timeLeft = 0;
    } else {
      timeLeft -= room / speed;
      unit.node = leg.dir === 1 ? edge.b : edge.a;
      unit.leg = null;
      if (unit.carrying) {
        const order = state.orders.find((candidate) => candidate.id === unit.carrying);
        if (order && ((order.bonus === "bridge" && edge.river) || (order.bonus === "park" && edge.type === "park"))) order.met = true;
      }
    }
  }
  const at = unit.leg ? pointOnEdge(graph.edges[unit.leg.edge], unit.leg.dir, unit.leg.along) : graph.nodes[unit.node];
  unit.x = at.x;
  unit.y = at.y;
}

function stepCapture(graph: GameGraph, state: GameState): void {
  graph.pois.forEach((poi, index) => {
    const meter = state.pois[index];
    let present = 0;
    let rate = 0;
    const standing: number[] = [0, 0, 0];
    for (const unit of state.units) {
      if (unit.leg !== null || unit.node !== poi.node || unit.route.length > 0) continue;
      const owner = SIDE_OWNER[unit.side];
      present |= owner;
      standing[owner] += CAPTURE_RATE[unit.kind];
    }
    meter.present = present;
    if (present === 0 || present === 3) {
      // Nobody (or both sides): a half-filled meter slowly drains; a contested landmark stays as it is.
      if (present === 0 && meter.progress > 0) {
        meter.progress = Math.max(0, meter.progress - 0.04 * DT);
        if (meter.progress === 0) meter.claimant = 0;
      }
      return;
    }
    const side = present as 1 | 2;
    rate = standing[side];
    if (meter.owner === side) {
      meter.progress = 0;
      meter.claimant = 0;
      return;
    }
    if (meter.claimant !== side) {
      meter.progress -= rate * DT;
      if (meter.progress <= 0) {
        meter.progress = 0;
        meter.claimant = side;
      }
      return;
    }
    meter.progress += rate * (meter.owner === 0 ? 1 : FLIP_FACTOR) * DT;
    if (meter.progress >= 1) {
      const previous = meter.owner;
      meter.owner = side;
      meter.claimant = 0;
      meter.progress = 0;
      const winner = sideOfOwner(side)!;
      state.stats[winner].captures++;
      const loser = sideOfOwner(previous);
      emit(state, "capture", winner, `${winner === "player" ? "我方" : "对手"}占领了${poi.name}`);
      if (loser) emit(state, "lost", loser, `${loser === "player" ? "我方" : "对手"}失去了${poi.name}`);
      recomputeZones(graph, state);
    }
  });
}

/** Multi-source Dijkstra: how far every node is from the nearest source, up to `radius` metres. */
function reach(graph: GameGraph, sources: number[], radius: number): Float64Array {
  const dist = new Float64Array(graph.nodes.length).fill(Infinity);
  const queue: number[] = [];
  for (const source of sources) {
    dist[source] = 0;
    queue.push(source);
  }
  // Small graph: a simple label-correcting sweep is fast enough and needs no heap.
  while (queue.length > 0) {
    const at = queue.shift()!;
    for (const arc of graph.adj[at]) {
      const next = dist[at] + graph.edges[arc.edge].length;
      if (next <= radius && next < dist[arc.to]) {
        dist[arc.to] = next;
        queue.push(arc.to);
      }
    }
  }
  return dist;
}

/** Connected groups of one side's landmarks: two are connected when the road between them is at most ZONE_LINK_M. */
export function zoneGroups(graph: GameGraph, owned: number[]): number[][] {
  const seen = new Set<number>();
  const groups: number[][] = [];
  for (const start of owned) {
    if (seen.has(start)) continue;
    const group: number[] = [];
    const stack = [start];
    seen.add(start);
    while (stack.length > 0) {
      const at = stack.pop()!;
      group.push(at);
      for (const other of owned) {
        if (!seen.has(other) && graph.poiDistance[at][other] <= ZONE_LINK_M) {
          seen.add(other);
          stack.push(other);
        }
      }
    }
    groups.push(group);
  }
  return groups;
}

export function recomputeZones(graph: GameGraph, state: GameState): void {
  const near: Record<Side, Float64Array> = { player: new Float64Array(0), ai: new Float64Array(0) };
  for (const side of SIDES) {
    const owned = ownedPois(state, side);
    const groups = zoneGroups(graph, owned);
    state.zoneSize[side] = groups.reduce((most, group) => Math.max(most, group.length), 0);
    let rate = 0;
    for (const group of groups) {
      const multiplier = 1 + ZONE_STEP * (group.length - 1);
      for (const index of group) rate += POI_INCOME[graph.pois[index].kind] * multiplier;
    }
    state.rate[side] = rate;
    near[side] = reach(graph, owned.map((index) => graph.pois[index].node), ZONE_RADIUS_M);
  }
  const ownerOf = (node: number): 0 | 1 | 2 => {
    const p = near.player[node];
    const a = near.ai[node];
    if (p === Infinity && a === Infinity) return 0;
    if (Math.abs(p - a) < 1) return 0;
    return p < a ? 1 : 2;
  };
  graph.edges.forEach((edge, index) => {
    const x = ownerOf(edge.a);
    const y = ownerOf(edge.b);
    state.edgeOwner[index] = x === y ? x : x === 0 ? y : y === 0 ? x : 3;
  });
  state.zoneVersion++;
}

function stepOrders(graph: GameGraph, state: GameState): void {
  if (state.time >= state.nextOrder.at) spawnOrder(graph, state);
  for (const order of state.orders) {
    if (order.state === "open") {
      if (state.time >= order.expiresAt) {
        order.state = "expired";
        emit(state, "expire", null, `订单超时无人接单：${orderLabel(graph, order)}`);
        continue;
      }
      const origin = graph.nodes[order.origin];
      let taker: Unit | null = null;
      let best = PICKUP_M;
      for (const unit of state.units) {
        if (unit.kind !== "courier" || unit.carrying) continue;
        const d = Math.hypot(unit.x - origin.x, unit.y - origin.y);
        if (d <= best) {
          best = d;
          taker = unit;
        }
      }
      if (taker) {
        order.state = "carried";
        order.carrier = taker.id;
        order.expiresAt = state.time + ORDER_CARRY_SECONDS;
        taker.carrying = order.id;
        // A player's courier that was standing still heads for the destination at once (a unit that is already
        // on its way keeps its route); the player can redirect it at any time.
        if (taker.side === "player" && taker.dest === null) {
          const plan = planMove(graph, taker, order.dest);
          if (plan) applyPlan(taker, plan);
        }
        emit(state, "pickup", taker.side, `${taker.side === "player" ? "我方" : "对手"}接到订单：${orderLabel(graph, order)}`);
      }
    } else if (order.state === "carried") {
      const carrier = unitById(state, order.carrier!);
      if (!carrier) continue;
      const dest = graph.nodes[order.dest];
      if (Math.hypot(carrier.x - dest.x, carrier.y - dest.y) <= DELIVER_M) {
        const points = deliveryPayout(graph, state, carrier.side, order);
        state.stats[carrier.side].delivery += points;
        state.stats[carrier.side].deliveries++;
        order.state = "done";
        carrier.carrying = null;
        emit(state, "delivery", carrier.side, `${carrier.side === "player" ? "我方" : "对手"}送达订单 +${points}${order.met ? "（路线加成）" : ""}`);
      } else if (state.time >= order.expiresAt) {
        order.state = "expired";
        carrier.carrying = null;
        emit(state, "expire", carrier.side, `订单超时：${orderLabel(graph, order)}`);
      }
    }
  }
}

function stepIntercepts(graph: GameGraph, state: GameState): void {
  for (const patrol of state.units) {
    if (patrol.kind !== "patrol" || patrol.carrying || state.time < patrol.interceptReadyAt) continue;
    for (const target of state.units) {
      if (target.side === patrol.side || !target.carrying) continue;
      if (Math.hypot(target.x - patrol.x, target.y - patrol.y) > INTERCEPT_M) continue;
      const order = state.orders.find((candidate) => candidate.id === target.carrying);
      if (!order) continue;
      target.carrying = null;
      target.route = []; // it finishes the road under it and stops
      target.dest = null;
      target.slowUntil = state.time + HIT_SLOW_SECONDS;
      patrol.carrying = order.id;
      order.carrier = patrol.id;
      patrol.interceptReadyAt = state.time + INTERCEPT_COOLDOWN;
      state.stats[patrol.side].intercepts++;
      // A seizing patrol of the player that was standing still heads for the order's destination.
      if (patrol.side === "player" && patrol.dest === null) {
        const plan = planMove(graph, patrol, order.dest);
        if (plan) applyPlan(patrol, plan);
      }
      emit(state, "intercept", patrol.side, `${patrol.side === "player" ? "我方" : "对手"}拦截并夺取了订单`);
      break;
    }
  }
}

/** Advance the game by one fixed tick (the AI is stepped by the caller, see game.ts). */
export function stepGame(graph: GameGraph, state: GameState): void {
  if (state.status !== "running") return;
  state.tick++;
  state.time = Math.round(state.tick * DT * 1000) / 1000;
  for (const unit of state.units) moveUnit(graph, state, unit);
  stepCapture(graph, state);
  stepIntercepts(graph, state);
  stepOrders(graph, state);
  state.jams = state.jams.filter((jam) => jam.until > state.time);
  for (const side of SIDES) {
    const hubs = ownedOfKind(graph, state, side, "hub");
    state.energy[side] = Math.min(ENERGY_MAX, state.energy[side] + (ENERGY_BASE_RATE + ENERGY_HUB_RATE * hubs) * DT);
    state.stats[side].control += state.rate[side] * DT;
  }
  if (state.time >= MATCH_SECONDS) finishGame(state);
}

export function totalScore(state: GameState, side: Side): number {
  return Math.round(state.stats[side].control + state.stats[side].delivery);
}

function finishGame(state: GameState): void {
  state.status = "over";
  const p = totalScore(state, "player");
  const a = totalScore(state, "ai");
  state.winner = p === a ? "draw" : p > a ? "player" : "ai";
  emit(state, "end", null, "对局结束");
}

export function pauseGame(state: GameState, paused: boolean): void {
  if (paused && state.status === "running") state.status = "paused";
  else if (!paused && state.status === "paused") state.status = "running";
}

export const sideName = (side: Side): string => (side === "player" ? "我方" : "对手");

/** The unit's order, if it carries one. */
export function carriedOrder(state: GameState, unit: Unit): Order | undefined {
  return unit.carrying ? state.orders.find((order) => order.id === unit.carrying) : undefined;
}
