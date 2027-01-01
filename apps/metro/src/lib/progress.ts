import type { RiddenCity } from "@kongken/api-client/bff/metro/v1/rider_pb";
import { LineStatus } from "@kongken/api-client/bff/metro/v1/catalog_pb";

type Ridden = Pick<RiddenCity, "citySlug"> & { lines: readonly { status: LineStatus }[] };

/**
 * How many of each city's operating lines a rider has ridden, by slug; a city with none is left out. Only operating
 * lines count, as on the city's own page: the number is set against the city's operating lines, and a record of a
 * line that has closed since is history, not progress.
 */
export function riddenByCity(cities: readonly Ridden[]): Map<string, number> {
  const counts = new Map<string, number>();
  for (const city of cities) {
    const n = city.lines.filter((line) => line.status === LineStatus.OPERATING).length;
    if (n > 0) counts.set(city.citySlug, n);
  }
  return counts;
}
