import type { LayerSpecification, StyleSpecification, VectorSourceSpecification } from "maplibre-gl";

/**
 * The low-noise "tactical" base map: pale grey land, deep-blue water and thin blue-grey roads, so the H3 overlay is
 * the loudest thing on screen. It is derived at run time from the OpenFreeMap (OpenMapTiles) style the app is
 * configured with: it reuses that style's sources, glyph server and fonts and writes down no host, tile path or font
 * of its own. It uses no sprite or icon.
 */

export const LAND = "#e6e9ee";
const LAND_DARK = "#d9dee6";
const PARK = "#d3dfd9";
export const WATER = "#243b5c";
const WATER_EDGE = "#3d5a84";
const ROAD_MINOR = "#f7f8fa";
const ROAD_MAJOR = "#ffffff";
const ROAD_CASING = "#b9c2d0";
const BUILDING = "#d3d9e3";
const INK = "#3e4b61";
const HALO = "#f3f5f8";

export const HEX_SOURCE = "city-hexes";
export const SHOP_SOURCE = "city-shops";

export type FontStacks = { regular: string[]; bold: string[] };

export function findVectorSource(base: StyleSpecification): { id: string; source: VectorSourceSpecification } {
  const vectors = Object.entries(base.sources).filter(([, source]) => source.type === "vector");
  const preferred = vectors.find(([id]) => id === "openmaptiles") ?? vectors[0];
  if (!preferred) throw new Error("the base style has no vector source");
  return { id: preferred[0], source: preferred[1] as VectorSourceSpecification };
}

function fontNames(layer: LayerSpecification): string[] | null {
  if (layer.type !== "symbol") return null;
  const font = layer.layout?.["text-font"];
  return Array.isArray(font) && font.every((name) => typeof name === "string") ? (font as string[]) : null;
}

/** Font stacks the glyph server of the base style really serves: the ones its own labels use. */
export function pickFonts(base: StyleSpecification): FontStacks {
  const stacks = base.layers.map(fontNames).filter((stack): stack is string[] => stack !== null && stack.length > 0);
  const plain = stacks.find((stack) => !/bold|italic|oblique/i.test(stack.join(","))) ?? stacks[0];
  if (!plain) throw new Error("the base style names no fonts for labels");
  const bold = stacks.find((stack) => /bold/i.test(stack.join(",")));
  return { regular: plain, bold: bold ?? plain };
}

const LABEL_TEXT = ["coalesce", ["get", "name:zh-Hans"], ["get", "name:zh"], ["get", "name"], ["get", "name_en"]] as never;
const zoomLine = (...stops: number[]) => ["interpolate", ["linear"], ["zoom"], ...stops] as never;
const isClass = (...classes: string[]) => ["match", ["get", "class"], classes, true, false] as never;
const notStructure = ["match", ["get", "brunnel"], ["tunnel", "ford"], false, true] as never;

export function tacticalLayers(source: string, fonts: FontStacks): LayerSpecification[] {
  const label = (id: string, layer: string, filter: unknown, minzoom: number, size: number, font: string[], color = INK): LayerSpecification =>
    ({
      id,
      type: "symbol",
      source,
      "source-layer": layer,
      minzoom,
      filter,
      layout: { "text-field": LABEL_TEXT, "text-font": font, "text-size": size, "text-max-width": 7, "symbol-sort-key": ["get", "rank"] },
      paint: { "text-color": color, "text-halo-color": HALO, "text-halo-width": 1.4, "text-opacity": 0.8 },
    }) as unknown as LayerSpecification;
  return [
    { id: "tactical-background", type: "background", paint: { "background-color": LAND } },
    { id: "tactical-park", type: "fill", source, "source-layer": "park", paint: { "fill-color": PARK, "fill-opacity": 0.8 } },
    { id: "tactical-landcover", type: "fill", source, "source-layer": "landcover", filter: isClass("grass", "wood"), paint: { "fill-color": PARK, "fill-opacity": 0.55 } },
    { id: "tactical-landuse", type: "fill", source, "source-layer": "landuse", minzoom: 11, filter: isClass("residential", "commercial", "retail", "industrial"), paint: { "fill-color": LAND_DARK, "fill-opacity": 0.5 } },
    { id: "tactical-water", type: "fill", source, "source-layer": "water", filter: ["!=", ["get", "brunnel"], "tunnel"], paint: { "fill-color": WATER } },
    { id: "tactical-water-edge", type: "line", source, "source-layer": "water", filter: ["!=", ["get", "brunnel"], "tunnel"], paint: { "line-color": WATER_EDGE, "line-width": 0.8 } },
    { id: "tactical-waterway", type: "line", source, "source-layer": "waterway", minzoom: 10, filter: isClass("river", "canal"), paint: { "line-color": WATER, "line-width": zoomLine(10, 0.6, 16, 5) } },
    { id: "tactical-building", type: "fill", source, "source-layer": "building", minzoom: 14.5, paint: { "fill-color": BUILDING, "fill-opacity": 0.7 } },
    { id: "tactical-road-minor", type: "line", source, "source-layer": "transportation", minzoom: 12, filter: ["all", notStructure, isClass("minor", "service", "tertiary", "secondary")], layout: { "line-cap": "round", "line-join": "round" }, paint: { "line-color": ROAD_MINOR, "line-width": zoomLine(12, 0.4, 16, 3, 18, 10) } },
    { id: "tactical-road-major-casing", type: "line", source, "source-layer": "transportation", minzoom: 9, filter: ["all", notStructure, isClass("motorway", "trunk", "primary")], layout: { "line-cap": "round", "line-join": "round" }, paint: { "line-color": ROAD_CASING, "line-width": zoomLine(9, 1.2, 14, 4.6, 18, 16) } },
    { id: "tactical-road-major", type: "line", source, "source-layer": "transportation", minzoom: 9, filter: ["all", notStructure, isClass("motorway", "trunk", "primary")], layout: { "line-cap": "round", "line-join": "round" }, paint: { "line-color": ROAD_MAJOR, "line-width": zoomLine(9, 0.6, 14, 3, 18, 12) } },
    { id: "tactical-rail", type: "line", source, "source-layer": "transportation", minzoom: 12, filter: isClass("rail", "transit"), paint: { "line-color": "#8f9bb0", "line-width": 0.8, "line-dasharray": [3, 2] } },
    label("tactical-label-place", "place", ["match", ["get", "class"], ["city", "suburb", "quarter", "neighbourhood", "town"], true, false], 10, 12, fonts.bold),
    label("tactical-label-road", "transportation_name", ["match", ["get", "class"], ["motorway", "trunk", "primary", "secondary"], true, false], 14, 10, fonts.regular, "#5b6881"),
  ];
}

export const EMPTY_COLLECTION = { type: "FeatureCollection" as const, features: [] };

/**
 * The map style the game draws: the tactical base from the configured base style plus the game's own overlay
 * sources and layers (the hexagons and the shop markers), whose data the app replaces as the game goes on.
 */
export function buildTacticalStyle(base: StyleSpecification): StyleSpecification {
  const { id, source } = findVectorSource(base);
  const fonts = pickFonts(base);
  const overlay = [
    { id: "hex-fill", type: "fill", source: HEX_SOURCE, paint: { "fill-color": ["get", "color"], "fill-opacity": ["get", "alpha"] } },
    { id: "hex-line", type: "line", source: HEX_SOURCE, paint: { "line-color": "#ffffff", "line-opacity": 0.55, "line-width": zoomLine(11, 0.3, 15, 1) } },
    { id: "hex-selected", type: "line", source: HEX_SOURCE, filter: ["==", ["get", "selected"], 1], layout: { "line-join": "round" }, paint: { "line-color": "#f2b84b", "line-width": 3 } },
    { id: "shop-dot", type: "circle", source: SHOP_SOURCE, paint: { "circle-color": ["get", "color"], "circle-radius": zoomLine(11, 4, 14, 8, 16, 13), "circle-stroke-color": ["get", "ring"], "circle-stroke-width": 2 } },
    { id: "shop-label", type: "symbol", source: SHOP_SOURCE, minzoom: 13, layout: { "text-field": ["get", "label"], "text-font": fonts.bold, "text-size": 11, "text-allow-overlap": true, "text-ignore-placement": true }, paint: { "text-color": "#ffffff" } },
  ] as unknown as LayerSpecification[];
  return {
    version: 8,
    name: "city-operator-tactical",
    sources: {
      [id]: source,
      [HEX_SOURCE]: { type: "geojson", data: EMPTY_COLLECTION },
      [SHOP_SOURCE]: { type: "geojson", data: EMPTY_COLLECTION },
    },
    ...(base.glyphs ? { glyphs: base.glyphs } : {}),
    layers: [...tacticalLayers(id, fonts), ...overlay],
  };
}
