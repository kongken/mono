import assert from "node:assert/strict";
import test from "node:test";
import { distanceMeters, EARTH_RADIUS_M, formatDistance, measurePath, pathCoordinates } from "./measure.ts";

const DEGREE_M = (EARTH_RADIUS_M * Math.PI) / 180;
const near = (actual: number, expected: number, tolerance: number, label = "") =>
  assert.ok(Math.abs(actual - expected) <= tolerance, `${label} ${actual} is not within ${tolerance} of ${expected}`);

test("the distance between a point and itself is zero, and the order of the points does not matter", () => {
  const a = { lat: 39.9042, lng: 116.4074 };
  const b = { lat: -33.8688, lng: 151.2093 };
  assert.equal(distanceMeters(a, a), 0);
  assert.equal(distanceMeters(a, b), distanceMeters(b, a));
});

test("a degree of latitude or of longitude on the equator is 111.195 km, a quarter of the equator is 10 007.557 km", () => {
  near(distanceMeters({ lat: 0, lng: 0 }, { lat: 1, lng: 0 }), 111195.08, 0.01, "latitude");
  near(distanceMeters({ lat: 0, lng: 0 }, { lat: 0, lng: 1 }), 111195.08, 0.01, "longitude");
  near(distanceMeters({ lat: 0, lng: 0 }, { lat: 0, lng: 90 }), 10007557.22, 0.01, "quarter");
  near(distanceMeters({ lat: 0, lng: 0 }, { lat: 0, lng: 180 }), 20015114.44, 0.01, "half");
});

test("known city pairs come out within the error of a spherical Earth", () => {
  // Great-circle distances from the ellipsoidal (Vincenty) results: the sphere is within 0.5 %.
  const london = { lat: 51.5074, lng: -0.1278 };
  const paris = { lat: 48.8566, lng: 2.3522 };
  near(distanceMeters(london, paris), 343_560, 1000, "London-Paris");
  const hkg = { lat: 22.308, lng: 113.9185 };
  const sin = { lat: 1.3644, lng: 103.9915 };
  near(distanceMeters(hkg, sin), 2_590_000, 30_000, "HKG-SIN");
  const sydney = { lat: -33.8688, lng: 151.2093 };
  const auckland = { lat: -36.8509, lng: 174.7645 };
  near(distanceMeters(sydney, auckland), 2_156_000, 10_000, "Sydney-Auckland");
});

test("across the date line the short way is measured", () => {
  near(distanceMeters({ lat: 0, lng: 179.5 }, { lat: 0, lng: -179.5 }), DEGREE_M, 0.01, "equator");
  near(distanceMeters({ lat: 60, lng: 179 }, { lat: 60, lng: -179 }), DEGREE_M * 2 * Math.cos((60 * Math.PI) / 180), 120, "60 N");
  // Fiji to Samoa straddles the line: about 1 150 km, not the 18 000 km the long way round.
  const suva = { lat: -18.1416, lng: 178.4419 };
  const apia = { lat: -13.8333, lng: -171.7667 };
  const metres = distanceMeters(suva, apia);
  assert.ok(metres > 1_100_000 && metres < 1_200_000, String(metres));
});

test("a path has a length per segment and a running total that adds up", () => {
  const points = [
    { lat: 0, lng: 0 },
    { lat: 0, lng: 1 },
    { lat: 1, lng: 1 },
    { lat: 1, lng: 0 },
  ];
  const { legs, totalMeters } = measurePath(points);
  assert.equal(legs.length, 3);
  near(legs[0]!.meters, DEGREE_M, 0.01);
  near(legs[1]!.meters, DEGREE_M, 0.01);
  near(legs[0]!.cumulativeMeters, DEGREE_M, 0.01);
  near(legs[1]!.cumulativeMeters, 2 * DEGREE_M, 0.02);
  near(legs[2]!.cumulativeMeters, totalMeters, 1e-9);
  near(totalMeters, legs.reduce((sum, leg) => sum + leg.meters, 0), 1e-6);
  assert.deepEqual(measurePath([]), { legs: [], totalMeters: 0 });
  assert.deepEqual(measurePath([{ lat: 1, lng: 2 }]), { legs: [], totalMeters: 0 });
});

test("a distance reads in metres below a kilometre and in kilometres from there", () => {
  assert.equal(formatDistance(0), "0 米");
  assert.equal(formatDistance(0.4), "0 米");
  assert.equal(formatDistance(850.4), "850 米");
  assert.equal(formatDistance(999.4), "999 米");
  // The unit follows the rounding: never "1000 米".
  assert.equal(formatDistance(999.6), "1.00 公里");
  assert.equal(formatDistance(1000), "1.00 公里");
  assert.equal(formatDistance(12345.6), "12.35 公里");
  assert.equal(formatDistance(20015114.44), "20015.11 公里");
});

test("the line follows the great circle, starts and ends on the points, and has no pieces for fewer than two points", () => {
  assert.deepEqual(pathCoordinates([]), []);
  assert.deepEqual(pathCoordinates([{ lat: 1, lng: 2 }]), [[2, 1]]);
  const line = pathCoordinates([
    { lat: 51.5, lng: -0.1 },
    { lat: 40.7, lng: -74 },
  ]);
  assert.deepEqual(line[0], [-0.1, 51.5]);
  near(line[line.length - 1]![0], -74, 1e-9);
  near(line[line.length - 1]![1], 40.7, 1e-9);
  assert.ok(line.length > 10);
  // A great circle from London to New York climbs north of both ends: it is not the straight line on the flat map.
  assert.ok(Math.max(...line.map(([, lat]) => lat)) > 51.5);
  // The pieces add up to the segment's own distance.
  let along = 0;
  for (let i = 1; i < line.length; i++) along += distanceMeters({ lng: line[i - 1]![0], lat: line[i - 1]![1] }, { lng: line[i]![0], lat: line[i]![1] });
  near(along, distanceMeters({ lat: 51.5, lng: -0.1 }, { lat: 40.7, lng: -74 }), 1);
});

test("a line across the date line keeps going east instead of jumping across the map", () => {
  const line = pathCoordinates([
    { lat: -18.1416, lng: 178.4419 },
    { lat: -13.8333, lng: -171.7667 },
  ]);
  for (let i = 1; i < line.length; i++) assert.ok(Math.abs(line[i]![0] - line[i - 1]![0]) < 5, `jump at ${i}`);
  near(line[line.length - 1]![0], 188.2333, 1e-9);
  // And the same the other way round, and through several points.
  const back = pathCoordinates([
    { lat: 0, lng: -179 },
    { lat: 0, lng: 179 },
    { lat: 5, lng: -178 },
  ]);
  for (let i = 1; i < back.length; i++) assert.ok(Math.abs(back[i]![0] - back[i - 1]![0]) < 5, `jump at ${i}`);
  assert.equal(back[0]![0], -179);
  near(back[back.length - 1]![0], -179 - 2 + 3, 1e-9);
});

test("two points on opposite sides of the Earth still give a line", () => {
  const line = pathCoordinates([
    { lat: 0, lng: 0 },
    { lat: 0, lng: 180 },
  ]);
  assert.ok(line.length >= 2);
  assert.deepEqual(line[0], [0, 0]);
});
