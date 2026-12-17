import { cellToBoundary } from "h3-js";
import { OWNER_COLOR, TYPE_COLOR, cellHeat, type HeatMode } from "./heat.ts";
import { TYPES } from "../engine/params.ts";
import type { City, GameState } from "../engine/types.ts";

/** GeoJSON the map draws: one polygon per active H3 cell, one point per shop. Pure data, no map in sight. */

type Polygon = { type: "Polygon"; coordinates: number[][][] };

const geometry = new WeakMap<City, Polygon[]>();

/** The hexagon outlines of a city as GeoJSON polygons ([lng, lat], closed), computed once per city. */
export function hexPolygons(city: City): Polygon[] {
  let cached = geometry.get(city);
  if (!cached) {
    cached = city.cells.map((cell) => {
      // GeoJSON order ([lng, lat]); h3-js already closes the ring.
      return { type: "Polygon" as const, coordinates: [cellToBoundary(cell.h3, true)] };
    });
    geometry.set(city, cached);
  }
  return cached;
}

export function hexCollection(city: City, state: GameState | null, mode: HeatMode, selected: number | null) {
  const polygons = hexPolygons(city);
  return {
    type: "FeatureCollection" as const,
    features: city.cells.map((cell, i) => {
      const heat = cellHeat(city, state, mode, i);
      return {
        type: "Feature" as const,
        id: i,
        geometry: polygons[i],
        properties: { h3: cell.h3, color: heat.color, alpha: heat.alpha, selected: selected === i ? 1 : 0 },
      };
    }),
  };
}

/** Offsets (in degrees) that spread the shops of a crowded cell around its centre so their markers do not overlap. */
const OFFSETS: readonly (readonly [number, number])[] = [
  [0.0009, -0.0011],
  [0.0009, 0.0011],
  [-0.0009, 0.0011],
  [-0.0009, -0.0011],
];

export function shopCollection(city: City, state: GameState | null) {
  const shops = state?.shops ?? [];
  const perCell = new Map<number, number>();
  for (const shop of shops) perCell.set(shop.cell, (perCell.get(shop.cell) ?? 0) + 1);
  const seen = new Map<number, number>();
  const features = shops.map((shop) => {
    const cell = city.cells[shop.cell];
    const k = seen.get(shop.cell) ?? 0;
    seen.set(shop.cell, k + 1);
    const [dLat, dLng] = perCell.get(shop.cell) === 1 ? [0, 0] : OFFSETS[k % OFFSETS.length];
    return {
      type: "Feature" as const,
      geometry: { type: "Point" as const, coordinates: [cell.lng + dLng, cell.lat + dLat] },
      properties: { id: shop.id, owner: shop.owner, type: shop.type, color: TYPE_COLOR[shop.type], ring: OWNER_COLOR[shop.owner] ?? "#ffffff", label: TYPES[shop.type].short },
    };
  });
  return { type: "FeatureCollection" as const, features };
}
