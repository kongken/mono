import type { LayerSpecification, Map as GlMap } from "maplibre-gl";
import { findVectorSource } from "./gameStyle.ts";
import type { Theme } from "./theme.ts";

/**
 * Standing 3D buildings, drawn from the `building` layer of the vector tiles the map already loads (OpenMapTiles
 * data): `render_height` and `render_min_height` give a footprint its top and its base in metres, and a footprint
 * whose `hide_3d` is true (a building that is only the outline of parts drawn on their own) is left out. No second
 * data source and no request of our own. The layer is added to whatever style is showing, so both themes get it.
 */

/** The layer this module adds, and removes again when the visitor goes back to 2D. */
export const BUILDING_LAYER_ID = "oz-buildings-3d";
/** The flat stand-in for a style's own extrusion layer while the map is 2D (see `applyBuildings`). */
export const FLAT_LAYER_ID = "oz-buildings-flat";
const FLAT_COLOR = "hsl(35,8%,85%)";
const FLAT_OUTLINE = "hsl(35,6%,79%)";
/** The tiles carry the building layer up to here; beyond it the same tiles are enlarged. */
export const BUILDING_MIN_ZOOM = 14;
/** The steepest tilt allowed in 3D; the flat map allows none. */
export const MAX_PITCH = 60;
/** The tilt the map eases to when 3D is switched on. */
export const START_PITCH = 50;
/** One press of a tilt or turn button. */
export const TILT_STEP = 10;
export const TURN_STEP = 15;

const SOURCE_LAYER = "building";

/** Wall and roof colour per theme: a touch darker than the flat building fill, so the walls read against it. */
const COLOR: Record<Theme, string> = { standard: "#d6d0c6", game: "#d4b97c" };

/** Only footprints with a positive height that are not hidden for 3D; a missing height or flag never throws. */
export const BUILDING_FILTER = ["all", [">", ["to-number", ["get", "render_height"], 0], 0], ["!=", ["get", "hide_3d"], true]] as never;

/** The `to-number` of the layer's expressions: a number, or a numeric string, else 0. */
function toNumber(value: unknown): number {
  if (typeof value === "number") return Number.isFinite(value) ? value : 0;
  if (typeof value === "string" && value.trim() !== "") {
    const parsed = Number(value);
    return Number.isFinite(parsed) ? parsed : 0;
  }
  return 0;
}

/** The extrusion of one footprint (what the layer's filter and paint say), or null when it is not drawn. */
export function extrusionOf(properties: Record<string, unknown> | null | undefined): { base: number; height: number } | null {
  if (!properties || properties.hide_3d === true) return null;
  const height = toNumber(properties.render_height);
  if (height <= 0) return null;
  const base = Math.max(0, toNumber(properties.render_min_height));
  return { base, height: Math.max(base, height) };
}

const BASE = ["max", 0, ["to-number", ["get", "render_min_height"], 0]];

export function buildingLayer(source: string, theme: Theme): LayerSpecification {
  return {
    id: BUILDING_LAYER_ID,
    type: "fill-extrusion",
    source,
    "source-layer": SOURCE_LAYER,
    minzoom: BUILDING_MIN_ZOOM,
    filter: BUILDING_FILTER,
    paint: {
      "fill-extrusion-color": COLOR[theme],
      // A missing or malformed minimum height is the ground; a top below the base is a flat roof at the base.
      "fill-extrusion-base": BASE,
      "fill-extrusion-height": ["max", BASE, ["to-number", ["get", "render_height"], 0]],
      "fill-extrusion-opacity": 0.88,
    },
  } as unknown as LayerSpecification;
}

export type BuildingMode = "flat" | "3d";

/**
 * Put the buildings of the current style into the given mode, below the first label so names stay readable.
 *
 * - "3d": the extruded layer above.
 * - "flat": nothing of ours, except where the style draws its buildings as extrusions (the standard style's
 *   "building-3d", which takes over from its flat fill at zoom 14): those would stand up and lean at a tilt of
 *   zero, so a flat fill of the same footprints and colour is drawn instead. A style whose buildings are already
 *   flat is left exactly as it is.
 *
 * The style's own extrusion layers of the building data are switched off in both modes (heights and `hide_3d` are
 * read one way, by us). Safe to call again in any state, and never throws: a style that is not ready (the caller
 * tries again on `style.load`) or has no vector source reports `hasSource: false`.
 */
export function applyBuildings(map: GlMap, theme: Theme, mode: BuildingMode): { hasSource: boolean } {
  try {
    if (!map.getStyle()) return { hasSource: false };
    for (const id of [BUILDING_LAYER_ID, FLAT_LAYER_ID]) if (map.getLayer(id)) map.removeLayer(id);
    // Read after ours are gone, so the list holds only the style's own layers.
    const style = map.getStyle();
    let source: string;
    try {
      source = findVectorSource(style).id;
    } catch {
      return { hasSource: false };
    }
    const own = style.layers.filter((layer) => layer.type === "fill-extrusion" && (layer as { "source-layer"?: string })["source-layer"] === SOURCE_LAYER);
    for (const layer of own) if (map.getLayoutProperty(layer.id, "visibility") !== "none") map.setLayoutProperty(layer.id, "visibility", "none");
    const before = (own[0] ?? style.layers.find((layer) => layer.type === "symbol"))?.id;
    if (mode === "3d") map.addLayer(buildingLayer(source, theme), before);
    else if (own.length > 0) map.addLayer(flatLayer(source, own[0]!), before);
    return { hasSource: true };
  } catch {
    return { hasSource: false };
  }
}

/** The flat fill that stands in for a style's own extrusion layer while the map is 2D. */
function flatLayer(source: string, extrusion: { paint?: unknown }): LayerSpecification {
  const color = (extrusion.paint as Record<string, unknown> | undefined)?.["fill-extrusion-color"];
  return {
    id: FLAT_LAYER_ID,
    type: "fill",
    source,
    "source-layer": SOURCE_LAYER,
    minzoom: BUILDING_MIN_ZOOM,
    paint: { "fill-color": typeof color === "string" ? color : FLAT_COLOR, "fill-outline-color": FLAT_OUTLINE },
  } as unknown as LayerSpecification;
}

/** How many 3D buildings are drawn in the view right now; 0 when the layer is not there. */
export function extrudedInView(map: GlMap): number {
  try {
    if (!map.getLayer(BUILDING_LAYER_ID)) return 0;
    return map.queryRenderedFeatures(undefined, { layers: [BUILDING_LAYER_ID] }).length;
  } catch {
    return 0;
  }
}

export type BuildingHint = { kind: "zoom" | "no-source" | "no-buildings"; text: string };

/**
 * What to tell a visitor who has 3D on but sees no buildings stand up, or null when there is nothing to say:
 * the tiles only carry buildings from zoom 14; a style with no vector source cannot be extruded; and a view
 * where nothing has a height (open country, sea, a region the data has no heights for) stays flat. The map
 * can still be tilted and turned in every case.
 */
export function buildingHint(input: { zoom: number; hasSource: boolean; extruded: number | null }): BuildingHint | null {
  if (!input.hasSource) return { kind: "no-source", text: "当前地图样式没有建筑数据，无法显示立体建筑；仍可倾斜和旋转地图。" };
  if (input.zoom < BUILDING_MIN_ZOOM) return { kind: "zoom", text: `放大到 ${BUILDING_MIN_ZOOM} 级以上才会显示立体建筑。` };
  if (input.extruded === 0) return { kind: "no-buildings", text: "当前视野内没有带高度数据的建筑，仍按平面显示；可以移动或放大地图再看。" };
  return null;
}

export function clampPitch(pitch: number): number {
  return Math.min(MAX_PITCH, Math.max(0, pitch));
}

/** Degrees folded into (-180, 180], the way a compass reads. */
export function normalizeBearing(bearing: number): number {
  const folded = ((((bearing + 180) % 360) + 360) % 360) - 180;
  return folded === -180 ? 180 : folded;
}

/** The accessible name of the compass: where north is, and what pressing it does. */
export function compassLabel(bearing: number): string {
  const degrees = Math.round(normalizeBearing(bearing));
  if (degrees === 0) return "指南针：正北朝上";
  return `指南针：地图已旋转 ${degrees}°，点按恢复正北朝上`;
}
