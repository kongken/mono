import assert from "node:assert/strict";
import { test } from "node:test";
import type { StyleSpecification } from "maplibre-gl";
import { SHANGHAI_PACK } from "../data/shanghai-core.generated.ts";
import { decodeCity } from "../engine/city.ts";
import { createGame, openShop } from "../engine/game.ts";
import { HEAT_LABEL, HEAT_MODES, scaleColor, cellHeat } from "./heat.ts";
import { hexCollection, shopCollection } from "./hexes.ts";
import { HEX_SOURCE, SHOP_SOURCE, buildTacticalStyle, findVectorSource, pickFonts } from "./tacticalStyle.ts";
import { MAP_MAX_ZOOM, MAP_MIN_ZOOM } from "./view.ts";

const city = decodeCity(SHANGHAI_PACK);

const base = {
  version: 8,
  sources: { ne: { type: "raster", tiles: ["https://tiles.example.test/ne/{z}/{x}/{y}.png"] }, openmaptiles: { type: "vector", url: "https://tiles.example.test/planet" } },
  glyphs: "https://tiles.example.test/fonts/{fontstack}/{range}.pbf",
  sprite: "https://tiles.example.test/sprites/ofm",
  layers: [
    { id: "background", type: "background", paint: { "background-color": "#fff" } },
    { id: "label_city", type: "symbol", source: "openmaptiles", "source-layer": "place", layout: { "text-field": ["get", "name"], "text-font": ["Noto Sans Regular"] } },
    { id: "label_country", type: "symbol", source: "openmaptiles", "source-layer": "place", layout: { "text-field": ["get", "name"], "text-font": ["Noto Sans Bold"] } },
  ],
} as unknown as StyleSpecification;

test("the tactical style reuses the base style's vector source, glyph server and fonts, and writes down no host of its own", () => {
  const style = buildTacticalStyle(base);
  assert.equal(findVectorSource(base).id, "openmaptiles");
  assert.deepEqual(style.sources.openmaptiles, base.sources.openmaptiles);
  assert.equal(style.glyphs, base.glyphs);
  assert.equal(style.sprite, undefined, "no sprite: the style draws no icon");
  assert.ok(!("ne" in style.sources), "the raster backdrop of the standard style is not used");
  assert.deepEqual(pickFonts(base), { regular: ["Noto Sans Regular"], bold: ["Noto Sans Bold"] });
  for (const layer of style.layers) {
    const text = JSON.stringify(layer);
    assert.ok(!/https?:\/\//.test(text), `${layer.id} carries no address`);
  }
  const fonts = style.layers.flatMap((l) => (l.type === "symbol" ? [l.layout?.["text-font"] as string[]] : []));
  assert.ok(fonts.length > 0 && fonts.every((f) => f.every((name) => name.startsWith("Noto Sans"))));
});

test("the overlay layers sit on top of the base map and read their colours from the data", () => {
  const style = buildTacticalStyle(base);
  const ids = style.layers.map((l) => l.id);
  assert.ok(ids.indexOf("hex-fill") > ids.indexOf("tactical-road-major"));
  assert.ok(ids.indexOf("shop-dot") > ids.indexOf("hex-fill"));
  assert.equal(style.sources[HEX_SOURCE].type, "geojson");
  assert.equal(style.sources[SHOP_SOURCE].type, "geojson");
});

test("a base style with no vector source or no fonts is refused, not guessed at", () => {
  assert.throws(() => buildTacticalStyle({ version: 8, sources: {}, layers: [] } as StyleSpecification), /no vector source/);
  assert.throws(() => buildTacticalStyle({ version: 8, sources: base.sources, layers: [] } as StyleSpecification), /no fonts/);
});

test("the camera is locked to a sensible range", () => {
  assert.ok(MAP_MIN_ZOOM >= 11 && MAP_MIN_ZOOM <= 12);
  assert.equal(MAP_MAX_ZOOM, 16);
});

test("every heat mode has a label and paints every cell with a valid colour", () => {
  assert.equal(HEAT_MODES.length, 7);
  const game = createGame(city);
  for (const mode of HEAT_MODES) {
    assert.ok(HEAT_LABEL[mode].length > 0);
    for (let i = 0; i < city.cells.length; i += 37) {
      const heat = cellHeat(city, game, mode, i);
      assert.match(heat.color, /^(rgb\(\d+, \d+, \d+\)|#[0-9a-f]{6})$/);
      assert.ok(heat.alpha > 0 && heat.alpha <= 1);
    }
  }
  assert.notEqual(scaleColor(0), scaleColor(100));
  assert.equal(scaleColor(-5), scaleColor(0));
  assert.equal(scaleColor(500), scaleColor(100));
});

test("the 'my shops' view marks the player's cells and no others", () => {
  let game = createGame(city);
  const site = city.cells.findIndex((_, i) => !game.shops.some((s) => s.cell === i));
  const opened = openShop(game, city, "coffee", site);
  assert.ok(opened.ok);
  game = opened.ok ? opened.value : game;
  const colours = new Set(city.cells.map((_, i) => cellHeat(city, game, "mine", i).color));
  assert.ok(colours.has("#b9794a"), "the coffee shop's colour is on the map");
  assert.equal(cellHeat(city, game, "mine", site).value, 100);
});

test("the hexagon collection has one closed polygon per cell and the shop collection one point per shop", () => {
  let game = createGame(city);
  const hexes = hexCollection(city, game, "overall", 3);
  assert.equal(hexes.features.length, city.cells.length);
  for (const f of hexes.features.slice(0, 20)) {
    const ring = f.geometry.coordinates[0];
    assert.equal(ring.length, 7);
    assert.deepEqual(ring[0], ring[6]);
  }
  assert.equal(hexes.features.filter((f) => f.properties.selected === 1).length, 1);
  assert.equal(hexes.features[3].properties.selected, 1);
  const before = shopCollection(city, game).features.length;
  assert.equal(before, game.shops.length);
  const site = city.cells.findIndex((_, i) => !game.shops.some((s) => s.cell === i));
  const opened = openShop(game, city, "restaurant", site);
  game = opened.ok ? opened.value : game;
  const points = shopCollection(city, game);
  assert.equal(points.features.length, before + 1);
  assert.ok(points.features.some((f) => f.properties.owner === "player"));
  // Two shops in one cell are drawn apart.
  const crowded = openShop(game, city, "coffee", site);
  const two = shopCollection(city, crowded.ok ? crowded.value : game).features.filter((f) => f.geometry.coordinates[0] !== city.cells[site].lng || f.geometry.coordinates[1] !== city.cells[site].lat);
  assert.ok(two.length >= 2);
});
