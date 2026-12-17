import { SIDE_OWNER } from "../engine/constants.ts";
import { lengthsFrom } from "../engine/graph.ts";
import { carriedOrder } from "../engine/sim.ts";
import type { GameGraph, GameState, Unit } from "../engine/types.ts";

/**
 * Which hub a warp goes to. The page has one warp button, so it picks the owned hub that helps most: the one nearest
 * to where the unit is heading (the drop-off of the order it carries, else the pickup of the nearest open order),
 * and without a goal the one farthest from the unit. `null` when there is no other owned hub.
 */
export function chooseWarpTarget(graph: GameGraph, state: GameState, unit: Unit): number | null {
  const owner = SIDE_OWNER[unit.side];
  const here = unit.leg === null ? graph.poiAtNode.get(unit.node) : undefined;
  const hubs = graph.pois.filter((poi) => poi.kind === "hub" && state.pois[poi.index].owner === owner && poi.index !== here);
  if (hubs.length === 0) return null;
  const carried = carriedOrder(state, unit);
  let goal: number | null = carried ? carried.dest : null;
  if (goal === null && unit.kind === "courier") {
    const from = lengthsFrom(graph, unit.node >= 0 ? unit.node : graph.edges[unit.leg!.edge].a);
    const open = state.orders.filter((order) => order.state === "open").sort((a, b) => from[a.origin] - from[b.origin]);
    if (open.length > 0) goal = open[0].origin;
  }
  if (goal !== null) {
    const toGoal = lengthsFrom(graph, goal);
    return hubs.reduce((best, hub) => (toGoal[hub.node] < toGoal[best.node] ? hub : best)).index;
  }
  const origin = lengthsFrom(graph, unit.node >= 0 ? unit.node : graph.edges[unit.leg!.edge].a);
  return hubs.reduce((best, hub) => (origin[hub.node] > origin[best.node] ? hub : best)).index;
}
