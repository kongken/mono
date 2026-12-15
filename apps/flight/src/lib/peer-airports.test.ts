import assert from "node:assert/strict";
import { test } from "node:test";
import type { Airport } from "./airport.ts";
import { PEER_GROUPS, distanceKm, formatKm, peerCodesFor, peerGroupFor, rankPeers } from "./peer-airports.ts";

const airport = (iataCode: string, latitudeDeg: number, longitudeDeg: number): Airport => ({
  iataCode,
  icaoCode: `X${iataCode}`,
  name: `Test ${iataCode}`,
  serviceCity: "",
  countryCode: "CN",
  latitudeDeg,
  longitudeDeg,
  timezone: "unknown",
});

// Positions rounded from the public airport coordinates; only the order and rough size matter here.
const HKG = airport("HKG", 22.308, 113.9185);
const SZX = airport("SZX", 22.6393, 113.8107);
const CAN = airport("CAN", 23.3924, 113.2988);
const MFM = airport("MFM", 22.1496, 113.5916);

test("the table has the five reviewed groups and nothing else", () => {
  assert.deepEqual(
    PEER_GROUPS.map((g) => [g.id, [...g.members]]),
    [
      ["gba", ["HKG", "SZX", "CAN", "MFM"]],
      ["beijing", ["PEK", "PKX"]],
      ["shanghai", ["PVG", "SHA"]],
      ["tokyo", ["NRT", "HND"]],
      ["seoul", ["ICN", "GMP"]],
    ],
  );
});

test("every group has a review date, only IATA codes, and no airport sits in two groups", () => {
  const seen = new Set<string>();
  for (const group of PEER_GROUPS) {
    assert.match(group.reviewedAt, /^\d{4}-\d{2}-\d{2}$/, group.id);
    assert.ok(group.name !== "", group.id);
    assert.ok(group.members.length >= 2, group.id);
    for (const code of group.members) {
      assert.match(code, /^[A-Z]{3}$/);
      assert.ok(!seen.has(code), `${code} is in two groups`);
      seen.add(code);
    }
  }
});

test("lookup is by IATA code; airports without a group, ICAO codes and odd keys have none", () => {
  assert.equal(peerGroupFor("HKG")?.id, "gba");
  assert.equal(peerGroupFor("MFM")?.id, "gba");
  assert.equal(peerGroupFor("GMP")?.id, "seoul");
  for (const code of ["SIN", "BKK", "KUL", "TPE", "KIX", "VHHH", "hkg", "", "toString", "__proto__"]) assert.equal(peerGroupFor(code), null, code);
  assert.deepEqual(peerCodesFor("HKG"), ["SZX", "CAN", "MFM"]);
  assert.deepEqual(peerCodesFor("PKX"), ["PEK"]);
  assert.deepEqual(peerCodesFor("SIN"), []);
});

test("distance is the haversine straight line, and unusable positions give none", () => {
  const km = distanceKm(HKG, SZX);
  assert.ok(km !== null && km > 35 && km < 45, String(km));
  assert.equal(distanceKm(HKG, HKG), 0);
  assert.equal(distanceKm(HKG, airport("BAD", Number.NaN, 0)), null);
  assert.equal(distanceKm(HKG, airport("BAD", 91, 0)), null);
  assert.equal(distanceKm(HKG, airport("BAD", 0, 181)), null);
  assert.equal(distanceKm(airport("BAD", 0, Number.POSITIVE_INFINITY), HKG), null);
});

test("peers are the catalogue's other group members, nearest first", () => {
  const peers = rankPeers(HKG, [CAN, MFM, SZX]);
  assert.deepEqual(
    peers.map((p) => p.airport.iataCode),
    ["MFM", "SZX", "CAN"],
  );
  assert.ok(peers.every((p) => p.km !== null));
});

test("a member the catalogue lacks is not invented, and a partial catalogue shows what it has", () => {
  assert.deepEqual(
    rankPeers(HKG, [SZX]).map((p) => p.airport.iataCode),
    ["SZX"],
  );
  assert.deepEqual(rankPeers(HKG, []), []);
});

test("the current airport, duplicates and airports of other groups are dropped", () => {
  const peers = rankPeers(HKG, [HKG, SZX, SZX, airport("SIN", 1.35, 103.99), airport("PEK", 40.08, 116.58)]);
  assert.deepEqual(
    peers.map((p) => p.airport.iataCode),
    ["SZX"],
  );
});

test("an airport without a group has no peers whatever the catalogue holds", () => {
  assert.deepEqual(rankPeers(airport("SIN", 1.35, 103.99), [HKG, SZX]), []);
});

test("the order is the same whatever order the catalogue answered in", () => {
  const a = rankPeers(HKG, [SZX, CAN, MFM]).map((p) => p.airport.iataCode);
  const b = rankPeers(HKG, [MFM, CAN, SZX]).map((p) => p.airport.iataCode);
  assert.deepEqual(a, b);
});

test("equal distances fall back to the IATA code", () => {
  // Two members at the same spot, so the same distance from the current airport.
  const tie1 = airport("SZX", 22.5, 114);
  const tie2 = airport("CAN", 22.5, 114);
  assert.deepEqual(
    rankPeers(HKG, [tie1, tie2]).map((p) => p.airport.iataCode),
    ["CAN", "SZX"],
  );
});

test("a peer with an unusable position is listed without a distance, after the others", () => {
  const broken = airport("MFM", 999, 113.59);
  const peers = rankPeers(HKG, [broken, CAN, SZX]);
  assert.deepEqual(
    peers.map((p) => [p.airport.iataCode, p.km === null]),
    [
      ["SZX", false],
      ["CAN", false],
      ["MFM", true],
    ],
  );
});

test("when the current airport's own position is unusable, no distance is claimed for any peer", () => {
  const peers = rankPeers(airport("HKG", Number.NaN, Number.NaN), [SZX, CAN, MFM]);
  assert.deepEqual(
    peers.map((p) => [p.airport.iataCode, p.km]),
    [
      ["CAN", null],
      ["MFM", null],
      ["SZX", null],
    ],
  );
});

test("kilometres: one decimal under 10, whole numbers from 10", () => {
  assert.equal(formatKm(0), "0.0 km");
  assert.equal(formatKm(4.84), "4.8 km");
  assert.equal(formatKm(9.96), "10 km");
  assert.equal(formatKm(10), "10 km");
  assert.equal(formatKm(27.4), "27 km");
  assert.equal(formatKm(1234.5), "1235 km");
});
