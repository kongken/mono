import type { GeoJSONSource, GeoJSONSourceSpecification, Map as GlMap } from "maplibre-gl";
import {
  GEO_STATION_MIN_ZOOM,
  lineStyle,
  lineWidthAt,
  type GeoCity,
  type LineStyle,
  type LineTier,
  type PlannedLine,
} from "@kongken/map-core/geo-package";
import { GEO_LAYERS, GEO_SOURCES } from "@/lib/city-map";

/** The zoom from which a station is named. Its dot appears a step earlier, so the network reads before the text does. */
export const GEO_STATION_LABEL_MIN_ZOOM = 13;

/** One line as the overlay draws it: its geometry and the paint the catalog and the ride set decided. */
export interface PaintedLine {
  code: string;
  tier: LineTier;
  style: LineStyle;
  segments: [number, number][][];
}

export interface PaintedStation {
  name: string;
  position: [number, number];
}

/** Everything the overlay draws, computed from the package, the catalog and the reader's records. */
export interface PaintedCity {
  lines: PaintedLine[];
  stations: PaintedStation[];
}

type Properties = Record<string, string | number | boolean>;
interface Feature {
  type: "Feature";
  properties: Properties;
  geometry: { type: "MultiLineString" | "Point"; coordinates: unknown };
}
interface Collection {
  type: "FeatureCollection";
  features: Feature[];
}

/**
 * Turns a city document into the features the map draws: one MultiLineString per line, painted with the catalog's
 * colour and the reader's state, then the stations. A code the catalog does not have is painted neutral grey, and a
 * line the page's filter hides is painted faintly — both stay visible, because the map is a picture of the network,
 * not of the filter.
 */
export function paintCity(city: GeoCity, plan: readonly PlannedLine[], colorOf: (code: string) => string | undefined, hasRideSet: boolean): PaintedCity {
  const byCode = new Map(city.lines.map((line) => [line.code, line]));
  const painted: PaintedLine[] = [];
  const seen = new Set<string>();
  for (const planned of plan) {
    const geometry = byCode.get(planned.code);
    if (!geometry) continue;
    seen.add(planned.code);
    painted.push({ code: planned.code, tier: planned.tier, style: lineStyle(colorOf(planned.code) ?? "", { tier: planned.tier, hasRideSet }), segments: geometry.segments });
  }
  // A document feature the plan did not mention cannot happen (the plan is built from the document's codes); if one
  // ever did, it is geometry the catalog cannot name and is drawn as such rather than dropped silently.
  for (const geometry of city.lines) {
    if (seen.has(geometry.code)) continue;
    painted.push({ code: geometry.code, tier: "unknown", style: lineStyle("", { tier: "unknown", hasRideSet }), segments: geometry.segments });
  }
  return { lines: painted, stations: city.stations.map((s) => ({ name: s.name, position: s.position })) };
}

/** The whole network as one collection, so one source update repaints every band. */
export function cityCollection(painted: PaintedCity): Collection {
  const features: Feature[] = painted.lines.map((line) => ({
    type: "Feature",
    properties: {
      kind: "line",
      code: line.code,
      tier: line.tier,
      color: line.style.color,
      opacity: line.style.opacity,
      width: line.style.width,
      highlighted: line.style.highlighted,
    },
    geometry: { type: "MultiLineString", coordinates: line.segments },
  }));
  for (const station of painted.stations) {
    features.push({ type: "Feature", properties: { kind: "station", name: station.name }, geometry: { type: "Point", coordinates: station.position } });
  }
  return { type: "FeatureCollection", features };
}

/** A line's own geometry, for the halo of the line a reader points at or has selected. */
export function lineCollection(line: PaintedLine): Collection {
  return {
    type: "FeatureCollection",
    features: [{ type: "Feature", properties: { code: line.code, color: line.style.color }, geometry: { type: "MultiLineString", coordinates: line.segments } }],
  };
}

const EMPTY: Collection = { type: "FeatureCollection", features: [] };

/** How much wider than its line a casing is, in pixels: about one on each side. */
const CASING_EXTRA = 2.2;

/**
 * A line's width: the feature's own, scaled by {@link lineWidthAt}, plus `extra` pixels. MapLibre reads the zoom only
 * as the input of an outermost `interpolate` or `step`, so the arithmetic belongs inside each stop. Written the other
 * way round (`["*", ["get", "width"], ["interpolate", …]]`) the whole layer is refused, and all that says so is an
 * `error` event.
 */
function lineWidth(extra = 0) {
  const stops = [4, 7, 10, 12, 14, 16].flatMap((zoom) => {
    const width = ["*", ["get", "width"], lineWidthAt(zoom)];
    return [zoom, extra === 0 ? width : ["+", width, extra]];
  });
  return ["interpolate", ["linear"], ["zoom"], ...stops] as unknown as number;
}

const isTier = (tier: LineTier) => ["==", ["get", "tier"], tier] as unknown as never;
const isKind = (kind: string) => ["==", ["get", "kind"], kind] as unknown as never;

/**
 * The layers in the order they are stacked, bottom first. A line the catalog does not have is at the very bottom,
 * then the ones the page's filter hides, then the rest of the network, then the ridden lines: an overlap between a
 * ridden line and an unridden one (Beijing 1 and Batong, Shenzhen 2 and 8, Suzhou 3 and 11) therefore always shows
 * the ridden one, because a map has no per-feature z-index, only the order its layers were added in.
 */
export const GEO_LINE_ORDER: readonly LineTier[] = ["unknown", "muted", "base", "focus", "ridden"];

/**
 * Adds the overlay's sources and layers to a map whose style has loaded. Nothing is drawn yet: the source starts
 * empty and {@link paintGeoOverlay} fills it, so the layers keep their stacking order for the life of the map and a
 * change of ride state only repaints.
 */
export function installGeoOverlay(map: GlMap, options: { labels?: boolean } = {}): void {
  if (map.getSource(GEO_SOURCES.city)) return;
  map.addSource(GEO_SOURCES.city, { type: "geojson", data: EMPTY as unknown as GeoJSONSourceSpecification["data"] });
  map.addSource(GEO_SOURCES.focus, { type: "geojson", data: EMPTY as unknown as GeoJSONSourceSpecification["data"] });

  for (const tier of GEO_LINE_ORDER) {
    // A white casing keeps a pale catalog colour readable on a pale base map. Each band has its own, directly beneath
    // its lines: one casing for the whole network would lie over the highlighted lines of every band below it.
    const casing = (GEO_LAYERS.casing as Partial<Record<LineTier, string>>)[tier];
    if (casing) {
      map.addLayer({
        id: casing,
        type: "line",
        source: GEO_SOURCES.city,
        filter: ["all", isTier(tier), ["==", ["get", "highlighted"], true]] as unknown as never,
        layout: { "line-cap": "round", "line-join": "round" },
        paint: { "line-color": "#ffffff", "line-opacity": 0.8, "line-width": lineWidth(CASING_EXTRA) },
      });
    }
    map.addLayer({
      id: GEO_LAYERS.lines[tier],
      type: "line",
      source: GEO_SOURCES.city,
      filter: isTier(tier),
      layout: { "line-cap": "round", "line-join": "round" },
      paint: { "line-color": ["get", "color"], "line-opacity": ["get", "opacity"], "line-width": lineWidth() },
    });
  }
  // The halo of the line a reader points at or has selected, above every band but under the stations.
  map.addLayer({
    id: GEO_LAYERS.focus,
    type: "line",
    source: GEO_SOURCES.focus,
    layout: { "line-cap": "round", "line-join": "round" },
    paint: { "line-color": ["get", "color"], "line-opacity": 0.28, "line-width": 13 },
  });
  // A transparent, wider copy of the network: what a pointer actually hits, so a line can be picked without aiming
  // at a 2-pixel stroke. It paints nothing and is only there to be queried.
  map.addLayer({
    id: GEO_LAYERS.hit,
    type: "line",
    source: GEO_SOURCES.city,
    filter: isKind("line"),
    layout: { "line-cap": "round", "line-join": "round" },
    paint: { "line-color": "#000000", "line-opacity": 0, "line-width": 16 },
  });

  map.addLayer({
    id: GEO_LAYERS.stationDot,
    type: "circle",
    source: GEO_SOURCES.city,
    minzoom: GEO_STATION_MIN_ZOOM,
    filter: isKind("station"),
    paint: {
      "circle-radius": ["interpolate", ["linear"], ["zoom"], 12, 2.2, 14, 3.2, 16, 4.6] as unknown as number,
      "circle-color": "#012d1d",
      "circle-stroke-color": "#ffffff",
      "circle-stroke-width": 1.1,
    },
  });
  // Station names are text, so they need the style's glyphs. A style without them (a minimal or test style) gets
  // dots only, instead of a stream of failed font requests.
  if (options.labels !== false && map.getStyle()?.glyphs) {
    map.addLayer({
      id: GEO_LAYERS.stationLabel,
      type: "symbol",
      source: GEO_SOURCES.city,
      minzoom: GEO_STATION_LABEL_MIN_ZOOM,
      filter: isKind("station"),
      layout: {
        "text-field": ["get", "name"] as unknown as string,
        "text-size": ["interpolate", ["linear"], ["zoom"], 13, 10, 16, 13] as unknown as number,
        "text-font": ["Noto Sans Regular"] as unknown as string[],
        "text-anchor": "top",
        "text-offset": [0, 0.35],
        "text-padding": 2,
      },
      paint: { "text-color": "#121c2a", "text-halo-color": "#ffffff", "text-halo-width": 1.3 },
    });
  }
}

/** Replaces what the overlay draws, and with it every band. */
export function paintGeoOverlay(map: GlMap, painted: PaintedCity): void {
  (map.getSource(GEO_SOURCES.city) as GeoJSONSource | undefined)?.setData(cityCollection(painted) as unknown as GeoJSONSourceSpecification["data"]);
}

/** Draws (or clears) the halo of the line a reader points at or has selected. */
export function focusGeoLine(map: GlMap, line: PaintedLine | null | undefined): void {
  (map.getSource(GEO_SOURCES.focus) as GeoJSONSource | undefined)?.setData((line ? lineCollection(line) : EMPTY) as unknown as GeoJSONSourceSpecification["data"]);
}

/** Whether the overlay's layers are on the map: a style reload would take them with it. */
export const geoOverlayInstalled = (map: GlMap): boolean => Boolean(map.getSource(GEO_SOURCES.city));

/** The code of the line under a pointer, from the hit layer's features, or null when the pointer is on bare map. */
export function lineCodeAt(map: GlMap, point: { x: number; y: number }): string | null {
  if (!map.getLayer(GEO_LAYERS.hit)) return null;
  const [feature] = map.queryRenderedFeatures([point.x, point.y], { layers: [GEO_LAYERS.hit] });
  const code = feature?.properties?.code;
  return typeof code === "string" && code !== "" ? code : null;
}

