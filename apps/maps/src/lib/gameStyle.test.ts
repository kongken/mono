import assert from "node:assert/strict";
import test from "node:test";
import type { StyleSpecification } from "maplibre-gl";
import { buildGameStyle, findVectorSource, GAME_BACKGROUND, pickFonts } from "./gameStyle.ts";

const base = {
  version: 8,
  sources: {
    ne2_shaded: { type: "raster", tiles: ["https://tiles.example.test/ne2/{z}/{x}/{y}.png"], tileSize: 256 },
    openmaptiles: { type: "vector", url: "https://tiles.example.test/planet" },
  },
  sprite: "https://tiles.example.test/sprites/ofm",
  glyphs: "https://tiles.example.test/fonts/{fontstack}/{range}.pbf",
  layers: [
    { id: "background", type: "background", paint: { "background-color": "#fff" } },
    { id: "a", type: "symbol", source: "openmaptiles", "source-layer": "place", layout: { "text-font": ["Noto Sans Regular"] } },
    { id: "b", type: "symbol", source: "openmaptiles", "source-layer": "place", layout: { "text-font": ["Noto Sans Bold"] } },
    { id: "c", type: "symbol", source: "openmaptiles", "source-layer": "place", layout: { "text-font": ["Noto Sans Italic"] } },
  ],
} as unknown as StyleSpecification;

test("the game style reuses the standard style's vector source and glyph server, nothing else", () => {
  const game = buildGameStyle(base);
  assert.equal(game.version, 8);
  assert.deepEqual(Object.keys(game.sources), ["openmaptiles"]);
  assert.deepEqual(game.sources.openmaptiles, base.sources.openmaptiles);
  assert.equal(game.glyphs, base.glyphs);
  assert.equal(game.sprite, undefined);
});

test("every game layer has a unique id and draws from the source that exists", () => {
  const game = buildGameStyle(base);
  const ids = game.layers.map((layer) => layer.id);
  assert.equal(new Set(ids).size, ids.length);
  for (const layer of game.layers) {
    if (layer.type === "background") continue;
    assert.equal(layer.source, "openmaptiles", layer.id);
    assert.ok("source-layer" in layer && layer["source-layer"], `${layer.id} names a source layer`);
  }
  assert.equal(game.layers[0].type, "background");
  assert.equal((game.layers[0].paint as Record<string, unknown>)["background-color"], GAME_BACKGROUND);
});

test("the game style follows a vector source with another id, and carries country outlines and city labels", () => {
  const renamed = { ...base, sources: { tiles: base.sources.openmaptiles } } as unknown as StyleSpecification;
  const game = buildGameStyle(renamed);
  assert.deepEqual(Object.keys(game.sources), ["tiles"]);
  const names = game.layers.map((layer) => layer.id);
  assert.ok(names.includes("game-boundary-country"));
  assert.ok(names.includes("game-label-country"));
  assert.ok(names.includes("game-label-city"));
  assert.ok(game.layers.every((layer) => layer.type === "background" || layer.source === "tiles"));
});

test("label fonts are the ones the standard style already uses", () => {
  const fonts = pickFonts(base);
  assert.deepEqual(fonts, { regular: ["Noto Sans Regular"], bold: ["Noto Sans Bold"], italic: ["Noto Sans Italic"] });
  const game = buildGameStyle(base);
  const used = new Set(game.layers.flatMap((layer) => (layer.type === "symbol" ? [JSON.stringify(layer.layout?.["text-font"])] : [])));
  for (const font of used) assert.ok(["[\"Noto Sans Regular\"]", "[\"Noto Sans Bold\"]", "[\"Noto Sans Italic\"]"].includes(font), font);
});

test("a style with only a regular font reuses it instead of naming a font of ours", () => {
  const plain = { ...base, layers: base.layers.slice(0, 2) } as unknown as StyleSpecification;
  assert.deepEqual(pickFonts(plain), { regular: ["Noto Sans Regular"], bold: ["Noto Sans Regular"], italic: ["Noto Sans Regular"] });
});

test("a standard style that cannot back the theme is refused with a reason", () => {
  assert.throws(() => findVectorSource({ ...base, sources: { r: base.sources.ne2_shaded } } as unknown as StyleSpecification), /no vector source/);
  assert.throws(() => buildGameStyle({ ...base, glyphs: undefined } as unknown as StyleSpecification), /glyph/);
  assert.throws(() => pickFonts({ ...base, layers: [base.layers[0]] } as unknown as StyleSpecification), /fonts/);
});
