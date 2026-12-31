import assert from "node:assert/strict";
import { test } from "node:test";
import { validateStyleMin, type LayerSpecification, type StyleSpecification } from "@maplibre/maplibre-gl-style-spec";
import { LINE_TIERS, lineStyle, type LineTier } from "@kongken/map-core/geo-package";
import type { Map as GlMap } from "maplibre-gl";
import { GEO_LAYERS } from "../../lib/city-map.ts";
import { GEO_LINE_ORDER, installGeoOverlay } from "./geo-layers.ts";

// MapLibre does not throw on a layer it cannot accept: it reports an `error` event and leaves the layer out, so a
// paint expression the specification forbids shows up as lines that are simply not there. These tests hold what
// installGeoOverlay asks for against the specification itself, without a browser.

/** Installs the overlay on a stand-in map and returns the style it asks for, with the layers in stacking order. */
function installed(): StyleSpecification {
  const sources: Record<string, unknown> = {};
  const layers: LayerSpecification[] = [];
  const map = {
    getSource: (id: string) => sources[id],
    addSource: (id: string, source: unknown) => void (sources[id] = source),
    getStyle: () => ({ glyphs: "https://tiles.example.test/fonts/{fontstack}/{range}.pbf" }),
    addLayer: (layer: LayerSpecification, before?: string) => {
      const at = before === undefined ? layers.length : layers.findIndex((l) => l.id === before);
      assert.notEqual(at, -1, `${layer.id} is placed before ${before}, which is not on the map`);
      layers.splice(at, 0, layer);
    },
  };
  installGeoOverlay(map as unknown as GlMap);
  return { version: 8, glyphs: map.getStyle().glyphs, sources, layers } as StyleSpecification;
}

test("every layer of the overlay is one MapLibre accepts", () => {
  const style = installed();
  assert.deepEqual(validateStyleMin(style).map((e) => e.message), []);
  const ids = style.layers.map((l) => l.id);
  for (const tier of LINE_TIERS) assert.ok(ids.includes(GEO_LAYERS.lines[tier]), `the ${tier} band is on the map`);
  assert.ok(ids.includes(GEO_LAYERS.stationLabel));
});

test("the bands are stacked in order, and a casing lies directly beneath its own band", () => {
  const ids = installed().layers.map((l) => l.id);
  const at = (id: string) => ids.indexOf(id);
  const bands = GEO_LINE_ORDER.map((tier) => at(GEO_LAYERS.lines[tier]));
  assert.deepEqual(bands, [...bands].sort((a, b) => a - b));
  // A casing any higher would paint white over the very line it is there to edge.
  for (const [tier, casing] of Object.entries(GEO_LAYERS.casing)) assert.equal(at(casing), at(GEO_LAYERS.lines[tier as LineTier]) - 1, `the ${tier} casing`);
});

test("every band that can hold a highlighted line has a casing", () => {
  const highlighted = LINE_TIERS.filter((tier) => [true, false].some((hasRideSet) => lineStyle("#E4002B", { tier, hasRideSet }).highlighted));
  assert.deepEqual(Object.keys(GEO_LAYERS.casing).sort(), [...highlighted].sort());
});
