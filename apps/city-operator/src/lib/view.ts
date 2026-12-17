import type { LngLatBoundsLike } from "maplibre-gl";

/** The camera of the sandbox: locked to the box of the city being played, flat, and zoomed within a street-to-district range. */

/** A city's box (WGS 84): the box its pack was built from, `info.bounds` of the generated module. */
export interface CityBox {
  south: number;
  north: number;
  west: number;
  east: number;
}

/** The camera opens on the city box. */
export const mapBounds = (box: CityBox): LngLatBoundsLike => [
  [box.west, box.south],
  [box.east, box.north],
];

const MARGIN = 0.012;
/** How far the map may be dragged: the city box plus a margin, so the edge cells are never stuck against the frame. */
export const panBounds = (box: CityBox): LngLatBoundsLike => [
  [box.west - MARGIN, box.south - MARGIN],
  [box.east + MARGIN, box.north + MARGIN],
];

export const MAP_MIN_ZOOM = 11.5;
export const MAP_MAX_ZOOM = 16;
