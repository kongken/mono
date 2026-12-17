import type { BrowserContext } from "@playwright/test";
import type { PoiCategoryId } from "../src/lib/poi.ts";
import { TILE_HOST } from "./serve.ts";

/**
 * Vector tiles with a `poi` layer for the e2e tests, written byte by byte (the Mapbox Vector Tile format is a small
 * protobuf), so the specs can put real places on the map without reaching a real tile server. Every tile at zoom 14
 * carries the same pattern of places at the same tile-local positions, plus a few extra features in one chosen tile;
 * what each of them is, and whether it counts as a category, is written down next to it so the specs can compute
 * what the page must show for any viewport.
 */

export const ZOOM = 14;
/** A tile's own coordinate grid; at map zoom 14 a 512 px tile is 4096 units, so 8 units are one pixel. */
export const EXTENT = 4096;
export const UNITS_PER_PIXEL = 8;

/** The tile that holds the middle of the view in every spec. */
export const ORIGIN = { x: 13_700, y: 6_700 };

export type Fixture = {
  /** Unique within a tile; the feature id is derived from it and the tile. */
  n: number;
  local: [number, number];
  props: Record<string, string>;
  /** The category the page must put it in; null where it must be left out. */
  expect: PoiCategoryId | null;
  /** Marks a second feature for a place another fixture already is (a metro station mapped as two nodes). */
  twinOf?: number;
};

const named = (tile: { x: number; y: number }, n: number, props: Record<string, string>) => ({ ...props, name: `${props.name ?? "地点"}-${tile.x}-${tile.y}-${n}` });

/** The pattern repeated in every tile. Positions keep clear of the edges of the desktop and phone viewports. */
export function gridFixtures(tile: { x: number; y: number }): Fixture[] {
  return [
    { n: 0, local: [700, 300], props: named(tile, 0, { class: "restaurant", subclass: "restaurant", name: "餐厅" }), expect: "restaurant" },
    { n: 1, local: [1500, 700], props: named(tile, 1, { class: "fast_food", subclass: "fast_food", name: "快餐" }), expect: "restaurant" },
    { n: 2, local: [2600, 300], props: named(tile, 2, { class: "cafe", subclass: "cafe", name: "咖啡" }), expect: "cafe" },
    { n: 3, local: [3300, 700], props: named(tile, 3, { class: "lodging", subclass: "hotel", name: "酒店" }), expect: "hotel" },
    { n: 4, local: [700, 1800], props: named(tile, 4, { class: "lodging", subclass: "hostel", name: "旅舍" }), expect: "hotel" },
    { n: 5, local: [1500, 2200], props: named(tile, 5, { class: "shop", subclass: "convenience", name: "便利" }), expect: "convenience" },
    { n: 6, local: [2300, 1800], props: named(tile, 6, { class: "shop", subclass: "gift", name: "礼品" }), expect: null },
    { n: 7, local: [3300, 2200], props: named(tile, 7, { class: "railway", subclass: "subway", name: "地铁" }), expect: "metro" },
    { n: 8, local: [700, 3500], props: named(tile, 8, { class: "railway", subclass: "station", name: "火车站" }), expect: null },
    { n: 9, local: [1500, 3900], props: named(tile, 9, { class: "entrance", subclass: "subway_entrance", name: "出入口" }), expect: null },
    { n: 10, local: [2600, 3500], props: { class: "toilets", subclass: "toilets" }, expect: "toilets" },
    { n: 11, local: [3900, 3900], props: named(tile, 11, { class: "bar", subclass: "bar", name: "酒吧" }), expect: null },
  ];
}

/** Only in the origin tile: places at known distances from the middle of the view. */
export const ORIGIN_FIXTURES: Fixture[] = [
  // 95 px right of and 40 px below the middle of the view: on a phone that is right of the category panel and below
  // the column of map buttons, so a finger can reach it while the panel is open.
  { n: 20, local: [2048 + 95 * UNITS_PER_PIXEL, 2048 + 40 * UNITS_PER_PIXEL], props: { class: "restaurant", subclass: "restaurant", name: "Center Diner", "name:zh-Hans": "中心餐厅" }, expect: "restaurant" },
  // 95 px right of and 120 px below the middle, no name in the data at all.
  { n: 21, local: [2048 + 95 * UNITS_PER_PIXEL, 2048 + 120 * UNITS_PER_PIXEL], props: { class: "toilets", subclass: "toilets" }, expect: "toilets" },
  // The same station mapped twice, 5 px (about 20 m) apart.
  { n: 22, local: [2300, 3000], props: { class: "railway", subclass: "subway", name: "近邻站" }, expect: "metro" },
  { n: 23, local: [2340, 3000], props: { class: "railway", subclass: "subway", name: "近邻站" }, expect: "metro", twinOf: 22 },
  // A cafe with no name in the data.
  { n: 24, local: [3000, 1300], props: { class: "cafe", subclass: "cafe" }, expect: "cafe" },
];

/** A cafe on the edge between the origin tile and the one below it: both tiles carry it, with the same id. */
export const STRADDLER = { id: 9_000_001, name: "跨界咖啡", x: 3000 };

/** Where a feature of tile (x, y) is on screen, in pixels from the middle of the view. */
export function offsetPx(tile: { x: number; y: number }, local: [number, number]): { dx: number; dy: number } {
  return {
    dx: ((tile.x - ORIGIN.x) * EXTENT + local[0] - EXTENT / 2) / UNITS_PER_PIXEL,
    dy: ((tile.y - ORIGIN.y) * EXTENT + local[1] - EXTENT / 2) / UNITS_PER_PIXEL,
  };
}

export type Placed = { id: number; tile: { x: number; y: number }; fixture: Pick<Fixture, "expect" | "twinOf" | "props" | "local">; dx: number; dy: number };

/** Everything the tiles around the origin carry: one entry per feature instance, so a straddler appears twice. */
export function tileFeatures(tile: { x: number; y: number }): Placed[] {
  const placed = (fixture: Fixture): Placed => ({ id: tileId(tile) * 100 + fixture.n, tile, fixture, ...offsetPx(tile, fixture.local) });
  const list = gridFixtures(tile).map(placed);
  if (tile.x === ORIGIN.x && tile.y === ORIGIN.y) {
    list.push(...ORIGIN_FIXTURES.map(placed));
    list.push({ id: STRADDLER.id, tile, fixture: { expect: "cafe", props: { class: "cafe", subclass: "cafe", name: STRADDLER.name }, local: [STRADDLER.x, EXTENT] }, ...offsetPx(tile, [STRADDLER.x, EXTENT]) });
  }
  if (tile.x === ORIGIN.x && tile.y === ORIGIN.y + 1) {
    list.push({ id: STRADDLER.id, tile, fixture: { expect: "cafe", props: { class: "cafe", subclass: "cafe", name: STRADDLER.name }, local: [STRADDLER.x, 0] }, ...offsetPx(tile, [STRADDLER.x, 0]) });
  }
  return list;
}

const tileId = (tile: { x: number; y: number }) => (tile.x % 1000) * 1000 + (tile.y % 1000);

/** The view is normally centred on the middle of the origin tile; `shift` centres it on the middle of another tile. */
type Shift = { x: number; y: number };
const NO_SHIFT: Shift = { x: 0, y: 0 };
const TILE_PX = EXTENT / UNITS_PER_PIXEL;

function inView(feature: Placed, viewport: { width: number; height: number }, shift: Shift): boolean {
  return Math.abs(feature.dx - shift.x * TILE_PX) <= viewport.width / 2 && Math.abs(feature.dy - shift.y * TILE_PX) <= viewport.height / 2;
}

function around(shift: Shift): Placed[] {
  const list: Placed[] = [];
  for (let dx = -4; dx <= 4; dx++) for (let dy = -4; dy <= 4; dy++) list.push(...tileFeatures({ x: ORIGIN.x + shift.x + dx, y: ORIGIN.y + shift.y + dy }));
  return list;
}

/**
 * What the page must count for a category in a viewport: the places of the tiles around the view that fall inside
 * it, each once (the straddler is in two tiles) and a twin not at all.
 */
export function expectedCount(category: PoiCategoryId, viewport: { width: number; height: number }, shift: Shift = NO_SHIFT): number {
  const seen = new Set<number>();
  for (const feature of around(shift)) {
    if (feature.fixture.expect !== category || feature.fixture.twinOf !== undefined) continue;
    if (inView(feature, viewport, shift)) seen.add(feature.id);
  }
  return seen.size;
}

/** How many feature instances the same viewport's tiles carry for a category, before any de-duplication. */
export function instanceCount(category: PoiCategoryId, viewport: { width: number; height: number }, shift: Shift = NO_SHIFT): number {
  return around(shift).filter((feature) => feature.fixture.expect === category && inView(feature, viewport, shift)).length;
}

/** The longitude and latitude of the middle of a tile at `ZOOM`. */
export function tileCenter(tile: { x: number; y: number }): { lat: number; lng: number } {
  const n = 2 ** ZOOM;
  const lng = ((tile.x + 0.5) / n) * 360 - 180;
  const lat = (Math.atan(Math.sinh(Math.PI * (1 - (2 * (tile.y + 0.5)) / n))) * 180) / Math.PI;
  return { lat, lng };
}

/** The address that opens the map at the middle of the origin tile at zoom 14. */
export const ORIGIN_HASH = (() => {
  const { lat, lng } = tileCenter(ORIGIN);
  return `#map=${ZOOM}.00/${lat.toFixed(5)}/${lng.toFixed(5)}`;
})();

// ---- Mapbox Vector Tile encoding (spec 2.1): a Tile holds Layers; a Layer holds Features, keys and values. ----

function varint(value: number): number[] {
  const bytes: number[] = [];
  let rest = value;
  while (rest > 127) {
    bytes.push((rest % 128) | 128);
    rest = Math.floor(rest / 128);
  }
  bytes.push(rest);
  return bytes;
}

const zigzag = (value: number) => (value << 1) ^ (value >> 31);
const fieldKey = (field: number, wire: number) => varint((field << 3) | wire);
const lengthDelimited = (field: number, body: number[]) => [...fieldKey(field, 2), ...varint(body.length), ...body];
const textField = (field: number, text: string) => lengthDelimited(field, [...Buffer.from(text, "utf8")]);
const varintField = (field: number, value: number) => [...fieldKey(field, 0), ...varint(value)];

type TileFeature = { id: number; props: Record<string, string>; local: [number, number] };

/** One `poi` layer of point features, each with string properties. */
export function encodeTile(features: TileFeature[]): Buffer {
  const keys: string[] = [];
  const values: string[] = [];
  const index = (list: string[], item: string) => {
    const at = list.indexOf(item);
    if (at >= 0) return at;
    list.push(item);
    return list.length - 1;
  };
  const encoded = features.map((feature) => {
    const tags = Object.entries(feature.props).flatMap(([key, value]) => [index(keys, key), index(values, value)]);
    const geometry = [9, zigzag(feature.local[0]), zigzag(feature.local[1])];
    return lengthDelimited(2, [
      ...varintField(1, feature.id),
      ...lengthDelimited(2, tags.flatMap(varint)),
      ...varintField(3, 1),
      ...lengthDelimited(4, geometry.flatMap(varint)),
    ]);
  });
  const layer = [
    ...textField(1, "poi"),
    ...encoded.flat(),
    ...keys.flatMap((key) => textField(3, key)),
    ...values.flatMap((value) => lengthDelimited(4, textField(1, value))),
    ...varintField(5, EXTENT),
    ...varintField(15, 2),
  ];
  return Buffer.from(lengthDelimited(3, layer));
}

export type PoiServe = { requests: { z: number; x: number; y: number }[] };

/**
 * Answer the tile host's vector tiles with the fixture places (or, with `places: false`, with tiles that have no
 * `poi` layer at all). Registered after `serve`, so it takes the tile requests over from it.
 */
export async function servePoi(context: BrowserContext, options: { places?: boolean; failTiles?: boolean } = {}): Promise<PoiServe> {
  const log: PoiServe = { requests: [] };
  await context.route(new RegExp(`^https://${TILE_HOST.replace(/\./g, "\\.")}/planet/v1/\\d+/\\d+/\\d+\\.pbf$`), (route) => {
    const [z, x, y] = new URL(route.request().url()).pathname.split("/").slice(-3).map((part) => Number.parseInt(part, 10));
    log.requests.push({ z, x, y });
    const headers = { "access-control-allow-origin": "*" };
    if (options.failTiles) return route.fulfill({ status: 503, headers, body: "unavailable" });
    const tile = { x, y };
    const body =
      options.places === false || z !== ZOOM
        ? Buffer.alloc(0)
        : encodeTile(tileFeatures(tile).map((feature) => ({ id: feature.id, props: feature.fixture.props, local: feature.fixture.local })));
    return route.fulfill({ contentType: "application/x-protobuf", headers, body });
  });
  return log;
}
