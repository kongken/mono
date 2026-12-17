// Checks of a map that the unit tests only touch: can both sides reach everything, where do the routes squeeze
// through, how are the orders spread, and does the rule AI win about as often from either side. It is not part of
// the build; run it after changing a map or the rules and copy the numbers into docs/pulsegrid/spec.md:
//
//   npm run analyze -w @kongken/pulsegrid -- guangzhou-liwan --games 150
//
// Everything here is deterministic (fixed seeds 1..N), so the same data and rules print the same numbers.
import { AREAS, findArea, graphOf } from "../src/data/areas.ts";
import { MATCH_SECONDS, UNIT_SPEED } from "../src/engine/constants.ts";
import { Game } from "../src/engine/game.ts";
import { findPath, routeFeatures } from "../src/engine/graph.ts";
import { totalScore } from "../src/engine/sim.ts";
import type { GameGraph, Side } from "../src/engine/types.ts";

const args = process.argv.slice(2);
const areaId = args.find((arg) => !arg.startsWith("--")) ?? "shanghai-bund";
const gamesFlag = args.indexOf("--games");
const GAMES = gamesFlag >= 0 ? Number(args[gamesFlag + 1]) : 150;
const area = findArea(areaId);
if (!area) {
  console.error(`unknown area ${areaId}; choose one of ${AREAS.map((a) => a.id).join(", ")}`);
  process.exit(1);
}
const graph: GameGraph = graphOf(area);
const pct = (value: number, total: number) => `${((100 * value) / Math.max(1, total)).toFixed(1)}%`;
const mean = (values: number[]) => values.reduce((a, b) => a + b, 0) / Math.max(1, values.length);

console.log(`# ${area.id}: ${graph.nodes.length} nodes, ${graph.edges.length} edges, ${graph.pois.length} landmarks, rules.crossing=${graph.rules.crossing}`);

// ---- reachability -------------------------------------------------------------------------------------------------
const startNode = (side: Side, kind: "courier" | "patrol") => graph.pois.find((p) => p.id === graph.rules.starts[side][kind])!.node;
const seconds = (from: number, to: number, speed: number) => (findPath(graph, from, to)?.effort ?? Infinity) / speed;
let unreachable = 0;
for (const a of graph.pois) for (const b of graph.pois) if (a !== b && !findPath(graph, a.node, b.node)) unreachable++;
console.log(`\n## Reachability\nunreachable landmark pairs: ${unreachable}`);
const rows = graph.pois.map((poi) => {
  const p = Math.min(...(["courier", "patrol"] as const).map((k) => seconds(startNode("player", k), poi.node, UNIT_SPEED[k])));
  const a = Math.min(...(["courier", "patrol"] as const).map((k) => seconds(startNode("ai", k), poi.node, UNIT_SPEED[k])));
  return { id: poi.id, kind: poi.kind, player: p, ai: a };
});
console.log("landmark                      kind        player-s  ai-s   (nearest of the side's two units)");
for (const r of rows) console.log(`${r.id.padEnd(29)} ${r.kind.padEnd(11)} ${r.player.toFixed(1).padStart(7)} ${r.ai.toFixed(1).padStart(6)}`);
console.log(`mean seconds to a landmark: player ${mean(rows.map((r) => r.player)).toFixed(1)}, ai ${mean(rows.map((r) => r.ai)).toFixed(1)}; the nearer side to ${rows.filter((r) => r.player < r.ai).length} of ${rows.length} landmarks is the player`);
console.log(`slowest landmark from either start: ${Math.max(...rows.map((r) => Math.min(r.player, r.ai))).toFixed(1)} s (courier-equivalent)`);

// ---- bottlenecks ---------------------------------------------------------------------------------------------------
const uses = new Map<number, number>();
let pairs = 0;
let viaWater = 0;
const waterUse = new Map<number, number>();
for (const a of graph.pois) {
  for (const b of graph.pois) {
    if (a.index >= b.index) continue;
    const path = findPath(graph, a.node, b.node);
    if (!path) continue;
    pairs++;
    for (const leg of path.legs) uses.set(leg.edge, (uses.get(leg.edge) ?? 0) + 1);
    const bridges = path.legs.filter((leg) => graph.edges[leg.edge].river);
    if (bridges.length > 0) viaWater++;
    for (const leg of new Set(bridges.map((l) => l.edge))) waterUse.set(leg, (waterUse.get(leg) ?? 0) + 1);
  }
}
console.log(`\n## Route bottlenecks (fastest route between every pair of ${graph.pois.length} landmarks, ${pairs} pairs)`);
console.log(`pairs whose fastest route uses a water bridge: ${viaWater} (${pct(viaWater, pairs)})`);
const describe = (edgeIndex: number) => {
  const edge = graph.edges[edgeIndex];
  return `${edge.name || "(unnamed)"} [${edge.type}${edge.river ? ", water bridge" : ""}, ${Math.round(edge.length)} m]`;
};
console.log("busiest roads (share of those pairs):");
for (const [edge, n] of [...uses].sort((x, y) => y[1] - x[1]).slice(0, 8)) console.log(`  ${pct(n, pairs).padStart(6)}  ${describe(edge)}`);
if (waterUse.size > 0) {
  console.log("water bridges, by use:");
  for (const [edge, n] of [...waterUse].sort((x, y) => y[1] - x[1])) console.log(`  ${pct(n, pairs).padStart(6)}  ${describe(edge)}`);
}

// ---- matches -------------------------------------------------------------------------------------------------------
console.log(`\n## ${GAMES} rule-AI vs rule-AI matches (seeds 1..${GAMES}; the player's side is played by the same AI)`);
let playerWins = 0;
let aiWins = 0;
let draws = 0;
const scores = { player: 0, ai: 0 };
const poiOrigin = new Map<string, number>();
const poiDest = new Map<string, number>();
const kinds = { hub: 0, commercial: 0, park: 0 };
let orders = 0;
let bridgeOrders = 0;
let bridgeOrdersMet = 0;
let parkOrders = 0;
let parkOrdersMet = 0;
let delivered = 0;
let expired = 0;
const lengths: number[] = [];
let captures = 0;
let intercepts = 0;
let leadChanges = 0;
let originNearPlayer = 0;
let originNearAi = 0;
const poiOf = (node: number) => graph.pois[graph.poiAtNode.get(node)!];
for (let seed = 1; seed <= GAMES; seed++) {
  const game = new Game(graph, { seed, aiSides: ["player", "ai"] });
  game.start();
  let leader: Side | null = null;
  while (game.status === "running") {
    game.tick();
    if (game.state.tick % 100 === 0) {
      const now: Side | null = totalScore(game.state, "player") > totalScore(game.state, "ai") ? "player" : totalScore(game.state, "ai") > totalScore(game.state, "player") ? "ai" : leader;
      if (leader && now && now !== leader) leadChanges++;
      leader = now;
    }
  }
  const s = game.state;
  if (s.winner === "player") playerWins++;
  else if (s.winner === "ai") aiWins++;
  else draws++;
  scores.player += totalScore(s, "player");
  scores.ai += totalScore(s, "ai");
  captures += s.stats.player.captures + s.stats.ai.captures;
  intercepts += s.stats.player.intercepts + s.stats.ai.intercepts;
  for (const order of s.orders) {
    orders++;
    const o = poiOf(order.origin);
    const d = poiOf(order.dest);
    poiOrigin.set(o.id, (poiOrigin.get(o.id) ?? 0) + 1);
    poiDest.set(d.id, (poiDest.get(d.id) ?? 0) + 1);
    kinds[o.kind]++;
    lengths.push(graph.poiDistance[o.index][d.index]);
    if (order.bonus === "bridge") {
      bridgeOrders++;
      if (order.met) bridgeOrdersMet++;
    } else {
      parkOrders++;
      if (order.met) parkOrdersMet++;
    }
    if (order.state === "done") delivered++;
    if (order.state === "expired") expired++;
    const near = rows.find((r) => r.id === o.id)!;
    if (near.player < near.ai - 3) originNearPlayer++;
    else if (near.ai < near.player - 3) originNearAi++;
  }
}
console.log(`player side ${playerWins} wins, ${aiWins} losses, ${draws} draws (${pct(playerWins, GAMES)} / ${pct(aiWins, GAMES)}); mean score ${(scores.player / GAMES).toFixed(0)} vs ${(scores.ai / GAMES).toFixed(0)}`);
console.log(`per match: ${(orders / GAMES).toFixed(1)} orders, ${(delivered / GAMES).toFixed(1)} delivered, ${(expired / GAMES).toFixed(1)} expired, ${(captures / GAMES).toFixed(1)} captures, ${(intercepts / GAMES).toFixed(1)} interceptions, ${(leadChanges / GAMES).toFixed(1)} lead changes (sampled every 10 s)`);
console.log(`orders: water bridge ${bridgeOrders} (bonus earned in ${pct(bridgeOrdersMet, bridgeOrders)} of those), park greenway ${parkOrders} (earned in ${pct(parkOrdersMet, parkOrders)})`);
console.log(`order length (network metres): min ${Math.round(Math.min(...lengths))}, mean ${Math.round(mean(lengths))}, max ${Math.round(Math.max(...lengths))}`);
console.log(`order origins by landmark kind: hub ${pct(kinds.hub, orders)}, commercial ${pct(kinds.commercial, orders)}, park ${pct(kinds.park, orders)}; origin nearer to the player's starts ${pct(originNearPlayer, orders)}, to the AI's ${pct(originNearAi, orders)} (more than 3 s nearer)`);
console.log("order origin / destination share by landmark:");
for (const poi of graph.pois) console.log(`  ${poi.id.padEnd(29)} ${pct(poiOrigin.get(poi.id) ?? 0, orders).padStart(6)} ${pct(poiDest.get(poi.id) ?? 0, orders).padStart(6)}`);

// ---- a player that does nothing ------------------------------------------------------------------------------------
const IDLE = Math.min(100, GAMES);
let idleWins = 0;
let idleScore = 0;
let idleAi = 0;
for (let seed = 1; seed <= IDLE; seed++) {
  const game = new Game(graph, { seed });
  game.start();
  while (game.status === "running") game.tick();
  if (game.state.winner === "player") idleWins++;
  idleScore += totalScore(game.state, "player");
  idleAi += totalScore(game.state, "ai");
}
console.log(`\n## A player who only sits on the start (${IDLE} matches vs the rule AI, ${MATCH_SECONDS} s)\nplayer wins ${idleWins}, mean score ${(idleScore / IDLE).toFixed(0)} vs ${(idleAi / IDLE).toFixed(0)}`);
void routeFeatures;
