import { ORDER_BONUS_FACTOR } from "../engine/constants.ts";
import { edgePoints, pointOnEdge } from "../engine/graph.ts";
import { deliveryPayout, orderLabel, type MovePlan } from "../engine/sim.ts";
import type { Dir, GameGraph, GameState, Leg, Pt, Unit } from "../engine/types.ts";

/** The part of a road walked in `dir` from `fromAlong` metres on to its end, as local points. */
function legPoints(graph: GameGraph, leg: Leg, fromAlong: number): Pt[] {
  const edge = graph.edges[leg.edge];
  const points = edgePoints(edge, leg.dir);
  // Distance of each point from where the walk starts.
  const walked = leg.dir === 1 ? edge.cum : edge.cum.map((distance) => edge.length - distance).reverse();
  const start = pointOnEdge(edge, leg.dir as Dir, fromAlong);
  return [start, ...points.filter((_, index) => walked[index] > fromAlong + 1e-6)];
}

/** The line of a route from where the unit is now: the rest of the road it is on, then every road after it. */
export function routeLine(graph: GameGraph, from: Pt, current: (Leg & { along: number }) | null, legs: Leg[]): [number, number][] {
  const points: Pt[] = [from];
  if (current) points.push(...legPoints(graph, current, current.along));
  for (const leg of legs) points.push(...legPoints(graph, leg, 0));
  const unique = points.filter((point, index) => index === 0 || Math.hypot(point.x - points[index - 1].x, point.y - points[index - 1].y) > 0.05);
  return unique.map((point) => graph.toLngLat(point));
}

/** The line of a move plan. */
export function planLine(graph: GameGraph, unit: Unit, plan: MovePlan): [number, number][] {
  const from = plan.leg ? pointOnEdge(graph.edges[plan.leg.edge], plan.leg.dir, plan.leg.along) : { x: unit.x, y: unit.y };
  return routeLine(graph, from, plan.leg, plan.legs);
}

/** The line of the route a unit is following now. */
export function unitRouteLine(graph: GameGraph, unit: Unit): [number, number][] {
  return routeLine(graph, { x: unit.x, y: unit.y }, unit.leg, unit.route);
}

export interface PlanSummary {
  destination: string;
  /** Seconds at the unit's present speed without boosts. */
  seconds: number;
  metres: number;
  /** What the route is worth, said for the player: a bonus it earns, one it misses, or nothing to say. */
  bonus: { state: "earned" | "met" | "missed" | "none"; text: string };
  /** The payout of the order the unit carries, with the bonus when the route earns it. */
  payout: number | null;
  river: boolean;
  park: boolean;
}

/**
 * What a route preview says: the destination, how long it takes, and, for a unit that carries an order, whether this
 * route earns the order's bonus (a water bridge or a park greenway) and so what it pays.
 */
export function summarisePlan(graph: GameGraph, state: GameState, unit: Unit, plan: MovePlan): PlanSummary {
  const poi = graph.poiAtNode.get(plan.dest);
  const destination = poi === undefined ? (graph.nodes[plan.dest].id.replace(/^n/, "路口 ")) : graph.pois[poi].name;
  const order = unit.carrying ? state.orders.find((candidate) => candidate.id === unit.carrying) : undefined;
  let bonus: PlanSummary["bonus"] = { state: "none", text: "" };
  let payout: number | null = null;
  if (order) {
    const label = order.bonus === "bridge" ? graph.rules.waterBridge : "公园绿道";
    const reaches = order.dest === plan.dest;
    const feature = order.bonus === "bridge" ? plan.river : plan.park;
    if (order.met) bonus = { state: "met", text: `已达成${label}加成` };
    else if (!reaches) bonus = { state: "none", text: `送达前需途经${label}` };
    else if (feature) bonus = { state: "earned", text: `途经${label}，加成 ×${ORDER_BONUS_FACTOR}` };
    else bonus = { state: "missed", text: `未途经${label}，无加成` };
    if (reaches) payout = deliveryPayout(graph, state, unit.side, { ...order, met: order.met || feature });
  }
  return { destination, seconds: plan.seconds, metres: plan.length, bonus, payout, river: plan.river, park: plan.park };
}

/** "37 秒", "1 分 05 秒". */
export function formatEta(seconds: number): string {
  const whole = Math.max(1, Math.round(seconds));
  return whole < 60 ? `${whole} 秒` : `${Math.floor(whole / 60)} 分 ${String(whole % 60).padStart(2, "0")} 秒`;
}

export interface ScreenNode {
  index: number;
  x: number;
  y: number;
}

/** The node nearest to a pointer, within `radius` pixels, or null. Ties go to the lower index so the choice is stable. */
export function pickNode(nodes: readonly ScreenNode[], pointer: { x: number; y: number }, radius: number): number | null {
  let best: number | null = null;
  let bestD = radius;
  for (const node of nodes) {
    const distance = Math.hypot(node.x - pointer.x, node.y - pointer.y);
    if (distance < bestD || (distance === bestD && best !== null && node.index < best)) {
      bestD = distance;
      best = node.index;
    }
  }
  return best;
}

export { orderLabel };
