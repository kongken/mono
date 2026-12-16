import { wrapLongitude } from "./mapHash.ts";
import type { Pin } from "./pinHash.ts";

/**
 * Distance measuring: the straight-line distance over the Earth's surface between points the visitor chose, as a
 * bird would fly it. It is not a route, a road distance or a travel time. The Earth is taken as a sphere of the mean
 * radius (IUGG), so a result can differ from a calculation on the WGS 84 ellipsoid by a few tenths of a percent.
 */

/** The mean Earth radius in metres (IUGG), the same one `packages/map-core` uses for its haversine distance. */
export const EARTH_RADIUS_M = 6371008.8;

/** A measurement this long is refused, so a stray key or tap cannot grow the panel without end. */
export const MAX_POINTS = 50;

/** A segment is drawn as a great circle cut into pieces about this long (degrees of arc). */
const STEP_DEGREES = 2;
/** At most this many pieces per segment, however long it is. */
const MAX_STEPS = 180;

const radians = (degrees: number) => (degrees * Math.PI) / 180;
const degrees = (radiansValue: number) => (radiansValue * 180) / Math.PI;

/**
 * The distance in metres between two points along the great circle. Longitudes are compared modulo 360, so the
 * shorter way round is always taken: 179.9° E and 179.9° W are a short step apart, not nearly the whole world.
 */
export function distanceMeters(a: Pin, b: Pin): number {
  const dLat = radians(b.lat - a.lat);
  const dLng = radians(wrapLongitude(b.lng - a.lng));
  const h = Math.sin(dLat / 2) ** 2 + Math.cos(radians(a.lat)) * Math.cos(radians(b.lat)) * Math.sin(dLng / 2) ** 2;
  return 2 * EARTH_RADIUS_M * Math.asin(Math.min(1, Math.sqrt(h)));
}

export type Leg = {
  /** The length of this segment alone. */
  meters: number;
  /** From the first point to the end of this segment. */
  cumulativeMeters: number;
};

/** Each segment between consecutive points with its own length and the running total, and the total. */
export function measurePath(points: readonly Pin[]): { legs: Leg[]; totalMeters: number } {
  const legs: Leg[] = [];
  let total = 0;
  for (let i = 1; i < points.length; i++) {
    const meters = distanceMeters(points[i - 1]!, points[i]!);
    total += meters;
    legs.push({ meters, cumulativeMeters: total });
  }
  return { legs, totalMeters: total };
}

/**
 * Metres below one kilometre ("850 米"), kilometres from there ("12.35 公里"). The unit is chosen after rounding,
 * so 999.6 m reads "1.00 公里" and never "1000 米".
 */
export function formatDistance(meters: number): string {
  const whole = Math.round(meters);
  if (whole < 1000) return `${whole} 米`;
  return `${(meters / 1000).toFixed(2)} 公里`;
}

type Vector = [number, number, number];

function toVector(point: Pin): Vector {
  const lat = radians(point.lat);
  const lng = radians(point.lng);
  return [Math.cos(lat) * Math.cos(lng), Math.cos(lat) * Math.sin(lng), Math.sin(lat)];
}

function fromVector([x, y, z]: Vector): [number, number] {
  return [degrees(Math.atan2(y, x)), degrees(Math.atan2(z, Math.hypot(x, y)))];
}

/** Positions along the great circle from `a` to `b` (both ends included) as `[lng, lat]`, longitudes folded into ±180. */
function greatCircle(a: Pin, b: Pin): [number, number][] {
  const from = toVector(a);
  const to = toVector(b);
  const dot = Math.min(1, Math.max(-1, from[0] * to[0] + from[1] * to[1] + from[2] * to[2]));
  const angle = Math.acos(dot);
  const sine = Math.sin(angle);
  // The same point twice, or points opposite each other (every great circle joins those): a straight piece will do.
  if (angle < 1e-9 || sine < 1e-9) return [[a.lng, a.lat], [b.lng, b.lat]];
  const steps = Math.min(MAX_STEPS, Math.max(1, Math.ceil(degrees(angle) / STEP_DEGREES)));
  const out: [number, number][] = [[a.lng, a.lat]];
  for (let i = 1; i < steps; i++) {
    const t = i / steps;
    const k1 = Math.sin((1 - t) * angle) / sine;
    const k2 = Math.sin(t * angle) / sine;
    out.push(fromVector([k1 * from[0] + k2 * to[0], k1 * from[1] + k2 * to[1], k1 * from[2] + k2 * to[2]]));
  }
  out.push([b.lng, b.lat]);
  return out;
}

/**
 * The line to draw through the points, as `[lng, lat]`: every segment follows its great circle (the line a straight
 * measurement really is, which looks curved on a flat map), and longitudes are made continuous, so a segment that
 * crosses the 180° meridian carries on to 190° instead of jumping back to -170° and drawing across the whole map.
 * The map draws such longitudes in its next copy of the world.
 */
export function pathCoordinates(points: readonly Pin[]): [number, number][] {
  if (points.length === 0) return [];
  const out: [number, number][] = [[points[0]!.lng, points[0]!.lat]];
  for (let i = 1; i < points.length; i++) {
    const piece = greatCircle(points[i - 1]!, points[i]!);
    // The first position of a piece is where the line already is; carry on from the second.
    for (let j = 1; j < piece.length; j++) {
      const [lng, lat] = piece[j]!;
      const previous = out[out.length - 1]!;
      out.push([previous[0] + wrapLongitude(lng - previous[0]), lat]);
    }
  }
  return out;
}
