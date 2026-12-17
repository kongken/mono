import assert from "node:assert/strict";
import { test } from "node:test";
import { getResolution, gridDisk, isValidCell, cellToLatLng } from "h3-js";
import { SHANGHAI_INFO, SHANGHAI_PACK } from "../data/shanghai-core.generated.ts";
import { decodeCity, overallScore, structureIssues } from "./city.ts";
import { DIMENSIONS } from "./types.ts";

const city = decodeCity(SHANGHAI_PACK);
const name = (i: number) => city.districts[city.cells[i].district];
const avg = (xs: number[]) => xs.reduce((a, b) => a + b, 0) / Math.max(1, xs.length);
const cellsOf = (district: string) => city.cells.filter((c) => city.districts[c.district] === district);

test("the Shanghai pack holds 400 to 800 active land cells, all valid H3 resolution 9 indexes", () => {
  assert.equal(SHANGHAI_PACK.resolution, 9);
  assert.ok(city.cells.length >= 400 && city.cells.length <= 800, `${city.cells.length} cells`);
  assert.equal(SHANGHAI_INFO.cells, city.cells.length);
  for (const cell of city.cells) {
    assert.ok(isValidCell(cell.h3), cell.h3);
    assert.equal(getResolution(cell.h3), 9, cell.h3);
  }
  assert.equal(new Set(city.cells.map((c) => c.h3)).size, city.cells.length);
});

test("every cell sits inside the box of central Shanghai, and its stored centre is the cell's own", () => {
  const { south, north, west, east } = SHANGHAI_INFO.bounds;
  assert.deepEqual(SHANGHAI_INFO.bounds, { south: 31.192, north: 31.26, west: 121.43, east: 121.522 });
  for (const cell of city.cells) {
    assert.ok(cell.lat >= south && cell.lat <= north && cell.lng >= west && cell.lng <= east, `${cell.h3} at ${cell.lat},${cell.lng}`);
    const [lat, lng] = cellToLatLng(cell.h3);
    assert.ok(Math.abs(lat - cell.lat) < 1e-4 && Math.abs(lng - cell.lng) < 1e-4, `${cell.h3} centre`);
  }
});

test("no cell is mostly water: the Huangpu is left out of the buildable area", () => {
  for (const cell of city.cells) assert.ok(cell.features.water < 50, `${cell.h3} is ${cell.features.water}% water`);
  assert.ok(city.cells.some((c) => c.features.water > 0), "river-bank cells are kept, with their water share recorded");
});

test("scores are whole numbers from 0 to 100 and the rent is positive, and the structure checks out", () => {
  for (const cell of city.cells) {
    for (const dim of DIMENSIONS) assert.ok(Number.isInteger(cell.scores[dim]) && cell.scores[dim] >= 0 && cell.scores[dim] <= 100, `${cell.h3} ${dim}`);
    assert.ok(cell.rent >= 120);
  }
  assert.deepEqual(structureIssues(city), []);
});

test("the k=1 neighbour lists are the real H3 ring-1 neighbours that are active, and are symmetric", () => {
  city.cells.forEach((cell, i) => {
    const expected = gridDisk(cell.h3, 1)
      .filter((h) => h !== cell.h3 && city.indexOf.has(h))
      .map((h) => city.indexOf.get(h)!)
      .sort((a, b) => a - b);
    assert.deepEqual([...cell.neighbors].sort((a, b) => a - b), expected, cell.h3);
    for (const n of cell.neighbors) assert.ok(city.cells[n].neighbors.includes(i), `${cell.h3} <-> ${city.cells[n].h3}`);
  });
  const interior = city.cells.filter((c) => c.neighbors.length === 6).length;
  assert.ok(interior > city.cells.length * 0.6, "most cells have a full trade area of seven");
});

test("every dimension varies across the city, so the five scores can tell cells apart", () => {
  for (const dim of DIMENSIONS) {
    const values = city.cells.map((c) => c.scores[dim]);
    assert.ok(Math.max(...values) >= 80, `${dim} has a hot spot`);
    assert.ok(Math.min(...values) <= 10, `${dim} has a cold spot`);
    assert.ok(new Set(values).size > 30, `${dim} is not a handful of values`);
  }
});

test("real geography shows through: Lujiazui is office and rent, People's Square and Jing'an Temple are transport and commerce, the Bund and Yu Garden are tourism, homes are cheap", () => {
  const mean = (dim: (typeof DIMENSIONS)[number]) => avg(city.cells.map((c) => c.scores[dim]));
  const rent = avg(city.cells.map((c) => c.rent));
  const lujiazui = cellsOf("陆家嘴");
  assert.ok(lujiazui.length > 0);
  assert.ok(avg(lujiazui.map((c) => c.scores.office)) > mean("office"), "Lujiazui is above average in office");
  assert.ok(avg(lujiazui.map((c) => c.rent)) > rent, "and in rent");
  for (const place of ["人民广场", "静安寺"]) {
    const cells = cellsOf(place);
    assert.ok(cells.length > 0, place);
    assert.ok(avg(cells.map((c) => c.scores.traffic)) > mean("traffic"), `${place} traffic`);
    assert.ok(avg(cells.map((c) => c.scores.commercial)) > mean("commercial"), `${place} commercial`);
  }
  for (const place of ["外滩", "豫园"]) {
    const cells = cellsOf(place);
    assert.ok(cells.length > 0, place);
    assert.ok(avg(cells.map((c) => c.scores.tourism)) > mean("tourism"), `${place} tourism`);
  }
  // Cheap, residential cells exist: population above the median with a rent below the median.
  const sortedRent = city.cells.map((c) => c.rent).sort((a, b) => a - b);
  const medianRent = sortedRent[Math.floor(sortedRent.length / 2)];
  const homes = city.cells.filter((c) => c.scores.population >= 60 && c.rent <= medianRent);
  assert.ok(homes.length >= 15, `${homes.length} cheap residential cells`);
  const best = Math.max(...city.cells.map((c) => c.rent));
  assert.ok(best > 3 * Math.min(...city.cells.map((c) => c.rent)), "the dearest cell costs several times the cheapest");
});

test("the named areas of the brief are all on the map", () => {
  for (const place of ["陆家嘴", "外滩", "人民广场", "南京东路", "静安寺", "新天地", "豫园", "徐家汇", "北外滩", "苏河湾"]) {
    assert.ok(city.districts.includes(place), `${place} is a district of the pack`);
    assert.ok(cellsOf(place).length > 0, `${place} has cells`);
  }
  assert.ok(city.cells.every((_, i) => name(i).length > 0));
});

test("the 'overall' score ranks the busy core above the residential fringe", () => {
  const core = avg(cellsOf("人民广场").map(overallScore));
  const all = avg(city.cells.map(overallScore));
  assert.ok(core > all);
});

test("the pack is small: under 300 KB of source", async () => {
  const { statSync } = await import("node:fs");
  const size = statSync(new URL("../data/shanghai-core.generated.ts", import.meta.url)).size;
  assert.ok(size < 300 * 1024, `${size} bytes`);
});

test("the pack states where its data came from", () => {
  assert.equal(SHANGHAI_INFO.osm.licence, "ODbL 1.0");
  assert.match(SHANGHAI_INFO.osm.dataAsOf ?? "", /^\d{4}-\d{2}-\d{2}T/);
  assert.ok(Object.keys(SHANGHAI_INFO.osm.files).length === 8);
});
