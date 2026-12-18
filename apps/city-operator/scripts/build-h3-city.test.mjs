import assert from "node:assert/strict";
import { test } from "node:test";
import { getResolution, isValidCell, latLngToCell } from "h3-js";
import { spawnSync } from "node:child_process";
import { mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { ANCHORS, BOUNDS, CITIES, DEFAULT_CITY, QUERIES, RESOLUTION, assembleRings, baseRent, buildCity, elementRings, nearestAnchor, normalise, polygonIndex, renderModule, samplePoints } from "./build-h3-city.mjs";

const empty = () => ({ elements: [], meta: {} });
const node = (lat, lng, tags) => ({ type: "node", id: Math.round(lat * 1e6 + lng * 1e3), lat, lon: lng, tags });
const pt = (lat, lon) => ({ lat, lon });

test("way segments are joined into closed rings, in either direction, and open ones are dropped", () => {
  const rings = assembleRings([
    [pt(0, 0), pt(0, 1), pt(1, 1)],
    [pt(0, 0), pt(1, 0), pt(1, 1)], // shares both ends with the first, reversed
  ]);
  assert.equal(rings.length, 1);
  assert.equal(rings[0].length, 5);
  assert.deepEqual(rings[0][0], rings[0][rings[0].length - 1]);
  assert.equal(assembleRings([[pt(0, 0), pt(0, 1), pt(1, 1)]]).length, 0, "an unclosed outline is not a polygon");
  const closed = assembleRings([[pt(0, 0), pt(0, 1), pt(1, 1), pt(0, 0)]]);
  assert.equal(closed.length, 1);
});

test("a multipolygon relation with an inner ring leaves a hole (even-odd)", () => {
  const outer = [pt(0, 0), pt(0, 10), pt(10, 10), pt(10, 0), pt(0, 0)];
  const inner = [pt(4, 4), pt(4, 6), pt(6, 6), pt(6, 4), pt(4, 4)];
  const rings = elementRings({ type: "relation", members: [{ type: "way", role: "outer", geometry: outer }, { type: "way", role: "inner", geometry: inner }] });
  assert.equal(rings.length, 2);
  const index = polygonIndex([rings]);
  assert.equal(index.contains(2, 2), true);
  assert.equal(index.contains(5, 5), false);
  assert.equal(index.contains(20, 20), false);
});

test("scores are 0..100, grow with the raw value, and saturate at the busiest cells", () => {
  const raw = [0, 1, 2, 5, 10, 20, 40, 80, 160, 1000];
  const scores = normalise(raw);
  assert.equal(scores[0], 0);
  assert.equal(scores[scores.length - 1], 100);
  for (let i = 1; i < scores.length; i++) assert.ok(scores[i] >= scores[i - 1]);
  assert.ok(scores.every((s) => Number.isInteger(s) && s >= 0 && s <= 100));
  assert.deepEqual(normalise([0, 0, 0]), [0, 0, 0]);
});

test("rent follows the scores: a busy centre costs several times a quiet street", () => {
  const quiet = baseRent({ population: 40, traffic: 10, commercial: 5, office: 0, tourism: 0 });
  const centre = baseRent({ population: 80, traffic: 100, commercial: 100, office: 100, tourism: 90 });
  assert.ok(quiet >= 120 && centre > 3 * quiet);
  assert.equal(quiet % 10, 0);
});

test("a cell is labelled with the nearest named area", () => {
  const lujiazui = ANCHORS.findIndex(([name]) => name === "陆家嘴");
  assert.equal(nearestAnchor(31.2397, 121.4998), lujiazui);
  assert.equal(ANCHORS[nearestAnchor(31.2236, 121.4458)][0], "静安寺");
  assert.equal(ANCHORS[nearestAnchor(31.2317, 121.4737)][0], "人民广场");
});

test("sample points of a cell are inside its neighbourhood", () => {
  const cell = latLngToCell(31.23, 121.47, RESOLUTION);
  const points = samplePoints(cell);
  assert.equal(points.length, 13);
  for (const [lat, lng] of points) assert.ok(Math.abs(lat - 31.23) < 0.01 && Math.abs(lng - 121.47) < 0.01);
});

test("every raw file the script reads has a query that makes it", () => {
  assert.deepEqual(Object.keys(QUERIES).sort(), ["food", "landuse", "office", "residential", "retail", "tourism", "transit", "water"]);
  for (const [name, q] of Object.entries(QUERIES)) assert.ok(q.body.includes("{b}") && q.body.includes("out "), name);
});

test("aggregation of a small made-up export: features land in their cells, water cells are dropped, neighbours are symmetric", () => {
  const eastWater = { type: "way", id: 1, geometry: [pt(31.15, 121.5), pt(31.3, 121.5), pt(31.3, 121.6), pt(31.15, 121.6), pt(31.15, 121.5)], tags: { natural: "water" } };
  const hub = [31.2317, 121.4737];
  const raw = {
    transit: { elements: [node(...hub, { railway: "station", station: "subway", name: "人民广场" }), node(31.2318, 121.4738, { railway: "station", station: "subway", name: "人民广场" }), node(31.2, 121.44, { highway: "bus_stop" })] },
    office: { elements: [node(31.2317, 121.4736, { office: "company" }), node(31.2316, 121.4735, { building: "office" })] },
    retail: { elements: [node(31.2315, 121.4734, { shop: "convenience" }), node(31.23, 121.512, { shop: "mall" })] },
    food: { elements: [node(31.2314, 121.4733, { amenity: "cafe" })] },
    tourism: { elements: [node(31.24, 121.49, { tourism: "attraction" }), node(31.241, 121.491, { tourism: "hotel" }), node(31.23, 121.48, { leisure: "park" })] },
    residential: { elements: [node(31.21, 121.45, { building: "apartments" })] },
    landuse: empty(),
    water: { elements: [eastWater] },
  };
  const city = buildCity({ raw });
  assert.ok(city.rows.length >= 4, `got ${city.rows.length} cells`);
  assert.ok(city.rows.length < city.cellsInBounds);
  const byH3 = new Map(city.rows.map((r, i) => [r[0], i]));
  for (const row of city.rows) {
    assert.ok(isValidCell(row[0]) && getResolution(row[0]) === 9);
    assert.ok(row[2] >= BOUNDS.south && row[2] <= BOUNDS.north && row[3] >= BOUNDS.west && row[3] <= BOUNDS.east);
    assert.ok(row[19] < 50, "cells that are mostly water are not active");
    for (const n of row[20]) assert.ok(city.rows[n][20].includes(byH3.get(row[0])), "neighbours are symmetric");
  }
  const hubRow = city.rows[byH3.get(latLngToCell(...hub, 9))];
  assert.equal(hubRow[10], 1, "two mappings of one station count once");
  assert.equal(hubRow[12], 2, "office buildings and office tags");
  assert.ok(hubRow[6] > 0 && hubRow[8] > 0, "traffic and office scores are positive where they are mapped");
  const wetEast = city.rows.filter((r) => r[3] > 121.5);
  assert.equal(wetEast.length, 0, "the water strip leaves no active cells");
  assert.match(renderModule(city, { cells: city.rows.length }), /export const SHANGHAI_PACK: CityPack/);
});

test("the cities the script knows: Shanghai by default, Hangzhou beside it, each with a box, named anchors inside it and its own module", () => {
  assert.equal(DEFAULT_CITY, "shanghai-core");
  assert.deepEqual(Object.keys(CITIES), ["shanghai-core", "hangzhou-hubin-wulin"]);
  for (const [id, city] of Object.entries(CITIES)) {
    assert.equal(city.id, id);
    assert.ok(city.bounds.south < city.bounds.north && city.bounds.west < city.bounds.east);
    assert.equal(new Set(city.anchors.map((a) => a[0])).size, city.anchors.length, `${id}: anchor names are distinct`);
    for (const [name, lat, lng] of city.anchors) assert.ok(lat >= city.bounds.south && lat <= city.bounds.north && lng >= city.bounds.west && lng <= city.bounds.east, `${id}: ${name} is in the box`);
  }
  assert.equal(CITIES["hangzhou-hubin-wulin"].exportName, "HANGZHOU");
  assert.equal(ANCHORS, CITIES["shanghai-core"].anchors, "the Shanghai exports are the Shanghai city");
  assert.equal(BOUNDS, CITIES["shanghai-core"].bounds);
});

test("a cell of Hangzhou is labelled with Hangzhou's nearest anchor, and the module is named for the city", () => {
  const hz = CITIES["hangzhou-hubin-wulin"];
  const wulin = hz.anchors.findIndex(([name]) => name === "武林广场");
  assert.equal(nearestAnchor(30.2748, 120.1597, hz.anchors), wulin);
  assert.equal(hz.anchors[nearestAnchor(30.2425, 120.1648, hz.anchors)][0], "河坊街");
  const city = { districts: [], rows: [] };
  const text = renderModule(city, { cells: 0 }, hz);
  assert.match(text, /export const HANGZHOU_INFO = /);
  assert.match(text, /export const HANGZHOU_PACK: CityPack = \{\n {2}id: "hangzhou-hubin-wulin",\n {2}name: "杭州湖滨—武林广场",/);
});

test("the Hangzhou raw snapshot in the repository aggregates, byte for byte, to the Hangzhou pack in the repository", () => {
  const here = path.dirname(fileURLToPath(import.meta.url));
  const app = path.resolve(here, "..");
  const dir = mkdtempSync(path.join(tmpdir(), "city-operator-snapshot-"));
  try {
    const unpack = spawnSync("tar", ["xzf", path.join(app, "data/snapshots/hangzhou-hubin-wulin-osm-2026-12-17.tar.gz"), "-C", dir]);
    assert.equal(unpack.status, 0, String(unpack.stderr));
    const run = spawnSync(process.execPath, [path.join(here, "build-h3-city.mjs"), "--city", "hangzhou-hubin-wulin", "--raw", path.join(dir, "hangzhou-hubin-wulin"), "--check"], { encoding: "utf8" });
    assert.equal(run.status, 0, run.stdout + run.stderr);
    assert.match(run.stdout, /reproduced byte for byte/);
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});
