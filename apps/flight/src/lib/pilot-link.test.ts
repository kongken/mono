import assert from "node:assert/strict";
import { test } from "node:test";
import type { Airport } from "./airport.ts";
import type { DirectoryAirport } from "./directory.ts";
import { indexPilots, pilotLinkFor, pilotLinkFromLookup } from "./pilot-link.ts";

// The join between the two catalogues is the upstream (OurAirports) source id and nothing else: these cases are the
// ones where every other field would be tempting to match on and would be wrong.

const pilot = (over: Partial<Airport>): Airport => ({
  sourceId: "26535",
  iataCode: "HKG",
  icaoCode: "VHHH",
  name: "Hong Kong International Airport",
  serviceCity: "Hong Kong",
  countryCode: "HK",
  latitudeDeg: 22.308,
  longitudeDeg: 113.9185,
  timezone: "Asia/Hong_Kong",
  ...over,
});

const directory = (over: Partial<DirectoryAirport>): DirectoryAirport => ({
  sourceId: "26535",
  ident: "VHHH",
  type: "large_airport",
  name: "Hong Kong International Airport",
  latitudeDeg: "22.308",
  longitudeDeg: "113.9185",
  elevationFt: "28",
  isoCountry: "HK",
  isoRegion: "HK-HK",
  municipality: "Hong Kong",
  scheduledService: "yes",
  icaoCode: "VHHH",
  iataCode: "HKG",
  gpsCode: "",
  localCode: "",
  homeLink: "",
  wikipediaLink: "",
  inDefaultScope: true,
  countryName: "Hong Kong",
  regionName: "Hong Kong",
  ...over,
});

test("the same source id is the same airport: the directory record links to its pilot page", () => {
  const index = indexPilots([pilot({})]);
  const link = pilotLinkFor(directory({}), index);
  assert.equal(link?.iataCode, "HKG");
  assert.equal(link?.airport.sourceId, "26535");
});

test("the same name with another source id is another airport: no link", () => {
  const index = indexPilots([pilot({})]);
  assert.equal(pilotLinkFor(directory({ sourceId: "910001", iataCode: "ZHK", icaoCode: "ZHKX" }), index), null);
});

test("a shared IATA or ICAO code is never enough: only the source id decides", () => {
  const index = indexPilots([pilot({})]);
  // Another airport that reuses HKG's IATA code.
  assert.equal(pilotLinkFor(directory({ sourceId: "910002", iataCode: "HKG", icaoCode: "" }), index), null);
  // A record whose ident is the pilot's ICAO code, with no codes of its own.
  assert.equal(pilotLinkFor(directory({ sourceId: "910003", ident: "VHHH", iataCode: "", icaoCode: "" }), index), null);
});

test("a closed record never links, even when its id is the pilot's", () => {
  const index = indexPilots([pilot({})]);
  assert.equal(pilotLinkFor(directory({ type: "closed" }), index), null);
});

test("a source id that is not canonical never matches", () => {
  const index = indexPilots([pilot({})]);
  for (const bad of ["", "0", "04", "-1", "1.5", "abc", "26535 ", " 26535", "1".repeat(21)]) {
    assert.equal(pilotLinkFor(directory({ sourceId: bad }), index), null, bad);
  }
});

test("a pilot record without an IATA code has no page to open", () => {
  const index = indexPilots([pilot({ iataCode: "", icaoCode: "VHHH" })]);
  assert.equal(pilotLinkFor(directory({}), index), null);
});

test("the index drops records whose id is not canonical and keeps the first of a repeated id", () => {
  const index = indexPilots([pilot({ sourceId: "" }), pilot({ sourceId: "0" }), pilot({ sourceId: "27198", iataCode: "SZX" }), pilot({ sourceId: "27198", iataCode: "XXX" })]);
  assert.deepEqual([...index.keys()], ["27198"]);
  assert.equal(index.get("27198")?.iataCode, "SZX");
});

test("the truncated-index lookup accepts only the very same record", () => {
  // The directory's SZX record (27198) is a closed strip; the pilot's 27198 is SZX. The answer must be the same id.
  const record = directory({ sourceId: "27198", type: "large_airport", iataCode: "SZX", icaoCode: "ZGSZ" });
  assert.equal(pilotLinkFromLookup(record, pilot({ sourceId: "27198", iataCode: "SZX", icaoCode: "ZGSZ" }))?.iataCode, "SZX");
  // A different record answered (the pilot catalogue found another airport by that code): refused.
  assert.equal(pilotLinkFromLookup(record, pilot({ sourceId: "26535", iataCode: "HKG" })), null);
  // The lookup never rescues a closed record or a malformed id either.
  assert.equal(pilotLinkFromLookup(directory({ type: "closed" }), pilot({})), null);
  assert.equal(pilotLinkFromLookup(directory({ sourceId: "04" }), pilot({ sourceId: "04" })), null);
  assert.equal(pilotLinkFromLookup(directory({}), pilot({ iataCode: "" })), null);
});
