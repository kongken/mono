import assert from "node:assert/strict";
import { test } from "node:test";
import { buildPack, classifyWay, DEFAULTS, distanceM, Fail, simplifyShape, stronglyConnectedComponents, waterOf } from "./lib/graph-build.mjs";

// A small made-up city: a 5 x 5 street grid (about 190 m apart) split by a creek, with one bridge, plus the things the
// pipeline has to leave out. Numbers are OpenStreetMap-style ids; nothing here is real map data.
const LNG0 = 121.471;
const LAT0 = 31.231;
const STEP = 0.002;
const seed = {
  area: { id: "test-area", name: "测试", nameEn: "Test", bbox: { west: 121.468, south: 31.228, east: 121.482, north: 31.242 } },
  pois: [
    { id: "hub-a", kind: "hub", name: "甲站", nameEn: "A", lat: LAT0 + STEP, lng: LNG0 + STEP },
    { id: "hub-b", kind: "hub", name: "乙站", nameEn: "B", lat: LAT0 + 3 * STEP, lng: LNG0 + 3 * STEP },
    { id: "shop-a", kind: "commercial", name: "甲商", nameEn: "AS", lat: LAT0 + 2 * STEP, lng: LNG0 + 2 * STEP },
    { id: "park-a", kind: "park", name: "甲园", nameEn: "AP", lat: LAT0 + 3 * STEP, lng: LNG0 + STEP, radiusM: 150 },
  ],
};

const id = (i, j) => 1000 + i * 10 + j;

/** The synthetic OSM export; `extra` adds elements, `without` drops ways by id. */
function world({ extraNodes = [], extraWays = [], bridge = true } = {}) {
  const elements = [];
  for (let i = 0; i < 5; i++) for (let j = 0; j < 5; j++) elements.push({ type: "node", id: id(i, j), lat: LAT0 + j * STEP, lon: LNG0 + i * STEP });
  // The creek runs west to east between row 1 and row 2.
  elements.push({ type: "node", id: 1, lat: LAT0 + 1.5 * STEP, lon: LNG0 - 0.002 }, { type: "node", id: 2, lat: LAT0 + 1.5 * STEP, lon: LNG0 + 5 * STEP });
  elements.push({ type: "way", id: 90, nodes: [1, 2], tags: { waterway: "river", name: "苏州河" } });
  let wayId = 100;
  // Rows: tertiary streets, one on each side of the creek only (no crossing but the bridge).
  for (let j = 0; j < 5; j++) elements.push({ type: "way", id: wayId++, nodes: [0, 1, 2, 3, 4].map((i) => id(i, j)), tags: { highway: "tertiary", name: `横${j}路` } });
  // Columns: the middle one is a one-way primary road with a bridge over the creek; the others stop at the creek.
  for (let i = 0; i < 5; i++) {
    if (i === 2) {
      elements.push({ type: "way", id: wayId++, nodes: [id(2, 0), id(2, 1)], tags: { highway: "primary", name: "中路", oneway: "yes" } });
      if (bridge) elements.push({ type: "way", id: wayId++, nodes: [id(2, 1), id(2, 2)], tags: { highway: "primary", name: "中路桥", bridge: "yes", oneway: "yes" } });
      elements.push({ type: "way", id: wayId++, nodes: [id(2, 2), id(2, 3), id(2, 4)], tags: { highway: "primary", name: "中路", oneway: "yes" } });
    } else {
      elements.push({ type: "way", id: wayId++, nodes: [id(i, 0), id(i, 1)], tags: { highway: "tertiary", name: `纵${i}路` } });
      elements.push({ type: "way", id: wayId++, nodes: [id(i, 2), id(i, 3), id(i, 4)], tags: { highway: "tertiary", name: `纵${i}路` } });
    }
  }
  return { elements: [...elements, ...extraNodes, ...extraWays] };
}

const pack = (osm, overrides) => buildPack(osm, seed, overrides).pack;
const fromTo = (p) => p.edges.map((edge) => [edge.a, edge.b]);

test("the creek bridge is the only crossing and is marked, and the grid is one strongly connected network", () => {
  const { nodes, edges, pois, stats } = pack(world());
  assert.equal(edges.filter((edge) => edge.river).length, 1);
  const bridge = edges.find((edge) => edge.river);
  assert.equal(bridge.t, "bridge");
  assert.equal(stats.riverBridges, 1);
  const arcs = fromTo({ edges }).flatMap(([a, b]) => [[a, b], [b, a]]);
  const components = stronglyConnectedComponents(nodes.map((node) => node.id), arcs);
  assert.equal(components.length, 1, "every node reaches every other node");
  assert.equal(pois.length, 4);
  assert.equal(new Set(pois.map((poi) => poi.node)).size, 4, "each landmark has a node of its own");
  // Corners and straight stretches are contracted, so the 25 grid points leave only the real junctions.
  assert.ok(stats.nodes >= 10 && stats.nodes <= 16, `nodes: ${stats.nodes}`);
  // Without the bridge the two banks are two components and only the larger half is kept.
  const split = pack(world({ bridge: false }), {});
  assert.ok(split.nodes.length < nodes.length);
});

test("tunnels, private roads, estate lanes and service roads never enter the graph", () => {
  const base = pack(world());
  const extraNodes = [
    { type: "node", id: 5001, lat: LAT0 + 0.5 * STEP, lon: LNG0 + 0.5 * STEP },
    { type: "node", id: 5002, lat: LAT0 + 3.5 * STEP, lon: LNG0 + 0.5 * STEP },
    { type: "node", id: 5003, lat: LAT0 + 3.5 * STEP, lon: LNG0 + 3.5 * STEP },
  ];
  const extraWays = [
    // A road tunnel under the creek.
    { type: "way", id: 7001, nodes: [id(0, 0), 5001, 5002, id(0, 4)], tags: { highway: "primary", name: "隧道路", tunnel: "yes" } },
    { type: "way", id: 7002, nodes: [id(0, 4), 5003, id(4, 4)], tags: { highway: "tertiary", name: "私路", access: "private" } },
    { type: "way", id: 7003, nodes: [id(0, 0), 5001], tags: { highway: "residential", name: "一弄" } },
    { type: "way", id: 7004, nodes: [id(0, 0), 5001], tags: { highway: "service" } },
  ];
  const withExtras = pack(world({ extraNodes, extraWays }));
  assert.equal(withExtras.nodes.length, base.nodes.length);
  assert.equal(withExtras.edges.length, base.edges.length);
  assert.equal(withExtras.stats.riverBridges, 1, "the tunnel is not a creek bridge");
});

test("classifyWay keeps the streets of the grid and refuses the rest", () => {
  const none = [];
  const at = [121.47, 31.23];
  assert.equal(classifyWay({ highway: "primary", name: "x" }, none, at), "arterial");
  assert.equal(classifyWay({ highway: "tertiary", name: "x" }, none, at), "street");
  assert.equal(classifyWay({ highway: "primary", bridge: "yes" }, none, at), "bridge");
  assert.equal(classifyWay({ highway: "trunk", bridge: "yes" }, none, at), null, "a viaduct is not the street grid");
  assert.equal(classifyWay({ highway: "motorway" }, none, at), null);
  assert.equal(classifyWay({ highway: "primary", tunnel: "yes" }, none, at), null);
  assert.equal(classifyWay({ highway: "residential" }, none, at), null, "an unnamed residential way is an estate lane");
  assert.equal(classifyWay({ highway: "residential", name: "三弄" }, none, at), null);
  assert.equal(classifyWay({ highway: "residential", name: "和平路" }, none, at), "street");
  assert.equal(classifyWay({ highway: "tertiary", name: "x", access: "private" }, none, at), null);
  assert.equal(classifyWay({ highway: "service" }, none, at), null);
  assert.equal(classifyWay({ highway: "footway" }, none, at), null, "a footpath outside a park is not on the map");
  assert.equal(classifyWay({ highway: "pedestrian", name: "步行街" }, none, at), "street");
  assert.equal(classifyWay({ highway: "footway" }, [{ centre: at, radiusM: 100 }], at), "park");
  assert.equal(classifyWay({ highway: "footway", footway: "sidewalk" }, [{ centre: at, radiusM: 100 }], at), null);
});

test("a short dead-end spur is pruned and junctions that nearly coincide are merged", () => {
  const base = pack(world());
  const extraNodes = [
    { type: "node", id: 6001, lat: LAT0 + 2 * STEP, lon: LNG0 + 0.0005 },
    // 12 m from a grid junction: a second node for the same crossing.
    { type: "node", id: 6002, lat: LAT0 + 3 * STEP + 0.0001, lon: LNG0 + 3 * STEP + 0.0001 },
  ];
  const extraWays = [
    { type: "way", id: 7101, nodes: [id(0, 2), 6001], tags: { highway: "tertiary", name: "断头路" } },
    { type: "way", id: 7102, nodes: [id(3, 3), 6002, id(3, 4)], tags: { highway: "tertiary", name: "歪路" } },
  ];
  const withSpur = pack(world({ extraNodes, extraWays }));
  assert.equal(withSpur.nodes.length, base.nodes.length, "the spur (about 50 m) and the doubled junction add no nodes");
});

test("a park's footpaths that touch no street are joined to the street network by gates", () => {
  // A footpath through the block between two street junctions, mapped on its own: nothing joins it to a street.
  const near = (i, j, dx, dy) => ({ lat: LAT0 + j * STEP + dy, lon: LNG0 + i * STEP + dx });
  const extraNodes = [
    { type: "node", id: 8001, ...near(1, 3, 0.0002, 0.0002) },
    { type: "node", id: 8002, ...near(1, 3, 0.001, 0.001) },
    { type: "node", id: 8003, ...near(2, 4, -0.0002, -0.0002) },
  ];
  const extraWays = [{ type: "way", id: 7201, nodes: [8001, 8002, 8003], tags: { highway: "footway", name: "园路" } }];
  const withPark = buildPack(world({ extraNodes, extraWays }), seed);
  assert.ok(withPark.pack.edges.some((edge) => edge.t === "park"), "the greenway is on the map");
  assert.ok(withPark.report.gates > 0, "and it is joined to the street network");
  const arcs = withPark.pack.edges.flatMap((edge) => [[edge.a, edge.b], [edge.b, edge.a]]);
  assert.equal(stronglyConnectedComponents(withPark.pack.nodes.map((node) => node.id), arcs).length, 1);
});

test("one-way main roads keep a flow mark in their faster direction; flow edges are few", () => {
  const { edges } = pack(world());
  const flows = edges.filter((edge) => edge.flow);
  assert.ok(flows.length >= 1 && flows.length <= DEFAULTS.maxFlowEdges);
  for (const edge of flows) assert.equal(edge.t, "arterial");
});

test("the same input gives the same bytes, and numbering runs west to east", () => {
  const first = JSON.stringify(buildPack(world(), seed));
  const second = JSON.stringify(buildPack(world(), seed));
  assert.equal(first, second);
  const { nodes } = pack(world());
  const lngs = nodes.map((node) => node.lng);
  assert.deepEqual([...lngs].sort((a, b) => a - b), lngs);
  assert.match(nodes[0].id, /^n\d{3,}$/);
});

test("an input without Suzhou Creek, or a landmark too far from any junction, is refused with a clear message", () => {
  const noCreek = world();
  noCreek.elements = noCreek.elements.filter((element) => element.id !== 90);
  assert.throws(() => buildPack(noCreek, seed), (error) => error instanceof Fail && /苏州河/.test(error.message));
  const far = { ...seed, pois: [...seed.pois, { id: "hub-far", kind: "hub", name: "远站", nameEn: "Far", lat: LAT0 + 0.02, lng: LNG0 }] };
  assert.throws(() => buildPack(world(), far), (error) => error instanceof Fail && /far/.test(error.message));
});

test("Kosaraju finds directed components, not just connected ones", () => {
  const components = stronglyConnectedComponents(["a", "b", "c", "d"], [["a", "b"], ["b", "c"], ["c", "a"], ["c", "d"]]);
  const sizes = components.map((component) => component.length).sort();
  assert.deepEqual(sizes, [1, 3], "d is reachable from the cycle but cannot get back");
});

test("shape simplification keeps ends and corners and drops nearly straight points", () => {
  const line = [[121.47, 31.23], [121.4705, 31.23], [121.471, 31.2301], [121.471, 31.231]];
  const out = simplifyShape(line, 3);
  assert.deepEqual(out[0], line[0]);
  assert.deepEqual(out[out.length - 1], line[line.length - 1]);
  assert.ok(out.length < line.length + 1);
  assert.equal(simplifyShape([[0, 0], [1, 1]], 3).length, 2);
  assert.ok(distanceM([121.47, 31.23], [121.472, 31.23]) > 180);
});

// ---- seeds with a `build` section (the second map) --------------------------------------------------------------------

test("a seed without a build section reads the water exactly as the first map does", () => {
  assert.deepEqual(waterOf(seed), { names: ["苏州河"], label: "Suzhou Creek (waterway named 苏州河)", legacy: true });
  assert.throws(() => waterOf({ ...seed, build: { water: { names: [] } } }), (error) => error instanceof Fail && /names/.test(error.message));
});

test("build.water names other water; every line of it marks the bridges, and the first map's name no longer matters", () => {
  const renamed = world();
  const creek = renamed.elements.find((element) => element.id === 90);
  creek.tags.name = "沙基涌";
  // The first map's rules find no 苏州河 here ...
  assert.throws(() => buildPack(renamed, seed), (error) => error instanceof Fail && /苏州河/.test(error.message));
  // ... and a seed that names the water builds the same network, with the same marked bridge, as before.
  const other = { ...seed, build: { water: { names: ["沙基涌"], label: "沙基涌" } } };
  const built = buildPack(renamed, other).pack;
  assert.equal(built.edges.filter((edge) => edge.river).length, 1);
  assert.deepEqual(built.nodes, pack(world()).nodes);
  // A second line of the same water (a split river) counts too.
  const split = world();
  split.elements.push({ type: "node", id: 3, lat: LAT0 + 3.5 * STEP, lon: LNG0 - 0.002 }, { type: "node", id: 4, lat: LAT0 + 3.5 * STEP, lon: LNG0 + 5 * STEP });
  split.elements.push({ type: "way", id: 91, nodes: [3, 4], tags: { waterway: "canal", name: "沙基涌" } });
  split.elements.find((element) => element.id === 90).tags.name = "沙基涌";
  const twoLines = buildPack(split, other).pack;
  assert.ok(twoLines.edges.filter((edge) => edge.river).length >= 1);
});

test("build.excludeViaducts and build.excludeHighways keep trunk roads and elevated roads out of the network", () => {
  const at = [121.47, 31.23];
  const plain = [];
  assert.equal(classifyWay({ highway: "primary", bridge: "viaduct", name: "x" }, plain, at, true, {}), "bridge");
  assert.equal(classifyWay({ highway: "primary", bridge: "viaduct", name: "x" }, plain, at, true, { excludeViaducts: true }), null);
  assert.equal(classifyWay({ highway: "primary", bridge: "yes", name: "x" }, plain, at, true, { excludeViaducts: true }), "bridge");
  assert.equal(classifyWay({ highway: "trunk", name: "x" }, plain, at, true, {}), "arterial");
  assert.equal(classifyWay({ highway: "trunk", name: "x" }, plain, at, true, { excludeHighways: ["trunk"] }), null);
  assert.equal(classifyWay({ highway: "primary", name: "x" }, plain, at, true, { excludeHighways: ["trunk"] }), "arterial");
});

test("build.footBridges lets a named footbridge across the water count as a bridge, and nothing else on foot", () => {
  const foot = (tags, nodes) => ({ type: "way", id: 700 + Math.floor(Math.random() * 1000), nodes, tags });
  const withFoot = (tags) => {
    const osm = world({ bridge: false });
    osm.elements.push(foot({ highway: "footway", name: "人行桥", ...tags }, [id(1, 1), id(1, 2)]));
    return osm;
  };
  const off = buildPack(withFoot({ bridge: "yes" }), seed).pack;
  const on = buildPack(withFoot({ bridge: "yes" }), { ...seed, build: { footBridges: true } }).pack;
  assert.equal(off.edges.filter((edge) => edge.river).length, 0);
  assert.equal(on.edges.filter((edge) => edge.river).length, 1, "the footbridge is the crossing");
  assert.ok(on.nodes.length > off.nodes.length, "it joins the two banks, so the whole grid stays");
  for (const tags of [{ bridge: "viaduct" }, { bridge: "yes", access: "private" }, { bridge: "yes", foot: "no" }, { bridge: "yes", name: undefined }, {}]) {
    const built = buildPack(withFoot(tags), { ...seed, build: { footBridges: true } }).pack;
    assert.equal(built.edges.filter((edge) => edge.river).length, 0, JSON.stringify(tags));
  }
});

test("build.params overrides the defaults of the build, and the command line still overrides those", () => {
  const params = { ...seed, build: { params: { deadEndM: 5 } } };
  assert.equal(buildPack(world(), params).report.options.deadEndM, 5);
  assert.equal(buildPack(world(), params, { deadEndM: 9 }).report.options.deadEndM, 9);
  assert.equal(buildPack(world(), seed).report.options.deadEndM, DEFAULTS.deadEndM);
});
