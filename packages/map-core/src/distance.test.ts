import assert from "node:assert/strict";
import { test } from "node:test";
import { EARTH_RADIUS_KM, haversineKm } from "./distance.ts";

const HKG = { lat: 22.308, lng: 113.9185 };
const SZX = { lat: 22.6393, lng: 113.8107 };
const SIN = { lat: 1.3502, lng: 103.9944 };

test("the same point is zero kilometres away", () => {
  assert.equal(haversineKm(HKG, HKG), 0);
});

test("the distance is symmetric", () => {
  assert.equal(haversineKm(HKG, SIN), haversineKm(SIN, HKG));
});

test("known pairs come out near their great-circle distances", () => {
  // Hong Kong to Shenzhen airports are about 38 km apart; Hong Kong to Singapore about 2 590 km.
  assert.ok(Math.abs(haversineKm(HKG, SZX) - 38) < 2, String(haversineKm(HKG, SZX)));
  assert.ok(Math.abs(haversineKm(HKG, SIN) - 2590) < 30, String(haversineKm(HKG, SIN)));
  // London (Greenwich) to New York City Hall: about 5 570 km.
  assert.ok(Math.abs(haversineKm({ lat: 51.4779, lng: -0.0015 }, { lat: 40.7128, lng: -74.006 }) - 5570) < 25);
});

test("a quarter of the equator, and pole to pole, follow from the radius", () => {
  assert.ok(Math.abs(haversineKm({ lat: 0, lng: 0 }, { lat: 0, lng: 90 }) - (Math.PI / 2) * EARTH_RADIUS_KM) < 1e-6);
  assert.ok(Math.abs(haversineKm({ lat: 90, lng: 0 }, { lat: -90, lng: 0 }) - Math.PI * EARTH_RADIUS_KM) < 1e-6);
});

test("longitudes wrap across the antimeridian", () => {
  const across = haversineKm({ lat: 0, lng: 179.5 }, { lat: 0, lng: -179.5 });
  assert.ok(Math.abs(across - haversineKm({ lat: 0, lng: 0 }, { lat: 0, lng: 1 })) < 1e-6);
  assert.ok(Math.abs(haversineKm({ lat: 10, lng: 190 }, { lat: 10, lng: -170 })) < 1e-9);
});

test("positions that are not positions throw instead of returning a number", () => {
  assert.throws(() => haversineKm({ lat: 91, lng: 0 }, HKG), RangeError);
  assert.throws(() => haversineKm(HKG, { lat: -90.5, lng: 0 }), RangeError);
  assert.throws(() => haversineKm({ lat: Number.NaN, lng: 0 }, HKG), RangeError);
  assert.throws(() => haversineKm(HKG, { lat: 0, lng: Number.POSITIVE_INFINITY }), RangeError);
});
