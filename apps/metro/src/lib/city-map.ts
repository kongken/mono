// The pure part of the optional geographic city map (docs/metro/features.md): where it looks and what is said
// about it. No MapLibre here, so the page's own bundle and the unit tests never load it; the component that does
// is components/map/CityMap.tsx, loaded only when the build has a style address and the reader opens the map.

/** The first view: the city and its inner suburbs. */
export const MAP_INITIAL_ZOOM = 10;
/** The farthest out: the region around the city. */
export const MAP_MIN_ZOOM = 4;
/** Close enough to read the streets around a station. */
export const MAP_MAX_ZOOM = 16;
/** Padding around the network when the map fits it: enough that a line at the edge is not cut in half. */
export const MAP_FIT_PADDING = 32;

export type CityPosition = { latitude: number; longitude: number };

/** Where the city's map is centred, or null when the catalogue has no usable position: then there is no map. */
export function cityPosition(city: { latitudeDeg?: number; longitudeDeg?: number }): CityPosition | null {
  const { latitudeDeg: latitude, longitudeDeg: longitude } = city;
  if (latitude === undefined || longitude === undefined) return null;
  if (!Number.isFinite(latitude) || !Number.isFinite(longitude) || Math.abs(latitude) > 90 || Math.abs(longitude) > 180) return null;
  return { latitude, longitude };
}

/** The accessible name of the map. */
export const mapAriaLabel = (cityName: string) => `${cityName}地理底图`;

/** Said under the map in every state: what it shows and what it does not. */
export const MAP_NOTE = "这是城市的地理底图，不含本站的线路与乘坐记录；图上的轨道与站点来自 OpenStreetMap，可能与线路目录不同。";

/** Keyboard help, read out with the map's name. */
export const MAP_KEYBOARD_HELP = "地图可以用键盘操作：先聚焦地图，方向键平移，加号和减号缩放。页面上的线路列表不依赖地图。";

/** The map's built-in text, in Chinese: its accessible name and the hints shown when a gesture is held back. */
export function mapLocale(cityName: string): Record<string, string> {
  return {
    "Map.Title": mapAriaLabel(cityName),
    "CooperativeGesturesHandler.WindowsHelpText": "按住 Ctrl 并滚动来缩放地图",
    "CooperativeGesturesHandler.MacHelpText": "按住 ⌘ 并滚动来缩放地图",
    "CooperativeGesturesHandler.MobileHelpText": "用两根手指移动地图",
  };
}

/**
 * Whether this build can draw the network: a package address and the map style it is drawn on. The two are checked
 * together because a build names the package only to draw it, and vite.config.ts refuses the combination otherwise.
 */
export const geoOverlayConfigured = () => __METRO_GEO_BASE_URL__ !== "" && __METRO_MAP_STYLE_URL__ !== "";

/** The layer ids of the overlay, named here so a test can find them without guessing. */
export const GEO_LAYERS = {
  /**
   * The casing under a highlighted line: a light edge that keeps a pale colour readable on a pale base map. One per
   * band that can hold a highlighted line, each directly beneath its own band.
   */
  casing: {
    base: "metro-geo-line-casing-base",
    focus: "metro-geo-line-casing-focus",
    ridden: "metro-geo-line-casing-ridden",
  },
  /** One layer per band of the drawing; the bands are stacked in this order. */
  lines: {
    unknown: "metro-geo-line-unknown",
    muted: "metro-geo-line-muted",
    base: "metro-geo-line-base",
    focus: "metro-geo-line-focus-band",
    ridden: "metro-geo-line-ridden",
  },
  /** The halo of the line a reader points at or has selected. */
  focus: "metro-geo-line-focus",
  /** An invisible, wider copy of the network: what a pointer hits, so a line can be picked without aiming at 2 px. */
  hit: "metro-geo-line-hit",
  stationDot: "metro-geo-station",
  stationLabel: "metro-geo-station-label",
} as const;

/** The sources of the overlay: the whole network, and the one line a reader is pointing at or has selected. */
export const GEO_SOURCES = {
  city: "metro-geo-city",
  focus: "metro-geo-focus",
} as const;
