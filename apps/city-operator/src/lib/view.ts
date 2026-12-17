import type { LngLatBoundsLike } from "maplibre-gl";

/** The camera of the sandbox: locked to central Shanghai, flat, and zoomed within a street-to-district range. */

/** The trial city's box (WGS 84), west/south to east/north; the same box the city pack is built from. */
export const CITY_BOUNDS = { south: 31.192, north: 31.26, west: 121.43, east: 121.522 };

export const MAP_BOUNDS: LngLatBoundsLike = [
  [CITY_BOUNDS.west, CITY_BOUNDS.south],
  [CITY_BOUNDS.east, CITY_BOUNDS.north],
];

const MARGIN = 0.012;
/** How far the map may be dragged: the city box plus a margin, so the edge cells are never stuck against the frame. */
export const PAN_BOUNDS: LngLatBoundsLike = [
  [CITY_BOUNDS.west - MARGIN, CITY_BOUNDS.south - MARGIN],
  [CITY_BOUNDS.east + MARGIN, CITY_BOUNDS.north + MARGIN],
];

export const MAP_MIN_ZOOM = 11.5;
export const MAP_MAX_ZOOM = 16;
