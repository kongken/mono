import type { LayerSpecification, StyleSpecification, VectorSourceSpecification } from "maplibre-gl";
import { PALETTE } from "./palette.ts";

/**
 * The tactical pulse theme: a dark, high-contrast look drawn from the same OpenMapTiles vector tiles the
 * standard OpenFreeMap style uses. It is derived from that style at run time, so it follows whatever tile source,
 * glyph server and fonts the style names; nothing about a tile path or host is written down here. It uses no
 * sprite, icon, font file or map data of its own: shapes are fills and lines, and labels use the style's fonts.
 * The creek, the bridges, the main roads and the parks stand out so the cyan and orange-red game layers drawn on
 * top (src/map/layers.ts) stay readable at a glance.
 */

const WATER = "#0a2b47";
const WATER_GLOW = "#2f8fd0";
const PARK_FILL = "#10342e";
const PARK_EDGE = "#2d9a7a";
const LAND_USE = "#0d1823";
const BUILDING = "#0f1b27";
const BUILDING_EDGE = "#1a2c3e";
const ROAD_MINOR = "#121d27";
const ROAD_MID = "#1a2835";
const ROAD_MAJOR = "#243545";
const ROAD_TRUNK = "#2c4155";
const PATH = "#215a4c";
const LABEL = "#8aa3b8";
const LABEL_WATER = "#58a8e8";
const HALO = "#09111a";

export type FontStacks = { regular: string[]; bold: string[]; italic: string[] };

/** The vector source (and its id) a base style draws from; the OpenMapTiles one when there are several. */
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

/**
 * Pick font stacks the glyph server of the base style really serves: the ones its own labels use. A style without
 * any (or without a bold or italic one) reuses its regular stack rather than asking for a font name of ours.
 */
export function pickFonts(base: StyleSpecification): FontStacks {
  const stacks = base.layers.map(fontNames).filter((stack): stack is string[] => stack !== null && stack.length > 0);
  const find = (pattern: RegExp) => stacks.find((stack) => pattern.test(stack.join(",")));
  const plain = stacks.find((stack) => !/bold|italic|oblique/i.test(stack.join(","))) ?? stacks[0];
  if (!plain) throw new Error("the base style names no fonts for labels");
  return { regular: plain, bold: find(/bold/i) ?? plain, italic: find(/italic|oblique/i) ?? plain };
}

const LABEL_TEXT = ["coalesce", ["get", "name:zh-Hans"], ["get", "name:zh"], ["get", "name"], ["get", "name_en"]] as never;
const zoomLine = (...stops: number[]) => ["interpolate", ["linear"], ["zoom"], ...stops] as never;
const isClass = (...classes: string[]) => ["match", ["get", "class"], classes, true, false] as never;
const isBridge = ["==", ["get", "brunnel"], "bridge"] as never;
const onGround = ["match", ["get", "brunnel"], ["tunnel", "bridge", "ford"], false, true] as never;
const notTunnel = ["!=", ["get", "brunnel"], "tunnel"] as never;
const roundLine: Record<string, unknown> = { "line-cap": "round", "line-join": "round" };

export function tacticalLayers(source: string, fonts: FontStacks): LayerSpecification[] {
  const road = (id: string, filter: unknown, color: string, width: unknown, extra: Record<string, unknown> = {}, layout: Record<string, unknown> = roundLine, minzoom = 12): LayerSpecification =>
    ({ id, type: "line", source, "source-layer": "transportation", minzoom, filter, layout, paint: { "line-color": color, "line-width": width, ...extra } }) as unknown as LayerSpecification;

  return [
    { id: "pg-background", type: "background", paint: { "background-color": PALETTE.background } },
    { id: "pg-landuse", type: "fill", source, "source-layer": "landuse", minzoom: 11, filter: isClass("residential", "commercial", "retail", "industrial", "suburb", "neighbourhood"), paint: { "fill-color": LAND_USE, "fill-opacity": 0.9 } },
    { id: "pg-landcover", type: "fill", source, "source-layer": "landcover", filter: isClass("grass", "wood", "farmland"), paint: { "fill-color": PARK_FILL, "fill-opacity": 0.6 } },
    { id: "pg-park", type: "fill", source, "source-layer": "park", paint: { "fill-color": PARK_FILL, "fill-opacity": 0.95 } },
    { id: "pg-park-edge", type: "line", source, "source-layer": "park", paint: { "line-color": PARK_EDGE, "line-opacity": 0.65, "line-width": zoomLine(12, 0.6, 17, 1.6) } },
    { id: "pg-water", type: "fill", source, "source-layer": "water", filter: notTunnel, paint: { "fill-color": WATER } },
    { id: "pg-water-glow", type: "line", source, "source-layer": "water", filter: notTunnel, layout: { "line-join": "round" }, paint: { "line-color": WATER_GLOW, "line-opacity": 0.55, "line-width": zoomLine(12, 1.2, 17, 3), "line-blur": 1.2 } },
    { id: "pg-waterway", type: "line", source, "source-layer": "waterway", minzoom: 11, filter: isClass("river", "canal", "stream"), layout: roundLine, paint: { "line-color": WATER, "line-width": zoomLine(11, 1, 17, 14) } },
    { id: "pg-building", type: "fill", source, "source-layer": "building", minzoom: 14.5, paint: { "fill-color": BUILDING, "fill-outline-color": BUILDING_EDGE, "fill-opacity": 0.9 } },
    road("pg-road-minor", ["all", onGround, isClass("minor", "service", "track")], ROAD_MINOR, zoomLine(13, 0.4, 17, 3)),
    road("pg-road-path", ["all", onGround, isClass("path", "pedestrian")], PATH, zoomLine(13, 0.5, 17, 2), { "line-dasharray": [2, 1.6] }, { "line-join": "round" }),
    road("pg-road-mid", ["all", onGround, isClass("tertiary", "secondary")], ROAD_MID, zoomLine(12, 0.8, 17, 7)),
    road("pg-road-major", ["all", onGround, isClass("primary", "trunk", "motorway")], ROAD_MAJOR, zoomLine(12, 1.2, 17, 10)),
    road("pg-road-trunk", ["all", onGround, isClass("trunk", "motorway")], ROAD_TRUNK, zoomLine(12, 0.8, 17, 5)),
    // Bridges: bright, with a dark casing, so the chokepoints over Suzhou Creek can be seen at once.
    road("pg-bridge-casing", ["all", isBridge, isClass("primary", "secondary", "tertiary", "minor", "trunk", "motorway", "service")], PALETTE.ink, zoomLine(12, 3, 17, 15), {}, { "line-cap": "butt", "line-join": "round" }),
    road("pg-bridge", ["all", isBridge, isClass("primary", "secondary", "tertiary", "minor", "trunk", "motorway", "service")], "#3d5f7a", zoomLine(12, 1.8, 17, 10), { "line-opacity": 0.95 }, { "line-cap": "butt", "line-join": "round" }),
    {
      id: "pg-road-name",
      type: "symbol",
      source,
      "source-layer": "transportation_name",
      minzoom: 14.2,
      filter: isClass("primary", "secondary", "tertiary", "trunk"),
      layout: { "text-field": LABEL_TEXT, "text-font": fonts.regular, "text-size": zoomLine(14, 9, 17, 12), "symbol-placement": "line", "text-letter-spacing": 0.05 },
      paint: { "text-color": LABEL, "text-halo-color": HALO, "text-halo-width": 1.6 },
    } as unknown as LayerSpecification,
    {
      id: "pg-water-name",
      type: "symbol",
      source,
      "source-layer": "water_name",
      layout: { "text-field": LABEL_TEXT, "text-font": fonts.italic, "text-size": zoomLine(12, 10, 17, 16), "text-letter-spacing": 0.2, "text-max-width": 8 },
      paint: { "text-color": LABEL_WATER, "text-halo-color": HALO, "text-halo-width": 1.6 },
    } as unknown as LayerSpecification,
    {
      id: "pg-place",
      type: "symbol",
      source,
      "source-layer": "place",
      minzoom: 12,
      filter: isClass("suburb", "quarter", "neighbourhood", "city_block"),
      layout: { "text-field": LABEL_TEXT, "text-font": fonts.bold, "text-size": zoomLine(12, 10, 16, 15), "text-letter-spacing": 0.12, "text-max-width": 6 },
      paint: { "text-color": "#5d7a92", "text-opacity": 0.75, "text-halo-color": HALO, "text-halo-width": 1.4 },
    } as unknown as LayerSpecification,
  ];
}

/** The tactical style for a standard style: its vector source and glyph server, with the theme's layers. */
export function buildTacticalStyle(base: StyleSpecification): StyleSpecification {
  if (!base.glyphs) throw new Error("the base style has no glyph server for labels");
  const { id, source } = findVectorSource(base);
  return { version: 8, name: "pulsegrid-tactical", sources: { [id]: source }, glyphs: base.glyphs, layers: tacticalLayers(id, pickFonts(base)) };
}

export const BLANK_STYLE: StyleSpecification = { version: 8, sources: {}, layers: [{ id: "blank", type: "background", paint: { "background-color": PALETTE.background } }] };
