import assert from "node:assert/strict";
import test from "node:test";
import { categoryById, categoryOf, dedupePois, describeStatus, kindOf, metresBetween, nameOf, nearestPois, POI_CATEGORIES, POI_MAX_MARKERS, POI_MIN_ZOOM, toPoi, type Poi } from "./poi.ts";

const point = (lng: number, lat: number) => ({ type: "Point", coordinates: [lng, lat] });
const feature = (id: number | undefined, properties: Record<string, unknown>, lng = 139.767, lat = 35.681) => ({ id, properties, geometry: point(lng, lat) });
const poi = (over: Partial<Poi>): Poi => ({ key: "id:1", category: "cafe", kind: "咖啡馆", name: null, localName: null, lat: 35.681, lng: 139.767, ...over });

test("the six categories are the ones asked for, each with a distinct colour", () => {
  assert.deepEqual(
    POI_CATEGORIES.map((category) => category.label),
    ["餐厅", "咖啡", "酒店", "便利店", "地铁站", "卫生间"],
  );
  assert.equal(new Set(POI_CATEGORIES.map((category) => category.color)).size, POI_CATEGORIES.length);
  assert.equal(categoryById("metro").label, "地铁站");
  assert.throws(() => categoryById("nope" as never));
});

test("class and subclass of the real poi layer map to categories", () => {
  // Pairs read off OpenFreeMap tiles (Tokyo, Shanghai, London at zoom 14).
  const cases: [Record<string, unknown>, string | null][] = [
    [{ class: "restaurant", subclass: "restaurant" }, "restaurant"],
    [{ class: "fast_food", subclass: "fast_food" }, "restaurant"],
    [{ class: "cafe", subclass: "cafe" }, "cafe"],
    [{ class: "lodging", subclass: "hotel" }, "hotel"],
    [{ class: "lodging", subclass: "hostel" }, "hotel"],
    [{ class: "lodging", subclass: "guest_house" }, "hotel"],
    [{ class: "shop", subclass: "convenience" }, "convenience"],
    [{ class: "railway", subclass: "subway" }, "metro"],
    [{ class: "toilets", subclass: "toilets" }, "toilets"],
    // Not in any category: other shops, entrances to a station, mainline and tram stops, bars, buses.
    [{ class: "shop", subclass: "gift" }, null],
    [{ class: "shop", subclass: "mall" }, null],
    [{ class: "grocery", subclass: "supermarket" }, null],
    [{ class: "entrance", subclass: "subway_entrance" }, null],
    [{ class: "railway", subclass: "station" }, null],
    [{ class: "railway", subclass: "halt" }, null],
    [{ class: "railway", subclass: "tram_stop" }, null],
    [{ class: "bar", subclass: "bar" }, null],
    [{ class: "beer", subclass: "pub" }, null],
    [{ class: "bus", subclass: "bus_stop" }, null],
    [{ class: "drinking_water", subclass: "drinking_water" }, null],
    [{}, null],
    [{ class: 7, subclass: null }, null],
  ];
  for (const [properties, expected] of cases) assert.equal(categoryOf(properties), expected, JSON.stringify(properties));
});

test("a feature's kind says more than its category where the subclass does", () => {
  assert.equal(kindOf("restaurant", { class: "restaurant" }), "餐厅");
  assert.equal(kindOf("restaurant", { class: "fast_food" }), "快餐");
  assert.equal(kindOf("hotel", { class: "lodging", subclass: "hostel" }), "青年旅舍");
  assert.equal(kindOf("hotel", { class: "lodging", subclass: "guest_house" }), "民宿 / 旅馆");
  assert.equal(kindOf("hotel", { class: "lodging", subclass: "hotel" }), "酒店");
  assert.equal(kindOf("hotel", { class: "lodging", subclass: "something_new" }), "住宿");
  assert.equal(kindOf("metro", {}), "地铁站");
  assert.equal(kindOf("toilets", {}), "公共卫生间");
  assert.equal(kindOf("convenience", {}), "便利店");
  assert.equal(kindOf("cafe", {}), "咖啡馆");
});

test("the name is the Simplified Chinese one, then Chinese, local and English; blanks are no name", () => {
  assert.equal(nameOf({ "name:zh-Hans": "东京", "name:zh": "東京", name: "東京都", name_en: "Tokyo" }), "东京");
  assert.equal(nameOf({ "name:zh": "半藏門站", name: "半蔵門" }), "半藏門站");
  assert.equal(nameOf({ name: "ホテル", name_en: "Hotel" }), "ホテル");
  assert.equal(nameOf({ name_en: "Hotel" }), "Hotel");
  assert.equal(nameOf({ "name:zh-Hans": "  ", name: "", name_en: "Zeera" }), "Zeera");
  assert.equal(nameOf({ name: "  Zeera  " }), "Zeera");
  assert.equal(nameOf({ "name:zh-Hans": 3, name: null }), null);
  assert.equal(nameOf({}), null);
});

test("a tile feature becomes a place, with the local name kept only where it differs", () => {
  const hotel = toPoi(feature(1449700812, { class: "lodging", subclass: "hotel", name: "ホテルモントレ半蔵門", "name:en": "Hotel Monterey Hanzomon", name_en: "Hotel Monterey Hanzomon", "name:zh-Hans": "半藏门蒙特利酒店" }));
  assert.ok(hotel);
  assert.equal(hotel.key, "id:1449700812");
  assert.equal(hotel.category, "hotel");
  assert.equal(hotel.kind, "酒店");
  assert.equal(hotel.name, "半藏门蒙特利酒店");
  assert.equal(hotel.localName, "ホテルモントレ半蔵門");
  assert.deepEqual([hotel.lng, hotel.lat], [139.767, 35.681]);

  const same = toPoi(feature(2, { class: "cafe", subclass: "cafe", name: "Zeera" }));
  assert.equal(same?.name, "Zeera");
  assert.equal(same?.localName, null);

  const unnamed = toPoi(feature(3, { class: "toilets", subclass: "toilets" }));
  assert.equal(unnamed?.name, null);
  assert.equal(unnamed?.kind, "公共卫生间");
});

test("a feature without an id is keyed by category and position; other geometries and bad points are not places", () => {
  const a = toPoi(feature(undefined, { class: "cafe", subclass: "cafe" }));
  const b = toPoi(feature(undefined, { class: "toilets", subclass: "toilets" }));
  assert.equal(a?.key, "at:cafe:35.681000:139.767000");
  assert.notEqual(a?.key, b?.key);
  assert.equal(toPoi({ id: 1, properties: { class: "cafe" }, geometry: { type: "Polygon", coordinates: [] } }), null);
  assert.equal(toPoi({ id: 1, properties: { class: "cafe" }, geometry: point(Number.NaN, 1) }), null);
  assert.equal(toPoi({ id: 1, properties: { class: "cafe" }, geometry: point(10, 91) }), null);
  assert.equal(toPoi({ id: 1, properties: { class: "cafe" }, geometry: null }), null);
  assert.equal(toPoi({ id: 1, properties: null, geometry: point(1, 1) }), null);
  assert.equal(toPoi(feature(4, { class: "bar", subclass: "bar" })), null);
});

test("distance between points is in metres", () => {
  assert.equal(metresBetween({ lat: 10, lng: 20 }, { lat: 10, lng: 20 }), 0);
  const oneDegreeOfLatitude = metresBetween({ lat: 0, lng: 0 }, { lat: 1, lng: 0 });
  assert.ok(Math.abs(oneDegreeOfLatitude - 111195) < 50, String(oneDegreeOfLatitude));
  // Symmetric, and across the antimeridian a short hop is short.
  assert.equal(metresBetween({ lat: 5, lng: 6 }, { lat: 7, lng: 8 }), metresBetween({ lat: 7, lng: 8 }, { lat: 5, lng: 6 }));
  assert.ok(metresBetween({ lat: 0, lng: 179.9995 }, { lat: 0, lng: -179.9995 }) < 150);
});

test("the same feature from several tiles is one place, and the first one seen is kept", () => {
  const first = poi({ key: "id:10", name: "A" });
  const again = poi({ key: "id:10", name: "A", lat: 35.681001 });
  const other = poi({ key: "id:11", name: "B", lat: 35.7 });
  assert.deepEqual(dedupePois([first, again, other]), [first, other]);
  assert.deepEqual(dedupePois([]), []);
});

test("features of one category with one name a few metres apart are one place; far apart, other names or categories are not", () => {
  const station = poi({ key: "id:1", category: "metro", name: "半藏门", kind: "地铁站" });
  const platformNode = poi({ key: "id:2", category: "metro", name: "半藏门", kind: "地铁站", lat: 35.68105 });
  const farBranch = poi({ key: "id:3", category: "metro", name: "半藏门", kind: "地铁站", lat: 35.69 });
  const neighbour = poi({ key: "id:4", category: "metro", name: "九段下", kind: "地铁站", lat: 35.68105 });
  const sameNameCafe = poi({ key: "id:5", category: "cafe", name: "半藏门", lat: 35.68105 });
  assert.deepEqual(
    dedupePois([station, platformNode, farBranch, neighbour, sameNameCafe]).map((p) => p.key),
    ["id:1", "id:3", "id:4", "id:5"],
  );
});

test("unnamed places are only merged by key: two toilet blocks side by side are two", () => {
  const a = poi({ key: "id:1", category: "toilets", name: null });
  const b = poi({ key: "id:2", category: "toilets", name: null, lat: 35.681005 });
  assert.equal(dedupePois([a, b]).length, 2);
});

test("a view is cut to the nearest markers, stably, and says how many there were", () => {
  const center = { lat: 0, lng: 0 };
  const pois = Array.from({ length: 10 }, (_, i) => poi({ key: `id:${i}`, lat: 0, lng: (10 - i) * 0.001 }));
  const cut = nearestPois(pois, center, 3);
  assert.deepEqual(
    cut.shown.map((p) => p.key),
    ["id:9", "id:8", "id:7"],
  );
  assert.equal(cut.total, 10);
  assert.equal(nearestPois(pois, center).shown.length, 10);
  assert.equal(nearestPois([], center).total, 0);
  // Equal distances keep their order.
  const ties = [poi({ key: "id:a", lng: 0.001 }), poi({ key: "id:b", lng: -0.001 })].map((p) => ({ ...p, lat: 0 }));
  assert.deepEqual(
    nearestPois(ties, center, 2).shown.map((p) => p.key),
    ["id:a", "id:b"],
  );
  assert.ok(POI_MAX_MARKERS >= 100 && POI_MAX_MARKERS <= 1000);
});

test("markers are only asked for at the zoom where the tiles are complete", () => {
  // OpenFreeMap's tiles end at zoom 14, and only there is every restaurant, cafe, hotel, shop and toilet in the tile.
  assert.equal(POI_MIN_ZOOM, 14);
});

test("every status has words, and the empty one does not claim there is nothing nearby", () => {
  const cafe = categoryById("cafe");
  assert.match(describeStatus({ kind: "idle" }, null), /选择一个类别/);
  assert.match(describeStatus({ kind: "far", zoom: 11.26 }, cafe), /放大到 14 级.*咖啡馆.*11\.3/);
  assert.match(describeStatus({ kind: "loading" }, cafe), /正在读取.*咖啡馆/);
  const empty = describeStatus({ kind: "empty" }, cafe);
  assert.match(empty, /没有找到咖啡馆/);
  assert.match(empty, /不表示附近真的没有/);
  assert.equal(describeStatus({ kind: "found", shown: 12, total: 12 }, cafe), "当前视野内有 12 个咖啡馆。");
  const cut = describeStatus({ kind: "found", shown: 300, total: 401 }, categoryById("restaurant"));
  assert.match(cut, /共 401 个餐厅/);
  assert.match(cut, /只显示离视野中心最近的 300 个/);
});
