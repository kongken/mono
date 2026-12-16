import assert from "node:assert/strict";
import test from "node:test";
import { CATALOG_INFO, PLACES } from "../data/places.generated.ts";
import { searchCatalog } from "./placeCatalog.ts";
import { MAX_RESULTS, buildIndex, normalize, searchPlaces } from "./placeSearch.ts";
import { countryName, placeWhere, type Place } from "./places.ts";

const ids = (query: string) => searchCatalog(query).items.map((place) => place.id);
const first = (query: string) => searchCatalog(query).items[0];

test("normalize folds case, accents, apostrophes and separators", () => {
  assert.equal(normalize("  Xi'an "), "xian");
  assert.equal(normalize("ZÜRICH"), "zurich");
  assert.equal(normalize("Ho-Chi_Minh   City"), "ho chi minh city");
  assert.equal(normalize("Ｐｕｄｏｎｇ"), "pudong");
  assert.equal(normalize("São Paulo"), "sao paulo");
});

test("the catalogue is consistent", () => {
  assert.equal(CATALOG_INFO.cities + CATALOG_INFO.airports, PLACES.length);
  assert.equal(PLACES.filter((place) => place.kind === "city").length, CATALOG_INFO.cities);
  assert.equal(PLACES.filter((place) => place.kind === "airport").length, CATALOG_INFO.airports);
  assert.equal(new Set(PLACES.map((place) => place.id)).size, PLACES.length);
  const iata = PLACES.filter((place) => place.kind === "airport").map((place) => place.iata);
  assert.ok(iata.every((code) => /^[A-Z]{3}$/.test(code ?? "")));
  assert.equal(new Set(iata).size, iata.length);
  for (const place of PLACES) {
    assert.ok(place.name && place.nameEn, place.id);
    assert.ok(place.lat >= -90 && place.lat <= 90 && place.lng >= -180 && place.lng <= 180, place.id);
    assert.match(place.country, /^[A-Z]{2}$/, place.id);
    assert.equal(place.kind === "airport", Boolean(place.iata && place.icao && place.cityZh), place.id);
  }
  // The catalogue stays small: it ships with the page.
  assert.ok(PLACES.length < 400);
  assert.equal(CATALOG_INFO.sources.airports.license, "Public Domain");
  assert.equal(CATALOG_INFO.sources.cities.license, "CC BY 4.0");
  for (const source of Object.values(CATALOG_INFO.sources)) assert.match(source.sha256, /^[0-9a-f]{64}$/);
});

test("a Chinese city name finds the city first, then its airports", () => {
  const found = ids("上海");
  assert.equal(found[0], "city:1796236");
  assert.ok(found.includes("airport:PVG") && found.includes("airport:SHA"));
  assert.ok(found.indexOf("airport:PVG") > 0);
  assert.equal(first("上海市").id, "city:1796236");
  assert.equal(first("北京").kind, "city");
  assert.equal(first("香港").country, "HK");
});

test("an English name, with any case, accents, spacing or apostrophes", () => {
  assert.equal(first("shanghai").id, "city:1796236");
  assert.equal(first("SHANGHAI").id, "city:1796236");
  assert.equal(first("Zurich").name, "苏黎世");
  assert.equal(first("zürich").name, "苏黎世");
  assert.equal(first("xian").name, "西安");
  assert.equal(first("Xi'an").name, "西安");
  assert.equal(first("new york").name, "纽约");
  assert.equal(first("newyork").name, "纽约");
  assert.equal(first("sao paulo").name, "圣保罗");
});

test("aliases and other writings find the place", () => {
  assert.equal(first("Peking").name, "北京");
  assert.equal(first("臺北").name, "台北");
  assert.equal(first("三藩市").name, "旧金山");
  assert.equal(first("Bombay").name, "孟买");
  assert.equal(first("NYC").name, "纽约");
});

test("an IATA code finds its airport first, in any case", () => {
  for (const code of ["PVG", "pvg", " Pvg "]) {
    const top = first(code);
    assert.equal(top.id, "airport:PVG", code);
    assert.equal(top.kind, "airport");
  }
  assert.equal(first("HND").name, "东京羽田机场");
  assert.equal(first("LAS").id, "airport:LAS");
  assert.equal(first("SIN").id, "airport:SIN");
  // The four-letter ICAO code works too.
  assert.equal(first("RJTT").id, "airport:HND");
  assert.equal(first("zspd").id, "airport:PVG");
});

test("an airport is found by its Chinese or English name and by the city it serves", () => {
  assert.equal(first("浦东").id, "airport:PVG");
  assert.equal(first("Pudong").id, "airport:PVG");
  assert.equal(first("heathrow").id, "airport:LHR");
  assert.equal(first("上海浦东国际机场").id, "airport:PVG");
  const airports = ids("上海机场");
  assert.deepEqual(new Set(airports), new Set(["airport:PVG", "airport:SHA"]));
  assert.ok(ids("shanghai airport").includes("airport:PVG"));
  assert.ok(ids("tokyo").includes("airport:NRT") && ids("tokyo").includes("airport:HND"));
  assert.ok(ids("东京").includes("airport:NRT"));
  assert.ok(ids("纽约").includes("airport:JFK"));
});

test("a city and its airports are told apart", () => {
  const found = searchCatalog("tokyo").items;
  assert.equal(found[0].kind, "city");
  assert.ok(found.slice(1).every((place) => place.kind === "airport"));
});

test("places that share a name are all listed and can be told apart", () => {
  const london = searchCatalog("伦敦").items.filter((place) => place.kind === "city");
  assert.equal(london.length, 2);
  assert.deepEqual(new Set(london.map((place) => place.country)), new Set(["GB", "CA"]));
  assert.notEqual(placeWhere(london[0]), placeWhere(london[1]));
  const santiago = searchCatalog("圣地亚哥").items.filter((place) => place.kind === "city");
  assert.deepEqual(new Set(santiago.map((place) => place.country)), new Set(["CL", "US"]));
  assert.notEqual(placeWhere(santiago[0]), placeWhere(santiago[1]));
  const birmingham = searchCatalog("Birmingham").items.filter((place) => place.kind === "city");
  assert.deepEqual(new Set(birmingham.map((place) => place.country)), new Set(["GB", "US"]));
  assert.notEqual(placeWhere(birmingham[0]), placeWhere(birmingham[1]));
  // The airport of the other London is not mistaken for Heathrow.
  assert.ok(ids("london").includes("airport:YXU") && ids("london").includes("airport:LHR"));
});

test("nothing is found for what the catalogue does not hold", () => {
  for (const query of ["", "   ", "a", "x", "zzzzzz", "火星基地", "北京市朝阳区建国路88号", "Hilton Tokyo", "XYZ", "!!!"]) {
    assert.deepEqual(searchCatalog(query), { items: [], total: 0 }, JSON.stringify(query));
  }
});

test("results are capped, while the total says how many matched", () => {
  const result = searchCatalog("international");
  assert.equal(result.items.length, MAX_RESULTS);
  assert.ok(result.total > MAX_RESULTS);
  assert.equal(searchCatalog("机场").items.length, MAX_RESULTS);
});

test("searching is deterministic and never mutates the catalogue", () => {
  const before = JSON.stringify(PLACES);
  assert.deepEqual(ids("shang"), ids("shang"));
  assert.equal(JSON.stringify(PLACES), before);
});

test("a query is not a pattern", () => {
  for (const query of [".*", "(", "[a-z]", "\\", "a|b", "+++", "上海)", "$^"]) assert.doesNotThrow(() => searchCatalog(query), query);
  assert.equal(searchCatalog(".*").total, 0);
});

test("equal matches keep the order of the index, cities first", () => {
  const places: Place[] = [
    { id: "airport:AAA", kind: "airport", name: "甲机场", nameEn: "Alpha Airport", aliases: [], country: "CN", lat: 1, lng: 1, iata: "AAA", icao: "ZAAA", cityZh: "甲城", cityEn: "Alpha" },
    { id: "city:1", kind: "city", name: "甲城", nameEn: "Alpha", aliases: [], country: "CN", lat: 2, lng: 2 },
    { id: "city:2", kind: "city", name: "乙城", nameEn: "Alpha", aliases: [], country: "JP", lat: 3, lng: 3 },
  ];
  assert.deepEqual(searchPlaces(buildIndex(places), "alpha").items.map((place) => place.id), ["city:1", "city:2", "airport:AAA"]);
});

test("country names come in Chinese, and fall back to the code", () => {
  assert.equal(countryName("JP"), "日本");
  assert.equal(countryName("ZZZZ"), "ZZZZ");
});
