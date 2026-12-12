import type { LayerSpecification, StyleSpecification, VectorSourceSpecification } from "maplibre-gl";

/**
 * The game-map theme: a parchment-and-sea look drawn from the same OpenMapTiles vector tiles the standard
 * style uses. It is derived from the standard style at run time, so it follows whatever tile source, glyph
 * server and fonts that style names; nothing about a tile path or host is written down here. It uses no sprite,
 * icon, font file or map data of its own: shapes are fills, lines and circles, and labels use the style's fonts.
 */

const SEA = "#3b7fa0";
const SEA_DEEP = "#2a5f7e";
const SEA_SHALLOW = "#8cc1d6";
const LAND = "#efe0b4";
const LAND_DARK = "#e2cf9b";
const FOREST = "#b9cf8b";
const PARK = "#c8dc9c";
const ICE = "#fbf7ea";
const INK = "#4a2c1c";
const BORDER = "#8a3b2a";
const HALO = "#fbf1d0";
const ROAD_MAJOR = "#cf7f3a";
const ROAD_MINOR = "#fff6d8";
const CITY = "#b4412f";

export const GAME_BACKGROUND = LAND;

export type FontStacks = { regular: string[]; bold: string[]; italic: string[] };

/** The vector source (and its id) a base style draws from; the OpenMapTiles one when there are several. */
export function findVectorSource(base: StyleSpecification): { id: string; source: VectorSourceSpecification } {
  const vectors = Object.entries(base.sources).filter(([, source]) => source.type === "vector");
  const preferred = vectors.find(([id]) => id === "openmaptiles") ?? vectors[0];
  if (!preferred) throw new Error("the standard style has no vector source");
  return { id: preferred[0], source: preferred[1] as VectorSourceSpecification };
}

function fontNames(layer: LayerSpecification): string[] | null {
  if (layer.type !== "symbol") return null;
  const font = layer.layout?.["text-font"];
  return Array.isArray(font) && font.every((name) => typeof name === "string") ? (font as string[]) : null;
}

/**
 * Pick font stacks the glyph server of the base style really serves: the ones its own labels use. A style
 * without any (or without a bold or italic one) reuses its regular stack rather than asking for a font name
 * of ours that the server may not have.
 */
export function pickFonts(base: StyleSpecification): FontStacks {
  const stacks = base.layers.map(fontNames).filter((stack): stack is string[] => stack !== null && stack.length > 0);
  const find = (pattern: RegExp) => stacks.find((stack) => pattern.test(stack.join(",")));
  const plain = stacks.find((stack) => !/bold|italic|oblique/i.test(stack.join(","))) ?? stacks[0];
  if (!plain) throw new Error("the standard style names no fonts for labels");
  return { regular: plain, bold: find(/bold/i) ?? plain, italic: find(/italic|oblique/i) ?? plain };
}

/** Label text for a Chinese reader: Simplified name if the tiles have one, else the local name. */
const LABEL_TEXT = ["coalesce", ["get", "name:zh-Hans"], ["get", "name:zh"], ["get", "name"], ["get", "name_en"]] as never;

const zoomLine = (...stops: number[]) => ["interpolate", ["linear"], ["zoom"], ...stops] as never;
const isClass = (...classes: string[]) => ["match", ["get", "class"], classes, true, false] as never;
const notStructure = ["match", ["get", "brunnel"], ["tunnel", "bridge", "ford"], false, true] as never;

function placeLayer(id: string, filter: unknown, layout: Record<string, unknown>, paint: Record<string, unknown>, minzoom: number, maxzoom?: number): (source: string) => LayerSpecification {
  return (source) =>
    ({
      id,
      type: "symbol",
      source,
      "source-layer": "place",
      minzoom,
      ...(maxzoom === undefined ? {} : { maxzoom }),
      filter,
      layout: { "text-field": LABEL_TEXT, "symbol-sort-key": ["get", "rank"], "text-max-width": 7, ...layout },
      paint: { "text-color": INK, "text-halo-color": HALO, "text-halo-width": 1.6, "text-halo-blur": 0.4, ...paint },
    }) as unknown as LayerSpecification;
}

const CAPITAL = ["==", ["get", "capital"], 2] as never;
const MAJOR_CITY = ["all", ["==", ["get", "class"], "city"], ["any", CAPITAL, ["<=", ["get", "rank"], 3]]] as never;

function cityDot(id: string, filter: unknown, minzoom: number, source: string): LayerSpecification {
  return {
    id,
    type: "circle",
    source,
    "source-layer": "place",
    minzoom,
    maxzoom: 14,
    filter,
    paint: {
      "circle-color": ["case", CAPITAL, CITY, HALO],
      "circle-radius": ["interpolate", ["linear"], ["zoom"], 3, ["case", CAPITAL, 3, 2], 10, ["case", CAPITAL, 6, 4.5]],
      "circle-stroke-color": CITY,
      "circle-stroke-width": 1.6,
    },
  } as unknown as LayerSpecification;
}

export function gameLayers(source: string, fonts: FontStacks): LayerSpecification[] {
  const layers: LayerSpecification[] = [
    // Land is the background (parchment); the sea is the water layer drawn over it.
    { id: "game-background", type: "background", paint: { "background-color": LAND } },
    { id: "game-landcover-ice", type: "fill", source, "source-layer": "landcover", filter: isClass("ice"), paint: { "fill-color": ICE } },
    { id: "game-landcover-forest", type: "fill", source, "source-layer": "landcover", filter: isClass("wood"), paint: { "fill-color": FOREST, "fill-opacity": 0.55 } },
    { id: "game-landcover-grass", type: "fill", source, "source-layer": "landcover", filter: isClass("grass", "farmland"), paint: { "fill-color": PARK, "fill-opacity": 0.4 } },
    { id: "game-park", type: "fill", source, "source-layer": "park", paint: { "fill-color": PARK, "fill-opacity": 0.6 } },
    { id: "game-residential", type: "fill", source, "source-layer": "landuse", minzoom: 9, filter: isClass("residential"), paint: { "fill-color": LAND_DARK, "fill-opacity": 0.55 } },
  ];

  layers.push(
    { id: "game-shore-glow", type: "line", source, "source-layer": "water", filter: ["!=", ["get", "brunnel"], "tunnel"], layout: { "line-join": "round" }, paint: { "line-color": SEA_SHALLOW, "line-opacity": 0.55, "line-width": zoomLine(0, 3, 6, 7, 12, 12), "line-blur": 2.5, "line-offset": 0 } },
    { id: "game-water", type: "fill", source, "source-layer": "water", filter: ["!=", ["get", "brunnel"], "tunnel"], paint: { "fill-color": SEA } },
    { id: "game-shore", type: "line", source, "source-layer": "water", filter: ["!=", ["get", "brunnel"], "tunnel"], layout: { "line-join": "round" }, paint: { "line-color": SEA_DEEP, "line-width": zoomLine(0, 0.5, 6, 1, 14, 1.6), "line-opacity": 0.85 } },
    { id: "game-river", type: "line", source, "source-layer": "waterway", minzoom: 5, filter: isClass("river", "canal"), layout: { "line-cap": "round" }, paint: { "line-color": SEA, "line-width": zoomLine(5, 0.5, 10, 1.6, 16, 5) } },
    { id: "game-road-minor", type: "line", source, "source-layer": "transportation", minzoom: 12, filter: ["all", notStructure, isClass("minor", "service", "tertiary", "secondary")], layout: { "line-cap": "round", "line-join": "round" }, paint: { "line-color": ROAD_MINOR, "line-width": zoomLine(12, 0.6, 16, 4, 20, 14) } },
    { id: "game-road-major-casing", type: "line", source, "source-layer": "transportation", minzoom: 6, filter: ["all", notStructure, isClass("motorway", "trunk", "primary")], layout: { "line-cap": "round", "line-join": "round" }, paint: { "line-color": INK, "line-opacity": 0.35, "line-width": zoomLine(6, 1.2, 12, 3.6, 18, 16) } },
    { id: "game-road-major", type: "line", source, "source-layer": "transportation", minzoom: 6, filter: ["all", notStructure, isClass("motorway", "trunk", "primary")], layout: { "line-cap": "round", "line-join": "round" }, paint: { "line-color": ROAD_MAJOR, "line-width": zoomLine(6, 0.7, 12, 2.4, 18, 12) } },
    { id: "game-building", type: "fill", source, "source-layer": "building", minzoom: 14, paint: { "fill-color": LAND_DARK, "fill-outline-color": BORDER, "fill-opacity": 0.8 } },
    // Province and state lines first, so the country line is drawn over them.
    { id: "game-boundary-region", type: "line", source, "source-layer": "boundary", minzoom: 4, filter: ["all", [">=", ["get", "admin_level"], 3], ["<=", ["get", "admin_level"], 6], ["!=", ["get", "maritime"], 1], ["!=", ["get", "disputed"], 1]], layout: { "line-join": "round" }, paint: { "line-color": BORDER, "line-opacity": 0.55, "line-dasharray": [3, 2], "line-width": zoomLine(4, 0.6, 10, 1.6) } },
    { id: "game-boundary-country-casing", type: "line", source, "source-layer": "boundary", filter: ["all", ["==", ["get", "admin_level"], 2], ["!=", ["get", "maritime"], 1]], layout: { "line-cap": "round", "line-join": "round" }, paint: { "line-color": HALO, "line-opacity": 0.8, "line-width": zoomLine(0, 2.4, 5, 4.8, 12, 8) } },
    { id: "game-boundary-country", type: "line", source, "source-layer": "boundary", filter: ["all", ["==", ["get", "admin_level"], 2], ["!=", ["get", "maritime"], 1], ["!=", ["get", "disputed"], 1]], layout: { "line-cap": "round", "line-join": "round" }, paint: { "line-color": BORDER, "line-width": zoomLine(0, 1, 5, 2, 12, 4) } },
    { id: "game-boundary-disputed", type: "line", source, "source-layer": "boundary", filter: ["all", ["==", ["get", "admin_level"], 2], ["==", ["get", "disputed"], 1], ["!=", ["get", "maritime"], 1]], paint: { "line-color": BORDER, "line-opacity": 0.8, "line-dasharray": [2, 2], "line-width": zoomLine(0, 0.8, 5, 1.6, 12, 3) } },
    {
      id: "game-water-name",
      type: "symbol",
      source,
      "source-layer": "water_name",
      filter: ["match", ["geometry-type"], ["MultiPoint", "Point"], true, false],
      layout: { "text-field": LABEL_TEXT, "text-font": fonts.italic, "text-size": zoomLine(0, 10, 8, 15), "text-letter-spacing": 0.25, "text-max-width": 6 },
      paint: { "text-color": "#e9f5f8", "text-halo-color": SEA_DEEP, "text-halo-width": 1.4 },
    } as unknown as LayerSpecification,
    // Cities: a ringed dot plus a name. Only capitals and the biggest cities at low zoom, every city from zoom 6.
    cityDot("game-city-dot-major", MAJOR_CITY, 3, source),
    cityDot("game-city-dot", ["==", ["get", "class"], "city"], 6, source),
  );

  const builders = [
    placeLayer("game-label-country", ["==", ["get", "class"], "country"], { "text-font": fonts.bold, "text-size": zoomLine(1, 10, 4, 17, 7, 23), "text-letter-spacing": 0.12, "text-transform": "uppercase" }, { "text-color": INK, "text-halo-width": 2.2 }, 1, 8),
    placeLayer("game-label-state", ["==", ["get", "class"], "state"], { "text-font": fonts.italic, "text-size": zoomLine(4, 10, 8, 14), "text-letter-spacing": 0.15 }, { "text-opacity": 0.8 }, 4, 9),
    placeLayer("game-label-city-major", MAJOR_CITY, { "text-font": fonts.bold, "text-size": zoomLine(3, 11, 7, 14), "text-variable-anchor": ["top", "bottom", "right", "left"], "text-radial-offset": 0.7 }, {}, 3, 6),
    placeLayer("game-label-city", ["==", ["get", "class"], "city"], { "text-font": fonts.bold, "text-size": zoomLine(6, 12, 11, 19), "text-variable-anchor": ["top", "bottom", "right", "left"], "text-radial-offset": 0.7 }, {}, 6),
    placeLayer("game-label-town", ["==", ["get", "class"], "town"], { "text-font": fonts.regular, "text-size": zoomLine(7, 11, 12, 15), "text-variable-anchor": ["top", "bottom", "right", "left"], "text-radial-offset": 0.5 }, {}, 7),
    placeLayer("game-label-village", ["==", ["get", "class"], "village"], { "text-font": fonts.regular, "text-size": zoomLine(9, 10, 14, 14) }, { "text-opacity": 0.9 }, 9),
    placeLayer("game-label-local", isClass("suburb", "quarter", "neighbourhood", "hamlet", "island", "isolated_dwelling"), { "text-font": fonts.regular, "text-size": zoomLine(11, 10, 16, 14) }, { "text-opacity": 0.85 }, 11),
  ];
  for (const build of builders) layers.push(build(source));
  return layers;
}

/**
 * The game-map style for a standard style: its vector source, glyph server and fonts, with the game layers.
 */
export function buildGameStyle(base: StyleSpecification): StyleSpecification {
  if (!base.glyphs) throw new Error("the standard style has no glyph server for labels");
  const { id, source } = findVectorSource(base);
  const fonts = pickFonts(base);
  const layers = gameLayers(id, fonts);
  return {
    version: 8,
    name: "game-map",
    sources: { [id]: source },
    glyphs: base.glyphs,
    layers,
  };
}
