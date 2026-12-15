import { formatMapHash, MAX_LATITUDE, wrapLongitude, type MapView } from "./mapHash.ts";

/**
 * The shareable pin: `#map=zoom/lat/lng&pin=lat/lng`. The `pin` parameter sits next to `map` and never inside it,
 * so a link with a pin is still a valid `#map=…` link for anything that only reads the view (an older build, a
 * rollback), and a link without one is exactly what it always was. The two are read independently: a pin that
 * cannot be used never costs the view, and a missing or invalid view still falls back to the default one.
 *
 * Only a point the visitor picked is ever written here: a tap on the map, typed coordinates, or a pin that came
 * with the link they opened. The blue dot of the browser's own location is not a pick and never gets in.
 */
export type Pin = { lat: number; lng: number };

/** Decimals of a pin: about 0.1 m, finer than the map's own data or any phone's position is good for. */
const PIN_DECIMALS = 6;
const PLAIN_DECIMAL = /^-?\d+(?:\.\d+)?$/;

/** Rounded without ever becoming "-0". */
function round(value: number): number {
  const rounded = Number(value.toFixed(PIN_DECIMALS));
  return rounded === 0 ? 0 : rounded;
}

/**
 * The one canonical form of a pin: latitude kept inside what the map can show, longitude folded into [-180, 180),
 * both rounded to the precision a link carries. What is shown, shared and read back from a link is this value, so
 * a pin survives any number of trips through the address unchanged.
 */
export function snapPin(point: Pin): Pin {
  const lat = Math.min(MAX_LATITUDE, Math.max(-MAX_LATITUDE, point.lat));
  return { lat: round(lat), lng: round(wrapLongitude(round(point.lng))) };
}

/** The `lat/lng` text of a pin, with fixed decimals. */
export function formatPin(pin: Pin): string {
  const { lat, lng } = snapPin(pin);
  return `${lat.toFixed(PIN_DECIMALS)}/${lng.toFixed(PIN_DECIMALS)}`;
}

/** The value of one `&`-separated hash parameter, or null when the hash does not have it. */
function hashParameter(hash: string, name: string): string | null {
  const body = hash.startsWith("#") ? hash.slice(1) : hash;
  const prefix = `${name}=`;
  for (const part of body.split("&")) {
    if (part.startsWith(prefix)) return part.slice(prefix.length);
  }
  return null;
}

function plainNumber(text: string | undefined): number | null {
  if (text === undefined || !PLAIN_DECIMAL.test(text)) return null;
  const value = Number(text);
  return Number.isFinite(value) ? value : null;
}

/** The pin a hash names, or null when it has none or it is unusable (not two plain decimals inside the map's range). */
export function parsePinHash(hash: string): Pin | null {
  const value = hashParameter(hash, "pin");
  if (value === null) return null;
  const parts = value.split("/");
  if (parts.length !== 2) return null;
  const lat = plainNumber(parts[0]);
  const lng = plainNumber(parts[1]);
  if (lat === null || lng === null) return null;
  if (Math.abs(lat) > MAX_LATITUDE) return null;
  if (lng < -180 || lng > 180) return null;
  return snapPin({ lat, lng });
}

/** `#map=zoom/lat/lng`, followed by `&pin=lat/lng` while there is a pin. Without one it is exactly `formatMapHash`. */
export function formatShareHash(view: MapView, pin: Pin | null): string {
  const hash = formatMapHash(view);
  return pin ? `${hash}&pin=${formatPin(pin)}` : hash;
}
