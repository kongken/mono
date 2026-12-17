import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { readFileSync, statSync } from "node:fs";
import { test } from "node:test";
import { gunzipSync } from "node:zlib";
import { AREAS, DEFAULT_AREA_ID, findArea, graphOf } from "../data/areas.ts";
import { AREA_RULES } from "./areas.ts";
import { Game } from "./game.ts";
import { findPath, lengthsFrom } from "./graph.ts";
import { totalScore } from "./sim.ts";
import type { Side } from "./types.ts";

const rootUrl = (path: string) => new URL(`../../${path}`, import.meta.url);

test("two maps are registered, Shanghai is the default, and every map has its own rules", () => {
  assert.deepEqual(AREAS.map((area) => area.id), ["shanghai-bund", "guangzhou-liwan"]);
  assert.equal(DEFAULT_AREA_ID, "shanghai-bund");
  assert.equal(findArea("nowhere"), undefined);
  assert.equal(findArea(null), undefined);
  assert.deepEqual(Object.keys(AREA_RULES).sort(), AREAS.map((area) => area.id).sort());
  for (const area of AREAS) {
    assert.equal(area.pack.meta.area.id, area.id);
    assert.equal(graphOf(area), graphOf(area), "the graph is built once");
    assert.equal(graphOf(area).rules, AREA_RULES[area.id]);
  }
});

for (const area of AREAS) {
  const graph = graphOf(area);
  const { pack } = area;
  const { bbox } = pack.meta.area;

  test(`${area.id}: the road data is sound, inside its box, one strongly connected network`, () => {
    assert.equal(new Set(pack.nodes.map((node) => node.id)).size, pack.nodes.length);
    for (const node of pack.nodes) assert.ok(node.lat >= bbox.south && node.lat <= bbox.north && node.lng >= bbox.west && node.lng <= bbox.east, `${node.id} is outside the box`);
    assert.ok(pack.nodes.length >= 100 && pack.nodes.length <= 300, `${pack.nodes.length} nodes`);
    assert.equal(pack.meta.stats.nodes, pack.nodes.length);
    assert.equal(pack.meta.stats.edges, pack.edges.length);
    assert.ok(statSync(rootUrl(`src/data/${area.id}.generated.ts`)).size < 200 * 1024);
    for (const origin of [0, Math.floor(graph.nodes.length / 2), graph.nodes.length - 1]) {
      const dist = lengthsFrom(graph, origin);
      for (const node of graph.nodes) assert.ok(Number.isFinite(dist[node.index]), `${node.id} is not reachable from ${graph.nodes[origin].id}`);
    }
    for (const edge of graph.edges) assert.ok(edge.length >= 2, `${edge.name}: ${edge.length} m`);
  });

  test(`${area.id}: every landmark is on the network, reachable both ways, and the starts are hubs of this map`, () => {
    for (const a of graph.pois) {
      for (const b of graph.pois) if (a !== b) assert.ok(findPath(graph, a.node, b.node), `${a.id} -> ${b.id}`);
    }
    assert.ok(pack.pois.length >= 15);
    const hubs = new Set(graph.pois.filter((poi) => poi.kind === "hub").map((poi) => poi.id));
    const starts = graph.rules.starts;
    const used = [starts.player.courier, starts.player.patrol, starts.ai.courier, starts.ai.patrol];
    for (const id of used) assert.ok(hubs.has(id), `${id} is not a hub of ${area.id}`);
    assert.equal(new Set(used).size, 4, "four different start hubs");
    for (const kind of ["hub", "commercial", "park"] as const) assert.ok(graph.pois.some((poi) => poi.kind === kind), kind);
    // The new game starts the four units on exactly these hubs.
    const game = new Game(graph, { seed: 1 });
    const at = (id: string) => game.state.units.find((unit) => unit.id === id)!.node;
    assert.equal(at("p-courier"), graph.pois.find((poi) => poi.id === starts.player.courier)!.node);
    assert.equal(at("p-patrol"), graph.pois.find((poi) => poi.id === starts.player.patrol)!.node);
    assert.equal(at("a-courier"), graph.pois.find((poi) => poi.id === starts.ai.courier)!.node);
    assert.equal(at("a-patrol"), graph.pois.find((poi) => poi.id === starts.ai.patrol)!.node);
  });

  test(`${area.id}: water bridges are marked, and the source is recorded with its licence and a checksum`, () => {
    const river = graph.edges.filter((edge) => edge.river);
    assert.ok(river.length >= 6, `${river.length} water bridges`);
    for (const edge of river) assert.equal(edge.type, "bridge");
    assert.equal(pack.meta.stats.riverBridges, river.length);
    const { source } = pack.meta;
    assert.match(source.inputSha256, /^[0-9a-f]{64}$/);
    assert.match(source.license, /ODbL/);
    assert.match(source.attribution, /OpenStreetMap/);
    assert.ok(statSync(rootUrl(source.seedFile)).isFile(), `${source.seedFile} is the seed the pack was built from`);
    assert.equal(JSON.parse(readFileSync(rootUrl(source.seedFile), "utf8")).area.id, area.id);
  });

  test(`${area.id}: orders ask for both a water bridge and a greenway, over a usable distance`, () => {
    const bonuses = new Set<string>();
    let longest = 0;
    for (const seed of [1, 2, 3, 4]) {
      const game = new Game(graph, { seed, aiSides: ["player", "ai"] });
      game.start();
      while (game.status === "running") game.tick();
      for (const order of game.state.orders) {
        bonuses.add(order.bonus);
        const d = graph.poiDistance[graph.poiAtNode.get(order.origin)!][graph.poiAtNode.get(order.dest)!];
        assert.ok(d >= 900 - 1, `${d} m between the ends of an order`);
        longest = Math.max(longest, d);
      }
    }
    assert.deepEqual([...bonuses].sort(), ["bridge", "park"]);
    assert.ok(longest > 1500);
  });

  test(`${area.id}: two rule AIs play whole 5-minute games, deterministically, and it is balanced enough`, () => {
    const play = (seed: number, aiSides: Side[]) => {
      const game = new Game(graph, { seed, aiSides });
      game.start();
      while (game.status === "running") game.tick();
      return game.state;
    };
    const a = play(5, ["player", "ai"]);
    const b = play(5, ["player", "ai"]);
    assert.equal(a.status, "over");
    assert.deepEqual([totalScore(a, "player"), totalScore(a, "ai"), a.events.length], [totalScore(b, "player"), totalScore(b, "ai"), b.events.length]);
    let playerWins = 0;
    const GAMES = 40;
    for (let seed = 1; seed <= GAMES; seed++) {
      const s = play(seed, ["player", "ai"]);
      assert.notEqual(s.winner, null, `seed ${seed}`);
      for (const side of ["player", "ai"] as const) assert.ok(totalScore(s, side) > 1000, `${side} scored ${totalScore(s, side)} on seed ${seed}`);
      if (s.winner === "player") playerWins++;
    }
    // The documented run is 150 games (docs/pulsegrid/spec.md); this is its cheap guard against a lopsided map.
    assert.ok(playerWins >= 12 && playerWins <= 28, `the player's side won ${playerWins} of ${GAMES}`);
    // A player who does nothing never beats the AI.
    for (let seed = 1; seed <= 6; seed++) assert.equal(play(seed, ["ai"]).winner, "ai", `idle player, seed ${seed}`);
  });
}

test("maps do not leak into each other: a match on one map leaves the other's graph and a new match untouched", () => {
  const [one, two] = AREAS.map((area) => graphOf(area));
  const snapshot = (graph: typeof one) => JSON.stringify({ edges: graph.edges.map((e) => [e.a, e.b, e.length, e.river]), pois: graph.pois.map((p) => [p.id, p.node]), rules: graph.rules });
  const before = [snapshot(one), snapshot(two)];
  const first = new Game(one, { seed: 3, aiSides: ["player", "ai"] });
  first.start();
  const second = new Game(two, { seed: 3, aiSides: ["player", "ai"] });
  second.start();
  for (let i = 0; i < 1500; i++) {
    first.tick();
    second.tick();
  }
  assert.deepEqual([snapshot(one), snapshot(two)], before, "playing never changes a graph");
  // The two matches only know their own landmarks.
  const ids = (game: Game, graph: typeof one) => new Set(game.state.pois.map((_, i) => graph.pois[i].id));
  for (const id of ids(first, one)) assert.ok(one.pois.some((p) => p.id === id));
  assert.equal(first.state.pois.length, one.pois.length);
  assert.equal(second.state.pois.length, two.pois.length);
  assert.ok(!two.pois.some((p) => p.id === "hub-peoples-square"));
  // A match that is played right after on the other map starts as new.
  const fresh = new Game(one, { seed: 3, aiSides: ["player", "ai"] });
  assert.equal(fresh.state.time, 0);
  assert.equal(totalScore(fresh.state, "player"), 0);
  assert.equal(fresh.state.orders.length, 0);
  assert.ok(fresh.state.pois.every((p) => p.owner === 0));
});

test("the Guangzhou snapshot is the data the pack was built from: its checksum matches the pack's record", () => {
  const gz = findArea("guangzhou-liwan")!;
  const raw = gunzipSync(readFileSync(rootUrl("data/snapshots/guangzhou-liwan.osm.json.gz")));
  assert.equal(createHash("sha256").update(raw).digest("hex"), gz.pack.meta.source.inputSha256);
  assert.equal(gz.pack.meta.source.query, "scripts/overpass.guangzhou-liwan.ql");
  const seedFile = JSON.parse(readFileSync(rootUrl("data/guangzhou-liwan.seed.json"), "utf8"));
  assert.equal(seedFile.area.id, "guangzhou-liwan");
  assert.equal(seedFile.pois.length, gz.pack.pois.length);
});
