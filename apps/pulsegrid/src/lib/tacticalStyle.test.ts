import assert from "node:assert/strict";
import { test } from "node:test";
import type { StyleSpecification } from "maplibre-gl";
import { buildTacticalStyle, findVectorSource, pickFonts, tacticalLayers } from "./tacticalStyle.ts";

const base = {
  version: 8,
  sources: { openmaptiles: { type: "vector", url: "https://tiles.example.test/planet" }, other: { type: "geojson", data: { type: "FeatureCollection", features: [] } } },
  sprite: "https://tiles.example.test/sprites/ofm",
  glyphs: "https://tiles.example.test/fonts/{fontstack}/{range}.pbf",
  layers: [
    { id: "bg", type: "background", paint: { "background-color": "#fff" } },
    { id: "a", type: "symbol", source: "openmaptiles", "source-layer": "place", layout: { "text-font": ["Noto Sans Regular"] } },
    { id: "b", type: "symbol", source: "openmaptiles", "source-layer": "place", layout: { "text-font": ["Noto Sans Bold"] } },
    { id: "c", type: "symbol", source: "openmaptiles", "source-layer": "water_name", layout: { "text-font": ["Noto Sans Italic"] } },
  ],
} as unknown as StyleSpecification;

test("the tactical style is derived from the base style's own source, glyphs and fonts and brings no sprite", () => {
  const style = buildTacticalStyle(base);
  assert.equal(style.glyphs, base.glyphs);
  assert.equal(style.sprite, undefined);
  assert.deepEqual(Object.keys(style.sources), ["openmaptiles"]);
  assert.deepEqual(style.sources.openmaptiles, base.sources.openmaptiles);
  const ids = style.layers.map((layer) => layer.id);
  assert.equal(new Set(ids).size, ids.length, "layer ids are unique");
  for (const layer of style.layers) if ("source" in layer && layer.source) assert.equal(layer.source, "openmaptiles");
  const fonts = style.layers.flatMap((layer) => (layer.type === "symbol" ? (layer.layout?.["text-font"] as string[]) : []));
  assert.ok(fonts.length > 0);
  assert.ok(fonts.every((name) => ["Noto Sans Regular", "Noto Sans Bold", "Noto Sans Italic"].includes(name)), "only fonts the base style names");
});

test("the creek, bridges, parks and paths each have a layer of their own", () => {
  const ids = buildTacticalStyle(base).layers.map((layer) => layer.id);
  for (const id of ["pg-water", "pg-water-glow", "pg-bridge", "pg-bridge-casing", "pg-park", "pg-road-path", "pg-road-major", "pg-water-name"]) assert.ok(ids.includes(id), id);
  // The bridge sits above every ordinary road.
  assert.ok(ids.indexOf("pg-bridge") > ids.indexOf("pg-road-trunk"));
});

test("a base style without a vector source, glyphs or fonts is refused", () => {
  assert.throws(() => buildTacticalStyle({ ...base, glyphs: undefined } as unknown as StyleSpecification), /glyph/);
  assert.throws(() => buildTacticalStyle({ ...base, sources: {} } as unknown as StyleSpecification), /vector source/);
  assert.throws(() => buildTacticalStyle({ ...base, layers: [base.layers[0]] } as unknown as StyleSpecification), /fonts/);
  assert.equal(findVectorSource({ ...base, sources: { x: base.sources.openmaptiles } } as unknown as StyleSpecification).id, "x");
});

test("a style with one font stack reuses it for bold and italic", () => {
  const only = { ...base, layers: [base.layers[1]] } as unknown as StyleSpecification;
  assert.deepEqual(pickFonts(only), { regular: ["Noto Sans Regular"], bold: ["Noto Sans Regular"], italic: ["Noto Sans Regular"] });
  assert.ok(tacticalLayers("openmaptiles", pickFonts(only)).length > 10);
});
