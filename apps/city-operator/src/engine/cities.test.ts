import assert from "node:assert/strict";
import { statSync } from "node:fs";
import { test } from "node:test";
import { cellToLatLng, getResolution, gridDisk, isValidCell, latLngToCell } from "h3-js";
import { CITIES, DEFAULT_CITY_ID, cityEntry, loadCity } from "../data/cities.ts";
import { HANGZHOU_INFO } from "../data/hangzhou-hubin-wulin.generated.ts";
import { topSiteReturn } from "../lib/calibration.ts";
import { overallScore, structureIssues } from "./city.ts";
import { EVENTS, describeEvent, eventAffects, eventMultiplier } from "./events.ts";
import { DIMENSIONS, SHOP_TYPES } from "./types.ts";

/** What every playable city has to be, whichever it is: the same checks for each entry of the registry. */

test("the registry names each city once, by a stable id that is also the id inside its pack", () => {
  assert.deepEqual(
    CITIES.map((c) => c.id),
    ["shanghai-core", "hangzhou-hubin-wulin"],
  );
  assert.equal(new Set(CITIES.map((c) => c.id)).size, CITIES.length);
  for (const entry of CITIES) {
    assert.equal(entry.pack.id, entry.id);
    assert.equal(loadCity(entry).id, entry.id);
    assert.ok(entry.short.length > 0 && entry.blurb.length > 0);
  }
  assert.equal(cityEntry(DEFAULT_CITY_ID)?.id, "shanghai-core", "Shanghai stays the default: the saves that exist are Shanghai's");
  assert.equal(cityEntry("nowhere"), null);
  assert.equal(cityEntry(null), null);
});

for (const entry of CITIES) {
  const city = loadCity(entry);
  const label = entry.id;

  test(`${label}: valid H3 resolution 9 land cells inside the box, centres true, no cell mostly water`, () => {
    assert.equal(entry.pack.resolution, 9);
    assert.ok(city.cells.length >= 300 && city.cells.length <= 800, `${city.cells.length} cells`);
    assert.equal(entry.info.cells, city.cells.length);
    assert.equal(new Set(city.cells.map((c) => c.h3)).size, city.cells.length);
    const { south, north, west, east } = entry.info.bounds;
    for (const cell of city.cells) {
      assert.ok(isValidCell(cell.h3) && getResolution(cell.h3) === 9, cell.h3);
      assert.ok(cell.lat >= south && cell.lat <= north && cell.lng >= west && cell.lng <= east, `${cell.h3} inside the box`);
      const [lat, lng] = cellToLatLng(cell.h3);
      assert.ok(Math.abs(lat - cell.lat) < 1e-4 && Math.abs(lng - cell.lng) < 1e-4, `${cell.h3} centre`);
      assert.ok(cell.features.water < 50, `${cell.h3} is ${cell.features.water}% water`);
    }
  });

  test(`${label}: sound structure, k=1 neighbours are the real active ring-1 cells and symmetric, scores whole 0..100, rent positive`, () => {
    assert.deepEqual(structureIssues(city), []);
    city.cells.forEach((cell, i) => {
      const expected = gridDisk(cell.h3, 1)
        .filter((h) => h !== cell.h3 && city.indexOf.has(h))
        .map((h) => city.indexOf.get(h)!)
        .sort((a, b) => a - b);
      assert.deepEqual([...cell.neighbors].sort((a, b) => a - b), expected, cell.h3);
      for (const n of cell.neighbors) assert.ok(city.cells[n].neighbors.includes(i));
      for (const dim of DIMENSIONS) assert.ok(Number.isInteger(cell.scores[dim]) && cell.scores[dim] >= 0 && cell.scores[dim] <= 100, `${cell.h3} ${dim}`);
      assert.ok(cell.rent >= 120);
    });
    assert.ok(city.cells.filter((c) => c.neighbors.length === 6).length > city.cells.length * 0.5, "most cells have a full trade area of seven");
  });

  test(`${label}: every dimension varies across the city, and the dearest cell costs several times the cheapest`, () => {
    for (const dim of DIMENSIONS) {
      const values = city.cells.map((c) => c.scores[dim]);
      assert.ok(Math.max(...values) >= 80, `${dim} has a hot spot`);
      assert.ok(Math.min(...values) <= 10, `${dim} has a cold spot`);
      assert.ok(new Set(values).size > 30, `${dim} is not a handful of values`);
    }
    const rents = city.cells.map((c) => c.rent);
    assert.ok(Math.max(...rents) > 3 * Math.min(...rents));
  });

  test(`${label}: the pack states where its data came from and is small`, () => {
    assert.equal(entry.info.osm.licence, "ODbL 1.0");
    assert.match(entry.info.osm.dataAsOf ?? "", /^\d{4}-\d{2}-\d{2}T/);
    const generated = new URL(`../data/${entry.id}.generated.ts`, import.meta.url);
    assert.ok(statSync(generated).size < 300 * 1024);
  });

  test(`${label}: the places its events happen in are districts of the city, with cells, and the events read in full`, () => {
    for (const area of Object.values(city.areas)) {
      assert.ok(area.label.length > 0 && area.districts.length > 0);
      for (const d of area.districts) {
        const index = city.districts.indexOf(d);
        assert.ok(index >= 0, `${d} is a district of ${label}`);
        assert.ok(city.cells.some((c) => c.district === index), `${d} has cells`);
      }
    }
    for (const event of EVENTS) {
      const said = describeEvent(event, city);
      assert.ok(said.name.length > 0 && said.text.length > 0);
      assert.ok(!/undefined|\[object/.test(said.name + said.text), `${event.id}: ${said.name} / ${said.text}`);
      const affects = eventAffects(event, city);
      assert.ok(affects.where.length > 0 && affects.types.length > 0);
    }
  });

  test(`${label}: a place-bound event lifts its own places and no others`, () => {
    const expo = EVENTS.find((e) => e.id === "expo")!;
    const inside = city.cells.findIndex((c) => city.areas.expo.districts.includes(city.districts[c.district]));
    const outside = city.cells.findIndex((c) => !city.areas.expo.districts.includes(city.districts[c.district]));
    assert.ok(inside >= 0 && outside >= 0);
    assert.equal(eventMultiplier(expo, city, "hotel", inside), 1.6);
    assert.equal(eventMultiplier(expo, city, "hotel", outside), 1);
  });

  test(`${label}: the overall score ranks the busiest cells above the average one`, () => {
    const all = city.cells.reduce((sum, c) => sum + overallScore(c), 0) / city.cells.length;
    assert.ok(Math.max(...city.cells.map(overallScore)) > all + 30);
  });
}

test("Shanghai is the reference of the calibration: its demand multiplier is 1, so its numbers are the ones the spec has always had", () => {
  assert.equal(cityEntry("shanghai-core")!.demand, 1);
  assert.equal(loadCity(cityEntry("shanghai-core")!).demand, 1);
});

test("calibration: Hangzhou's best sites return what Shanghai's do (within 2%), and without the multiplier they would not", () => {
  const reference = topSiteReturn(loadCity(cityEntry("shanghai-core")!));
  const hangzhou = cityEntry("hangzhou-hubin-wulin")!;
  const tuned = topSiteReturn(loadCity(hangzhou));
  assert.ok(Math.abs(tuned / reference - 1) < 0.02, `${(tuned * 100).toFixed(2)}% vs ${(reference * 100).toFixed(2)}%`);
  assert.ok(hangzhou.demand > 1 && hangzhou.demand < 1.5, "a calibration, not a different game");
  const raw = topSiteReturn({ ...loadCity(hangzhou), demand: 1 });
  assert.ok(raw < reference * 0.9, "the uncalibrated city is clearly the harder one");
});

/* ---------- Hangzhou Hubin-Wulin: what the map must show ---------- */

const hz = loadCity(cityEntry("hangzhou-hubin-wulin")!);
const avg = (xs: number[]) => xs.reduce((a, b) => a + b, 0) / Math.max(1, xs.length);
const cellsOf = (district: string) => hz.cells.filter((c) => hz.districts[c.district] === district);
const mean = (dim: (typeof DIMENSIONS)[number]) => avg(hz.cells.map((c) => c.scores[dim]));

test("Hangzhou: the box is the east shore of West Lake and Wulin Square, and its bounds are those of the generated pack", () => {
  assert.deepEqual(HANGZHOU_INFO.bounds, { south: 30.235, north: 30.295, west: 120.135, east: 120.2 });
  assert.equal(hz.name, "杭州湖滨—武林广场");
});

test("Hangzhou: the open water of West Lake is not buildable, its shore is", () => {
  // Three points on the lake itself (south bay, middle, north bay) are no cells; Broken Bridge on the north-east shore is.
  for (const [lat, lng, where] of [[30.2455, 120.14, "south"], [30.255, 120.145, "middle"], [30.262, 120.14, "north"]] as const) {
    assert.ok(!hz.indexOf.has(latLngToCell(lat, lng, 9)), `${where} of the lake is water`);
  }
  assert.ok(hz.indexOf.has(latLngToCell(30.2615, 120.1474, 9)), "the Broken Bridge shore is land");
  assert.ok(hz.cells.some((c) => c.features.water > 0), "shore cells keep their water share");
  assert.ok(hz.cells.length < 510 - 30, "a good part of the box is lake and is left out");
});

test("Hangzhou: real geography shows through — Hubin is tourism and rent, Wulin Square is transport and commerce, the old street and Beishan Road are tourism", () => {
  const rent = avg(hz.cells.map((c) => c.rent));
  const hubin = cellsOf("湖滨");
  assert.ok(hubin.length > 0);
  assert.ok(avg(hubin.map((c) => c.scores.tourism)) > mean("tourism"), "Hubin tourism");
  assert.ok(avg(hubin.map((c) => c.scores.commercial)) > mean("commercial"), "Hubin commerce");
  assert.ok(avg(hubin.map((c) => c.rent)) > rent, "Hubin rent");
  const wulin = cellsOf("武林广场");
  assert.ok(wulin.length > 0);
  assert.ok(avg(wulin.map((c) => c.scores.traffic)) > mean("traffic"), "Wulin Square traffic");
  assert.ok(avg(wulin.map((c) => c.scores.commercial)) > mean("commercial"), "Wulin Square commerce");
  for (const place of ["河坊街", "北山路"]) {
    assert.ok(cellsOf(place).length > 0, place);
    assert.ok(avg(cellsOf(place).map((c) => c.scores.tourism)) > mean("tourism"), `${place} tourism`);
  }
  // The subway station of Wulin Square is in a cell that counts it.
  const station = hz.indexOf.get(latLngToCell(30.2748, 120.1597, 9));
  assert.ok(station !== undefined && hz.cells[station].features.subway >= 1);
  // Cheap residential cells exist, as in any city.
  const sorted = hz.cells.map((c) => c.rent).sort((a, b) => a - b);
  const median = sorted[Math.floor(sorted.length / 2)];
  assert.ok(hz.cells.filter((c) => c.scores.population >= 60 && c.rent <= median).length >= 15);
});

test("Hangzhou: the named areas of the brief are on the map", () => {
  for (const place of ["湖滨", "武林广场", "西湖文化广场", "武林门", "凤起路", "北山路", "吴山广场", "河坊街", "城站"]) {
    assert.ok(hz.districts.includes(place), `${place} is a district of the pack`);
    assert.ok(cellsOf(place).length > 0, `${place} has cells`);
  }
});

test("Hangzhou: the data it was built from is on record: eight raw exports, each with its size and SHA-256", () => {
  const files = Object.entries(HANGZHOU_INFO.osm.files);
  assert.equal(files.length, 8);
  for (const [name, file] of files) {
    assert.ok(file.elements > 0, name);
    assert.match(file.sha256, /^[0-9a-f]{64}$/, name);
  }
  assert.equal(HANGZHOU_INFO.kontur, null);
});

test("every shop type has a profitable site in Hangzhou, and the best ones are not all the same cell", () => {
  for (const type of SHOP_TYPES) {
    const best = [...hz.cells.keys()].sort((a, b) => hz.appeal[type][b] - hz.appeal[type][a]).slice(0, 10);
    assert.ok(new Set(best.map((i) => hz.districts[hz.cells[i].district])).size >= 2, `${type} has good cells in more than one district`);
  }
});

test("Shanghai's events read exactly as they always did, and Hangzhou's name Hangzhou's places", () => {
  const sh = loadCity(cityEntry("shanghai-core")!);
  const say = (id: string, city: typeof sh) => describeEvent(EVENTS.find((e) => e.id === id)!, city);
  assert.deepEqual(say("expo", sh), { name: "外滩 / 陆家嘴会展", text: "外滩、陆家嘴、北外滩举办会展：酒店、餐厅、咖啡客流大增。" });
  assert.equal(say("summit", sh).text, "陆家嘴、外滩、人民广场举办商务峰会：酒店、咖啡、餐厅客流上升。");
  assert.equal(say("tourist-peak", sh).text, "外滩与豫园游客高峰：酒店、餐厅客流上升。");
  assert.equal(say("rain", sh).name, "暴雨通勤日");
  assert.equal(eventAffects(EVENTS.find((e) => e.id === "expo")!, sh).where, "外滩、陆家嘴、北外滩");
  assert.deepEqual(say("expo", hz), { name: "武林广场 / 西湖文化广场会展", text: "武林广场、西湖文化广场举办会展：酒店、餐厅、咖啡客流大增。" });
  assert.equal(say("tourist-peak", hz).text, "湖滨与河坊街游客高峰：酒店、餐厅客流上升。");
  assert.ok(!/外滩|陆家嘴|豫园/.test(EVENTS.map((e) => JSON.stringify(describeEvent(e, hz))).join("")), "no Shanghai place in a Hangzhou game");
});
