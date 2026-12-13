export interface LatLng {
  lat: number;
  lng: number;
}

/** The mean Earth radius in kilometres (IUGG). */
export const EARTH_RADIUS_KM = 6371.0088;

function check(point: LatLng, name: string): void {
  if (!Number.isFinite(point.lat) || !Number.isFinite(point.lng) || point.lat < -90 || point.lat > 90) {
    throw new RangeError(`${name} is not a valid position: lat ${point.lat}, lng ${point.lng}`);
  }
}

const radians = (degrees: number) => (degrees * Math.PI) / 180;

/**
 * Great-circle (straight-line) distance between two positions in kilometres, by the haversine formula. It is a
 * distance over the Earth's surface, not a route, a travel time or a statement about which airports serve a city.
 * Longitudes may be any finite number (they wrap); a latitude outside -90..90 or a non-finite value throws.
 */
export function haversineKm(a: LatLng, b: LatLng): number {
  check(a, "a");
  check(b, "b");
  const dLat = radians(b.lat - a.lat);
  const dLng = radians(b.lng - a.lng);
  const h = Math.sin(dLat / 2) ** 2 + Math.cos(radians(a.lat)) * Math.cos(radians(b.lat)) * Math.sin(dLng / 2) ** 2;
  return 2 * EARTH_RADIUS_KM * Math.asin(Math.min(1, Math.sqrt(h)));
}
