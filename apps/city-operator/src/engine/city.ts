import { DIMENSIONS, NO_AREAS, SHOP_TYPES, type City, type CityCell, type EventAreas, type ShopType } from "./types.ts";
import { TYPES } from "./params.ts";

/**
 * The static city pack written by `scripts/build-h3-city.mjs`, as it is stored: compact rows, so the whole pack
 * stays a few hundred kilobytes. `decodeCity` turns it into the objects the engine works with.
 *
 * Row: [h3, district, lat, lng, rent, population, traffic, commercial, office, tourism,
 *       subway, bus, office, retail, food, attractions, hotels, parks, residential, water, neighbors]
 */
export type PackRow = readonly [
  h3: string,
  district: number,
  lat: number,
  lng: number,
  rent: number,
  population: number,
  traffic: number,
  commercial: number,
  office: number,
  tourism: number,
  subway: number,
  bus: number,
  officeBuildings: number,
  retail: number,
  food: number,
  attractions: number,
  hotels: number,
  parks: number,
  residential: number,
  water: number,
  neighbors: readonly number[],
];

export interface CityPack {
  id: string;
  name: string;
  resolution: number;
  districts: readonly string[];
  rows: readonly PackRow[];
}

export interface CityOptions {
  /** Where the place-bound events happen; a pack alone (a made-up test city) has none, and those events then touch nothing. */
  areas?: EventAreas;
  /** The demand multiplier of the city (see `City.demand`); 1 when not given. */
  demand?: number;
}

export function decodeCity(pack: CityPack, { areas = NO_AREAS, demand = 1 }: CityOptions = {}): City {
  const cells: CityCell[] = pack.rows.map((r) => ({
    h3: r[0],
    district: r[1],
    lat: r[2],
    lng: r[3],
    rent: r[4],
    scores: { population: r[5], traffic: r[6], commercial: r[7], office: r[8], tourism: r[9] },
    features: { subway: r[10], bus: r[11], office: r[12], retail: r[13], food: r[14], attractions: r[15], hotels: r[16], parks: r[17], residential: r[18], water: r[19] },
    neighbors: [...r[20]],
  }));
  const indexOf = new Map<string, number>();
  cells.forEach((cell, i) => indexOf.set(cell.h3, i));
  const appeal = {} as Record<ShopType, Float64Array>;
  for (const type of SHOP_TYPES) appeal[type] = Float64Array.from(cells, (cell) => cellAppeal(cell, type));
  return { id: pack.id, name: pack.name, resolution: pack.resolution, districts: [...pack.districts], areas, demand, cells, indexOf, appeal };
}

/** The weighted score of a cell for a type, 0..1 (the weights of a type sum to 1). */
export function cellAppeal(cell: Pick<CityCell, "scores">, type: ShopType): number {
  const weights = TYPES[type].weights;
  let sum = 0;
  for (const dim of DIMENSIONS) sum += (weights[dim] ?? 0) * cell.scores[dim];
  return sum / 100;
}

/** The composite "overall potential" of a cell, 0..100: the best type's appeal blended with the average one. */
export function overallScore(cell: Pick<CityCell, "scores">): number {
  const appeals = SHOP_TYPES.map((t) => cellAppeal(cell, t));
  const best = Math.max(...appeals);
  const mean = appeals.reduce((a, b) => a + b, 0) / appeals.length;
  return Math.round((0.6 * best + 0.4 * mean) * 100);
}

/** Problems with the structure of a decoded city (empty when it is sound). Geometry checks need h3-js and are in the tests. */
export function structureIssues(city: City): string[] {
  const issues: string[] = [];
  const seen = new Set<string>();
  city.cells.forEach((cell, i) => {
    if (seen.has(cell.h3)) issues.push(`duplicate cell ${cell.h3}`);
    seen.add(cell.h3);
    if (cell.district < 0 || cell.district >= city.districts.length) issues.push(`${cell.h3}: district out of range`);
    for (const dim of DIMENSIONS) {
      const v = cell.scores[dim];
      if (!Number.isFinite(v) || v < 0 || v > 100) issues.push(`${cell.h3}: ${dim} score ${v} outside 0..100`);
    }
    if (!(cell.rent > 0)) issues.push(`${cell.h3}: rent must be positive`);
    if (new Set(cell.neighbors).size !== cell.neighbors.length) issues.push(`${cell.h3}: repeated neighbour`);
    for (const n of cell.neighbors) {
      if (n === i || n < 0 || n >= city.cells.length) issues.push(`${cell.h3}: bad neighbour ${n}`);
      else if (!city.cells[n].neighbors.includes(i)) issues.push(`${cell.h3}: neighbour ${city.cells[n].h3} is not symmetric`);
    }
    if (cell.neighbors.length > 6) issues.push(`${cell.h3}: more than six neighbours`);
  });
  return issues;
}
