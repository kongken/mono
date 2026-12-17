import { BOOST_COST, CAPTURE_RATE, CARRY_SPEED, INTERCEPT_M, JAM_COST, JAM_RADIUS_M, OTHER, SIDE_OWNER, UNIT_SPEED, WARP_COST } from "./constants.ts";
import { findPath, routeFeatures } from "./graph.ts";
import { applyCommand, carriedOrder, intentVisible, isJammed, planMove, unitById } from "./sim.ts";
import type { GameGraph, GameState, GPoi, Order, Side, Unit } from "./types.ts";

/**
 * The rule-based opponent. Once a second it looks at the score, its energy, the open orders and where the other
 * side's units are, and gives each of its two units one job: take a valuable landmark nobody holds, race for an
 * order, deliver the one it carries, or (for the patrol car) get ahead of an enemy order carrier on the road it
 * has to take and block it, usually at a Suzhou Creek bridge. It plays through the same commands as a person, so
 * it obeys the same energy, cooldown and visibility rules; it only reads the other side's route when the owner of
 * that route holds no park (see `intentVisible`).
 */

export type AiPlanKind = "capture" | "pickup" | "deliver" | "block" | "idle";
export interface AiPlan {
  kind: AiPlanKind;
  node: number;
}
export interface AiMemory {
  plans: Map<string, AiPlan>;
}

export const newAiMemory = (): AiMemory => ({ plans: new Map() });

const KIND_WEIGHT: Record<GPoi["kind"], number> = { hub: 1.35, commercial: 1.15, park: 0.9 };
/** The AI keeps this much energy back for a jam when it spends on boosts and warps. */
const JAM_RESERVE = JAM_COST;

const sideOwner = (side: Side) => SIDE_OWNER[side];

function enemies(state: GameState, side: Side): Unit[] {
  return state.units.filter((unit) => unit.side === OTHER[side]);
}

function moveTo(graph: GameGraph, state: GameState, memory: AiMemory, unit: Unit, kind: AiPlanKind, node: number): void {
  memory.plans.set(unit.id, { kind, node });
  if (unit.dest === node) return;
  if (unit.leg === null && unit.node === node && unit.route.length === 0) return;
  applyCommand(graph, state, { type: "move", unitId: unit.id, node });
}

function canBoost(state: GameState, side: Side, reserve: number): boolean {
  return state.time >= state.ready[side].boost && state.energy[side] >= BOOST_COST + reserve;
}

/** The best landmark for a unit to go and take, or null. */
function chooseCapture(graph: GameGraph, state: GameState, memory: AiMemory, unit: Unit): GPoi | null {
  const side = unit.side;
  const mine = SIDE_OWNER[side];
  const claimed = new Set<number>();
  for (const other of state.units) {
    if (other.side !== side || other.id === unit.id) continue;
    const plan = memory.plans.get(other.id);
    if (plan?.kind === "capture") claimed.add(plan.node);
  }
  const ownedNow = state.pois.map((poi, index) => (poi.owner === mine ? index : -1)).filter((index) => index >= 0);
  let best: GPoi | null = null;
  let bestScore = 0;
  for (const poi of graph.pois) {
    const meter = state.pois[poi.index];
    if (meter.owner === mine || claimed.has(poi.node)) continue;
    const plan = planMove(graph, unit, poi.node);
    if (!plan || plan.seconds > 80) continue;
    const captureTime = 1 / CAPTURE_RATE[unit.kind];
    let score = (KIND_WEIGHT[poi.kind] * (meter.owner !== 0 ? 1.25 : 1)) / (plan.seconds + captureTime + 4);
    if (ownedNow.some((index) => graph.poiDistance[index][poi.index] <= 700)) score *= 1.3;
    if (score > bestScore) {
      bestScore = score;
      best = poi;
    }
  }
  return best;
}

function standingOnUnfinishedCapture(graph: GameGraph, state: GameState, unit: Unit): boolean {
  if (unit.leg !== null || unit.route.length > 0) return false;
  const index = graph.poiAtNode.get(unit.node);
  return index !== undefined && state.pois[index].owner !== sideOwner(unit.side);
}

function courierThink(graph: GameGraph, state: GameState, memory: AiMemory, unit: Unit): void {
  const side = unit.side;
  const order = carriedOrder(state, unit);
  const foes = enemies(state, side);
  if (order) {
    moveTo(graph, state, memory, unit, "deliver", order.dest);
    const threatened = foes.some((foe) => foe.kind === "patrol" && Math.hypot(foe.x - unit.x, foe.y - unit.y) < 280);
    if (threatened && state.time >= unit.boostUntil && canBoost(state, side, 0)) applyCommand(graph, state, { type: "boost", side, unitId: unit.id });
    return;
  }

  // Race for an open order when this courier can get there with time to spare and is not clearly beaten to it.
  let bestOrder: Order | null = null;
  let bestScore = 0;
  let bestEta = 0;
  let rivalEta = Infinity;
  for (const order of state.orders) {
    if (order.state !== "open") continue;
    const plan = planMove(graph, unit, order.origin);
    if (!plan || plan.seconds + 4 > order.expiresAt - state.time) continue;
    const rival = Math.min(
      ...foes.filter((foe) => foe.kind === "courier" && !foe.carrying).map((foe) => planMove(graph, foe, order.origin)?.seconds ?? Infinity),
      Infinity,
    );
    if (plan.seconds > rival + 6) continue;
    const score = order.value / (plan.seconds + 10);
    if (score > bestScore) {
      bestScore = score;
      bestOrder = order;
      bestEta = plan.seconds;
      rivalEta = rival;
    }
  }
  if (bestOrder) {
    moveTo(graph, state, memory, unit, "pickup", bestOrder.origin);
    if (bestEta > rivalEta - 3 && bestEta < rivalEta + 9 && state.time >= unit.boostUntil && canBoost(state, side, JAM_RESERVE)) {
      applyCommand(graph, state, { type: "boost", side, unitId: unit.id });
    }
    return;
  }
  captureThink(graph, state, memory, unit);
}

function captureThink(graph: GameGraph, state: GameState, memory: AiMemory, unit: Unit): void {
  if (standingOnUnfinishedCapture(graph, state, unit)) return; // keep filling the meter
  const target = chooseCapture(graph, state, memory, unit);
  if (target) {
    maybeWarp(graph, state, unit, target.node);
    moveTo(graph, state, memory, unit, "capture", target.node);
  } else {
    memory.plans.set(unit.id, { kind: "idle", node: unit.node });
  }
}

/** Jump between two owned hubs when it saves a long drive and the energy is not needed for a jam. */
function maybeWarp(graph: GameGraph, state: GameState, unit: Unit, target: number): void {
  const side = unit.side;
  const here = unit.leg === null ? graph.poiAtNode.get(unit.node) : undefined;
  if (here === undefined || graph.pois[here].kind !== "hub" || state.pois[here].owner !== sideOwner(side)) return;
  if (state.time < state.ready[side].warp || state.energy[side] < WARP_COST + JAM_RESERVE + 10 || isJammed(state, unit)) return;
  const direct = planMove(graph, unit, target);
  if (!direct || direct.seconds < 26) return;
  let best: { poi: GPoi; seconds: number } | null = null;
  for (const hub of graph.pois) {
    if (hub.kind !== "hub" || hub.index === here || state.pois[hub.index].owner !== sideOwner(side)) continue;
    const path = findPath(graph, hub.node, target);
    if (!path) continue;
    const seconds = path.effort / UNIT_SPEED[unit.kind];
    if (!best || seconds < best.seconds) best = { poi: hub, seconds };
  }
  if (best && best.seconds + 12 < direct.seconds) applyCommand(graph, state, { type: "warp", side, unitId: unit.id, poi: best.poi.index });
}

function patrolThink(graph: GameGraph, state: GameState, memory: AiMemory, unit: Unit): void {
  const side = unit.side;
  const carrier = enemies(state, side).find((foe) => foe.carrying);
  if (carrier && !unit.carrying) {
    const order = carriedOrder(state, carrier)!;
    // Where the carrier will go: what its owner shows (its route), or the shortest road to the order's destination.
    let nodes: number[] = [];
    if (intentVisible(graph, state, side, carrier) && (carrier.leg || carrier.route.length > 0)) {
      const start = carrier.leg ? (carrier.leg.dir === 1 ? graph.edges[carrier.leg.edge].b : graph.edges[carrier.leg.edge].a) : carrier.node;
      nodes = [start];
      for (const leg of carrier.route) {
        const edge = graph.edges[leg.edge];
        nodes.push(leg.dir === 1 ? edge.b : edge.a);
      }
    } else {
      const start = carrier.leg ? (carrier.leg.dir === 1 ? graph.edges[carrier.leg.edge].b : graph.edges[carrier.leg.edge].a) : carrier.node;
      nodes = findPath(graph, start, order.dest)?.nodes ?? [];
    }
    const carrierSpeed = UNIT_SPEED[carrier.kind] * CARRY_SPEED[carrier.kind] * 1.08;
    const headStart = carrier.leg ? (graph.edges[carrier.leg.edge].length - carrier.leg.along) / carrierSpeed : 0;
    // Walk the carrier's road and take the first node (a creek bridge if one is reachable first) that this patrol
    // can reach before the carrier does; failing that, one it can reach only a moment late, because a carrier in a
    // jam field or after a hit is slow and a patrol waiting on its road still meets it.
    const crossesCreek = (from: number, to: number) => {
      const step = findPath(graph, from, to);
      return step ? routeFeatures(graph, step.legs).river : false;
    };
    let choice: { node: number; bridge: boolean } | null = null;
    for (const slack of [-2, 1.5]) {
      let elapsed = headStart;
      for (let i = 0; i < nodes.length && !(choice && choice.bridge); i++) {
        if (i > 0) elapsed += (findPath(graph, nodes[i - 1], nodes[i])?.length ?? 0) / carrierSpeed;
        if (elapsed < (slack < 0 ? 3 : 0)) continue;
        const mine = planMove(graph, unit, nodes[i]);
        if (!mine || mine.seconds + slack > elapsed) continue;
        const onBridge = i + 1 < nodes.length && crossesCreek(nodes[i], nodes[i + 1]);
        if (!choice || (onBridge && !choice.bridge)) choice = { node: nodes[i], bridge: onBridge };
      }
      if (choice) break;
    }
    if (choice) {
      moveTo(graph, state, memory, unit, "block", choice.node);
      const near = Math.hypot(carrier.x - unit.x, carrier.y - unit.y);
      const anchored = unit.leg === null && unit.node === choice.node;
      if (anchored && near < JAM_RADIUS_M * 1.6 && state.time >= state.ready[side].jam && state.energy[side] >= JAM_COST) {
        applyCommand(graph, state, { type: "jam", side, unitId: unit.id });
      }
      if (!anchored && near < 320 && near > INTERCEPT_M && state.time >= unit.boostUntil && canBoost(state, side, JAM_RESERVE)) {
        applyCommand(graph, state, { type: "boost", side, unitId: unit.id });
      }
      return;
    }
  }
  if (unit.carrying) {
    const order = carriedOrder(state, unit);
    if (order) moveTo(graph, state, memory, unit, "deliver", order.dest);
    return;
  }
  captureThink(graph, state, memory, unit);
}

/** One round of decisions for a side. The caller runs it about once a second. */
export function aiThink(graph: GameGraph, state: GameState, memory: AiMemory, side: Side): void {
  for (const unit of state.units) {
    if (unit.side !== side) continue;
    if (unit.kind === "courier") courierThink(graph, state, memory, unit);
    else patrolThink(graph, state, memory, unit);
  }
}

export { unitById };
