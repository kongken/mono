import assert from "node:assert/strict";
import { test } from "node:test";
import { boundsOf, FOOTPRINT_MAX_ZOOM, groupCities, markerSize, planFootprint, type FootprintCity } from "./footprint.ts";

const catalog = [
  { slug: "beijing", latitudeDeg: 39.9, longitudeDeg: 116.4 },
  { slug: "shanghai", latitudeDeg: 31.2, longitudeDeg: 121.5 },
  { slug: "guangzhou", latitudeDeg: 23.1, longitudeDeg: 113.3 },
  { slug: "nowhere" },
];
const city = (citySlug: string, cityName: string, ...km: number[]) => ({ citySlug, cityName, lines: km.map((lengthKm) => ({ lengthKm })) });

test("ridden cities are placed by the catalogue, most lines first, and the rest are the other cities", () => {
  const plan = planFootprint([city("beijing", "北京", 30), city("shanghai", "上海", 36.5, 64)], catalog);
  assert.deepEqual(plan.ridden, [
    { slug: "shanghai", name: "上海", position: { latitude: 31.2, longitude: 121.5 }, lines: 2, lengthKm: 100.5 },
    { slug: "beijing", name: "北京", position: { latitude: 39.9, longitude: 116.4 }, lines: 1, lengthKm: 30 },
  ]);
  // A catalogue city without a position is nowhere on the map, ridden or not.
  assert.deepEqual(plan.others.map((c) => c.slug), ["guangzhou"]);
  assert.deepEqual(plan.unplaced, []);
  assert.deepEqual(boundsOf(plan.ridden), [[116.4, 31.2], [121.5, 39.9]]);
});

test("a ridden city the map cannot place is named, not dropped", () => {
  const plan = planFootprint([city("nowhere", "无坐标", 10), city("gone", "已下线", 5), city("beijing", "北京", 30)], catalog);
  assert.deepEqual(plan.unplaced, ["无坐标", "已下线"]);
  assert.deepEqual(plan.ridden.map((c) => c.slug), ["beijing"]);
  assert.deepEqual(boundsOf(plan.ridden), [[116.4, 39.9], [116.4, 39.9]]);
});

test("without a city to draw there is nothing to fit", () => {
  assert.equal(boundsOf(planFootprint([city("nowhere", "无坐标", 10)], catalog).ridden), null);
  const empty = planFootprint([city("beijing", "北京")], catalog);
  assert.deepEqual([empty.ridden, empty.unplaced], [[], []]);
  // Not ridden after all, so it is one of the others.
  assert.ok(empty.others.some((c) => c.slug === "beijing"));
});

test("a marker is large enough to hit and stops growing", () => {
  assert.ok(markerSize(1) >= 24);
  assert.ok(markerSize(5) > markerSize(1));
  assert.equal(markerSize(40), markerSize(400));
  assert.ok(markerSize(1, true) > markerSize(1));
});

const at = (slug: string, latitude: number, longitude: number, lines: number): FootprintCity => ({ slug, name: slug, position: { latitude, longitude }, lines, lengthKm: 0 });
// Most lines first, as planFootprint gives them.
const dense = [at("shanghai", 31.23, 121.47, 14), at("beijing", 39.9, 116.4, 9), at("guangzhou", 23.13, 113.26, 8), at("hangzhou", 30.27, 120.15, 7), at("shenzhen", 22.54, 114.06, 6), at("suzhou", 31.3, 120.58, 5), at("foshan", 23.02, 113.12, 1), at("jiaxing", 30.75, 120.75, 1), at("haining", 30.53, 120.69, 1)];
const names = (zoom: number) => groupCities(dense, zoom).map((g) => g.cities.map((c) => c.slug));

test("cities that would lie over each other are one group, at the one with most lines", () => {
  const groups = names(3);
  assert.deepEqual(groups.map((g) => g[0]), ["shanghai", "beijing", "guangzhou"]);
  assert.deepEqual([...groups[0]!].sort(), ["haining", "hangzhou", "jiaxing", "shanghai", "suzhou"]);
  assert.equal(groupCities(dense, 3)[0]!.lines, 28);
});

test("no city is lost or counted twice, no two markers overlap, and the closest zoom separates every city", () => {
  const world = (zoom: number) => 512 * 2 ** zoom;
  const y = (lat: number) => (1 - Math.asinh(Math.tan((lat * Math.PI) / 180)) / Math.PI) / 2;
  for (const coarse of [false, true]) {
    for (let zoom = 2; zoom <= FOOTPRINT_MAX_ZOOM; zoom += 0.5) {
      const groups = groupCities(dense, zoom, coarse);
      assert.deepEqual(groups.flatMap((g) => g.cities.map((c) => c.slug)).sort(), dense.map((c) => c.slug).sort());
      assert.equal(groups.reduce((n, g) => n + g.lines, 0), 52);
      groups.forEach((a, i) => groups.slice(i + 1).forEach((b) => {
        const [p, q] = [a.cities[0].position, b.cities[0].position];
        const distance = Math.hypot(((p.longitude - q.longitude) / 360) * world(zoom), (y(p.latitude) - y(q.latitude)) * world(zoom));
        assert.ok(distance >= (markerSize(a.lines, coarse) + markerSize(b.lines, coarse)) / 2 - 1e-6, `${a.cities[0].slug} and ${b.cities[0].slug} at ${zoom}`);
      }));
    }
    assert.ok(groupCities(dense, FOOTPRINT_MAX_ZOOM, coarse).every((g) => g.cities.length === 1));
  }
});
