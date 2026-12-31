import type { City } from "@kongken/api-client/bff/metro/v1/catalog_pb";
import type { RiddenCity } from "@kongken/api-client/bff/metro/v1/rider_pb";
import { cityPosition, type CityPosition } from "./city-map.ts";

// The pure part of the footprint map (docs/metro/features.md): which cities of the catalogue a rider has been to,
// and where they are. No MapLibre here, as in city-map.ts; the map is components/map/FootprintMap.tsx.

export interface FootprintCity {
  slug: string;
  name: string;
  position: CityPosition;
  /** How many of its lines the rider has ridden, and their length together. */
  lines: number;
  lengthKm: number;
}

export interface Footprint {
  /** The cities ridden in, most lines first. */
  ridden: FootprintCity[];
  /** Where the catalogue's other cities are. */
  others: { slug: string; position: CityPosition }[];
  /** Cities ridden in that have no position in the catalogue, by name: they cannot be drawn and must be said. */
  unplaced: string[];
}

type Ridden = Pick<RiddenCity, "citySlug" | "cityName"> & { lines: readonly { lengthKm: number }[] };
type Located = Pick<City, "slug"> & { latitudeDeg?: number; longitudeDeg?: number };

/** Joins a rider's cities with the catalogue's positions. */
export function planFootprint(cities: readonly Ridden[], catalog: readonly Located[]): Footprint {
  const positions = new Map(catalog.map((city) => [city.slug, cityPosition(city)]));
  const ridden: FootprintCity[] = [];
  const unplaced: string[] = [];
  const seen = new Set<string>();
  for (const city of cities) {
    if (city.lines.length === 0) continue;
    seen.add(city.citySlug);
    const position = positions.get(city.citySlug);
    if (position) ridden.push({ slug: city.citySlug, name: city.cityName, position, lines: city.lines.length, lengthKm: city.lines.reduce((sum, line) => sum + line.lengthKm, 0) });
    else unplaced.push(city.cityName);
  }
  ridden.sort((a, b) => b.lines - a.lines || a.slug.localeCompare(b.slug));
  const others = [...positions].flatMap(([slug, position]) => (position && !seen.has(slug) ? [{ slug, position }] : []));
  return { ridden, others, unplaced };
}

/**
 * How wide a marker is, in pixels: it grows with the lines ridden, up to a size that still leaves the map readable,
 * and is never too small for the pointer in use.
 */
export const markerSize = (lines: number, coarse = false): number => Math.max(coarse ? 36 : 28, Math.min(48, 28 + 2 * lines));

/** Cities whose markers would lie over each other at a zoom, drawn as one; most are a group of one. */
export interface CityGroup {
  /** Most lines first; the first one is where the group is drawn. */
  cities: [FootprintCity, ...FootprintCity[]];
  lines: number;
}

/** Where a position is, in pixels, on MapLibre's world of 512 px tiles at a zoom. */
function pixel({ latitude, longitude }: CityPosition, zoom: number): [number, number] {
  const world = 512 * 2 ** zoom;
  const sin = Math.sin((latitude * Math.PI) / 180);
  return [((longitude + 180) / 360) * world, (0.5 - Math.log((1 + sin) / (1 - sin)) / (4 * Math.PI)) * world];
}

/**
 * Joins cities until no two markers overlap at this zoom. From the whole country the Yangtze and Pearl River deltas are
 * a dozen cities within one marker's width, where neither the numbers could be read nor the buttons pressed.
 */
export function groupCities(cities: readonly FootprintCity[], zoom: number, coarse = false): CityGroup[] {
  const groups: CityGroup[] = cities.map((city) => ({ cities: [city], lines: city.lines }));
  const overlap = (a: CityGroup, b: CityGroup) => {
    const [ax, ay] = pixel(a.cities[0].position, zoom);
    const [bx, by] = pixel(b.cities[0].position, zoom);
    return Math.hypot(ax - bx, ay - by) < (markerSize(a.lines, coarse) + markerSize(b.lines, coarse)) / 2;
  };
  // A joined marker is wider than its parts and may reach a neighbour they did not, so look again after every join.
  for (let i = 0; i < groups.length; i++) {
    for (let j = 0; j < groups.length; j++) {
      const [a, b] = [groups[i]!, groups[j]!];
      if (i === j || !overlap(a, b)) continue;
      const [into, from] = i < j ? [a, b] : [b, a];
      into.cities.push(...from.cities);
      into.lines += from.lines;
      groups.splice(Math.max(i, j), 1);
      i = -1;
      break;
    }
  }
  return groups;
}

/** The south-west and north-east corners around some cities. */
export function boundsOf(cities: readonly Pick<FootprintCity, "position">[]): [[number, number], [number, number]] | null {
  if (cities.length === 0) return null;
  const longitudes = cities.map((city) => city.position.longitude);
  const latitudes = cities.map((city) => city.position.latitude);
  return [[Math.min(...longitudes), Math.min(...latitudes)], [Math.max(...longitudes), Math.max(...latitudes)]];
}

/** The view before anything is known: the whole country, where the catalogue's cities are. */
export const FOOTPRINT_CENTER: CityPosition = { latitude: 33, longitude: 109 };
export const FOOTPRINT_INITIAL_ZOOM = 3;
export const FOOTPRINT_MIN_ZOOM = 2;
/** Close enough to tell neighbouring cities apart; the lines themselves are on the city's own map. */
export const FOOTPRINT_MAX_ZOOM = 10;
/** One city alone opens with its region around it, not at street level. */
export const FOOTPRINT_FIT_ZOOM = 7;
/** Room for a whole marker at the edge of the view and, at the top, for the bar that names a pressed city as well. */
export const FOOTPRINT_FIT_PADDING = { top: 88, right: 48, bottom: 48, left: 48 };

export const FOOTPRINT_LABEL = "城市足迹地图";
export const FOOTPRINT_NOTE = "绿色圆点是坐过的城市，数字是坐过的线路数；离得太近的城市合成一个带光环的圆点，按下会放大。灰色小点是线路目录里的其他城市。圆点画在城市中心，不是车站的位置；底图来自 OpenStreetMap。";
