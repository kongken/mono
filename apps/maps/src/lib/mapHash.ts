/**
 * The shareable view: `#map=zoom/lat/lng` (the same shape tiny-maps and OpenStreetMap use).
 * Parsing is strict on purpose: anything that is not three plain decimal numbers inside the
 * ranges below is "no view", and the caller falls back to DEFAULT_VIEW instead of guessing.
 */
export type MapView = { zoom: number; lat: number; lng: number };

export const MIN_ZOOM = 0;
export const MAX_ZOOM = 22;
/** Web Mercator cannot show the poles; latitudes beyond this are not a place on the map. */
export const MAX_LATITUDE = 85.0511;

/** Shown when the link is missing or invalid: East Asia, where the country outlines read well. */
export const DEFAULT_VIEW: MapView = { zoom: 3.5, lat: 30, lng: 105 };

const PLAIN_DECIMAL = /^-?\d+(?:\.\d+)?$/;

function plainNumber(text: string | undefined): number | null {
  if (text === undefined || !PLAIN_DECIMAL.test(text)) return null;
  const value = Number(text);
  return Number.isFinite(value) ? value : null;
}

/** The `map` value of a location hash (`#map=…`, possibly next to other `&`-separated parameters). */
function mapParameter(hash: string): string | null {
  const body = hash.startsWith("#") ? hash.slice(1) : hash;
  for (const part of body.split("&")) {
    if (part.startsWith("map=")) return part.slice("map=".length);
  }
  return null;
}

/** The view a hash names, or null when it is missing or invalid. */
export function parseMapHash(hash: string): MapView | null {
  const value = mapParameter(hash);
  if (value === null) return null;
  const parts = value.split("/");
  if (parts.length !== 3) return null;
  const zoom = plainNumber(parts[0]);
  const lat = plainNumber(parts[1]);
  const lng = plainNumber(parts[2]);
  if (zoom === null || lat === null || lng === null) return null;
  if (zoom < MIN_ZOOM || zoom > MAX_ZOOM) return null;
  if (Math.abs(lat) > MAX_LATITUDE) return null;
  if (lng < -180 || lng > 180) return null;
  return { zoom, lat, lng };
}

/** The view for a hash, falling back to the default one for a missing or invalid hash. */
export function viewFromHash(hash: string): MapView {
  return parseMapHash(hash) ?? DEFAULT_VIEW;
}

/** Longitude brought into [-180, 180). */
export function wrapLongitude(lng: number): number {
  return ((((lng + 180) % 360) + 360) % 360) - 180;
}

/** Decimals that name a place to about a pixel at this zoom (never fewer than 2, never more than 7). */
function coordinateDecimals(zoom: number): number {
  const degreesPerPixel = 360 / (256 * 2 ** zoom);
  return Math.min(7, Math.max(2, Math.ceil(-Math.log10(degreesPerPixel))));
}

/** Fixed-point text without a "-0" for tiny negative values. */
function fixed(value: number, decimals: number): string {
  const text = value.toFixed(decimals);
  return Number(text) === 0 ? (0).toFixed(decimals) : text;
}

/** `#map=zoom/lat/lng` for a view, with a longitude folded into range and precision that follows the zoom. */
export function formatMapHash(view: MapView): string {
  const zoom = Math.min(MAX_ZOOM, Math.max(MIN_ZOOM, view.zoom));
  const lat = Math.min(MAX_LATITUDE, Math.max(-MAX_LATITUDE, view.lat));
  const decimals = coordinateDecimals(zoom);
  return `#map=${fixed(zoom, 2)}/${fixed(lat, decimals)}/${fixed(wrapLongitude(view.lng), decimals)}`;
}

/** Whether two views are the same place at the precision a hash can carry. */
export function sameView(a: MapView, b: MapView): boolean {
  return formatMapHash(a) === formatMapHash(b);
}

/** `lat, lng` in decimal degrees, the form other map tools accept when pasted. */
export function formatLatLng(lat: number, lng: number): string {
  return `${fixed(lat, 5)}, ${fixed(wrapLongitude(lng), 5)}`;
}
