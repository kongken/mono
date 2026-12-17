import assert from "node:assert/strict";
import test from "node:test";
import type { Map as GlMap } from "maplibre-gl";
import {
  BUILDING_LAYER_ID,
  BUILDING_MIN_ZOOM,
  buildingHint,
  buildingLayer,
  clampPitch,
  compassLabel,
  extrusionOf,
  MAX_PITCH,
  normalizeBearing,
  applyBuildings,
  FLAT_LAYER_ID,
} from "./buildings3d.ts";

test("a footprint stands up by render_height from render_min_height", () => {
  assert.deepEqual(extrusionOf({ render_height: 60, render_min_height: 0 }), { base: 0, height: 60 });
  assert.deepEqual(extrusionOf({ render_height: 90, render_min_height: 30 }), { base: 30, height: 90 });
  assert.deepEqual(extrusionOf({ render_height: 12 }), { base: 0, height: 12 });
});

test("a footprint hidden for 3D, or without a usable height, is never drawn", () => {
  assert.equal(extrusionOf({ render_height: 120, hide_3d: true }), null);
  assert.equal(extrusionOf({}), null);
  assert.equal(extrusionOf(null), null);
  assert.equal(extrusionOf(undefined), null);
  assert.equal(extrusionOf({ render_height: 0 }), null);
  assert.equal(extrusionOf({ render_height: -4 }), null);
  assert.equal(extrusionOf({ render_height: "tall" }), null);
  assert.equal(extrusionOf({ render_height: Number.NaN }), null);
  // hide_3d false (or absent) does not hide anything.
  assert.deepEqual(extrusionOf({ render_height: 5, hide_3d: false }), { base: 0, height: 5 });
});

test("a missing, negative or malformed base is the ground, and a roof below its base is flat at the base", () => {
  assert.deepEqual(extrusionOf({ render_height: 20, render_min_height: -3 }), { base: 0, height: 20 });
  assert.deepEqual(extrusionOf({ render_height: 20, render_min_height: "n/a" }), { base: 0, height: 20 });
  assert.deepEqual(extrusionOf({ render_height: 20, render_min_height: 35 }), { base: 35, height: 35 });
});

test("the layer reads the tiles' building layer with the heights and the 3D flag, for either theme", () => {
  for (const theme of ["standard", "game"] as const) {
    const layer = buildingLayer("tiles", theme) as unknown as Record<string, unknown> & { paint: Record<string, unknown> };
    assert.equal(layer.id, BUILDING_LAYER_ID);
    assert.equal(layer.type, "fill-extrusion");
    assert.equal(layer.source, "tiles");
    assert.equal(layer["source-layer"], "building");
    assert.equal(layer.minzoom, BUILDING_MIN_ZOOM);
    const text = JSON.stringify(layer);
    assert.ok(text.includes("render_height") && text.includes("render_min_height") && text.includes("hide_3d"));
    assert.equal(typeof layer.paint["fill-extrusion-color"], "string");
  }
  assert.notEqual(
    (buildingLayer("t", "standard") as unknown as { paint: Record<string, unknown> }).paint["fill-extrusion-color"],
    (buildingLayer("t", "game") as unknown as { paint: Record<string, unknown> }).paint["fill-extrusion-color"],
  );
});

type FakeLayer = { id: string; type: string; source?: string; visibility?: string; "source-layer"?: string; paint?: Record<string, unknown> };

/** The few `Map` methods the building helpers use, over a list of layers. */
function fakeMap(layers: FakeLayer[], sources: Record<string, { type: string }>, before: { id?: string }[] = []) {
  const map = {
    getStyle: () => ({ version: 8, sources, layers: layers.map((layer) => ({ ...layer })) }),
    getLayer: (id: string) => layers.find((layer) => layer.id === id),
    removeLayer: (id: string) => void layers.splice(layers.findIndex((layer) => layer.id === id), 1),
    getLayoutProperty: (id: string, name: string) => (name === "visibility" ? layers.find((layer) => layer.id === id)?.visibility : undefined),
    setLayoutProperty: (id: string, name: string, value: string) => {
      if (name === "visibility") layers.find((layer) => layer.id === id)!.visibility = value;
    },
    addLayer: (layer: FakeLayer, beforeId?: string) => {
      before.push({ id: beforeId });
      const index = beforeId ? layers.findIndex((candidate) => candidate.id === beforeId) : layers.length;
      layers.splice(index, 0, { id: layer.id, type: layer.type, source: layer.source, "source-layer": layer["source-layer"], paint: layer.paint });
    },
  };
  return { map: map as unknown as GlMap, layers };
}

const ids = (layers: FakeLayer[]) => layers.map((layer) => layer.id);

test("3D puts the buildings in below the first label, flat takes them out, and either can be applied again", () => {
  const { map, layers } = fakeMap(
    [
      { id: "background", type: "background" },
      { id: "water", type: "fill" },
      { id: "label", type: "symbol" },
    ],
    { openmaptiles: { type: "vector" } },
  );
  assert.deepEqual(applyBuildings(map, "standard", "3d"), { hasSource: true });
  assert.deepEqual(ids(layers), ["background", "water", BUILDING_LAYER_ID, "label"]);
  // Applying twice (a theme switch, a second style.load) does not stack a second copy.
  applyBuildings(map, "game", "3d");
  assert.equal(layers.filter((layer) => layer.id === BUILDING_LAYER_ID).length, 1);
  // A style whose buildings are already flat is left as it is in 2D.
  assert.deepEqual(applyBuildings(map, "standard", "flat"), { hasSource: true });
  assert.deepEqual(ids(layers), ["background", "water", "label"]);
  assert.deepEqual(applyBuildings(map, "standard", "flat"), { hasSource: true });
  assert.deepEqual(ids(layers), ["background", "water", "label"]);
});

test("a style that draws buildings as extrusions keeps them flat in 2D and stands them up in 3D, never both", () => {
  const { map, layers } = fakeMap(
    [
      { id: "building", type: "fill", "source-layer": "building" },
      { id: "building-3d", type: "fill-extrusion", "source-layer": "building", paint: { "fill-extrusion-color": "hsl(35,8%,85%)" } },
      { id: "label", type: "symbol" },
      { id: "other-3d", type: "fill-extrusion", "source-layer": "poi" },
    ],
    { openmaptiles: { type: "vector" } },
  );
  const visible = (id: string) => layers.find((layer) => layer.id === id)!.visibility !== "none";
  applyBuildings(map, "standard", "flat");
  assert.equal(visible("building-3d"), false);
  // The flat fill takes the extrusion's place in the stack, so roads, water and labels keep their order around it.
  assert.deepEqual(ids(layers), ["building", FLAT_LAYER_ID, "building-3d", "label", "other-3d"]);
  assert.equal(layers.find((layer) => layer.id === FLAT_LAYER_ID)!.paint!["fill-color"], "hsl(35,8%,85%)");
  applyBuildings(map, "standard", "3d");
  assert.deepEqual(ids(layers), ["building", BUILDING_LAYER_ID, "building-3d", "label", "other-3d"]);
  assert.equal(visible("building-3d"), false);
  applyBuildings(map, "standard", "flat");
  assert.deepEqual(ids(layers), ["building", FLAT_LAYER_ID, "building-3d", "label", "other-3d"]);
  // Only extrusions of the building data are the buildings' own; other layers are not touched.
  assert.equal(visible("other-3d"), true);
});

test("a style without a vector source, or one that is not ready, is reported and nothing throws", () => {
  const raster = fakeMap([{ id: "background", type: "background" }], { raster: { type: "raster" } });
  assert.deepEqual(applyBuildings(raster.map, "standard", "3d"), { hasSource: false });
  assert.deepEqual(applyBuildings(raster.map, "standard", "flat"), { hasSource: false });
  assert.equal(raster.layers.length, 1);
  const notReady = { getStyle: () => undefined } as unknown as GlMap;
  assert.deepEqual(applyBuildings(notReady, "standard", "3d"), { hasSource: false });
  const broken = {
    getStyle: () => {
      throw new Error("Style is not done loading");
    },
    getLayer: () => {
      throw new Error("gone");
    },
  } as unknown as GlMap;
  assert.deepEqual(applyBuildings(broken, "standard", "3d"), { hasSource: false });
});

test("the note says why no building stands up, and says nothing when some do", () => {
  assert.equal(buildingHint({ zoom: 15, hasSource: true, extruded: 12 }), null);
  assert.equal(buildingHint({ zoom: 15, hasSource: true, extruded: null }), null);
  assert.equal(buildingHint({ zoom: 15, hasSource: true, extruded: 0 })?.kind, "no-buildings");
  assert.equal(buildingHint({ zoom: BUILDING_MIN_ZOOM - 0.01, hasSource: true, extruded: 0 })?.kind, "zoom");
  assert.equal(buildingHint({ zoom: BUILDING_MIN_ZOOM, hasSource: true, extruded: 0 })?.kind, "no-buildings");
  assert.equal(buildingHint({ zoom: 3, hasSource: false, extruded: 0 })?.kind, "no-source");
  assert.match(buildingHint({ zoom: 5, hasSource: true, extruded: 0 })!.text, /14 级/);
});

test("tilt stays between flat and the steepest angle; bearings read like a compass", () => {
  assert.equal(clampPitch(-5), 0);
  assert.equal(clampPitch(30), 30);
  assert.equal(clampPitch(90), MAX_PITCH);
  assert.equal(normalizeBearing(0), 0);
  assert.equal(normalizeBearing(190), -170);
  assert.equal(normalizeBearing(-190), 170);
  assert.equal(normalizeBearing(360), 0);
  assert.equal(normalizeBearing(180), 180);
  assert.equal(normalizeBearing(-180), 180);
  assert.equal(compassLabel(0), "指南针：正北朝上");
  assert.equal(compassLabel(360.2), "指南针：正北朝上");
  assert.equal(compassLabel(30), "指南针：地图已旋转 30°，点按恢复正北朝上");
  assert.equal(compassLabel(-30), "指南针：地图已旋转 -30°，点按恢复正北朝上");
});
