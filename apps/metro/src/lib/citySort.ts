/** The fields the city list orders on; `City` satisfies it. */
export type SortableCity = {
  slug: string;
  name: string;
  lineCount: number;
  totalLengthKm: number;
};

/** How the city list is ordered; the first option is the default. */
export const citySorts = [
  { value: "km", label: "里程降序" },
  { value: "lines", label: "线路数降序" },
  { value: "name", label: "名称升序" },
] as const;
export type CitySort = typeof citySorts[number]["value"];

// Two decimals are the precision the catalogue stores, so a sum that picked up
// binary noise (36.9 + 64) compares equal to the same length written directly.
const cents = (c: SortableCity) => Math.round(c.totalLengthKm * 100);

const byName = (a: SortableCity, b: SortableCity) =>
  a.name.localeCompare(b.name, "zh-Hans-CN") || a.slug.localeCompare(b.slug);

/**
 * Returns a new list in the requested order. The default shows the longest
 * networks first; equal lengths fall back to more operating lines, then the
 * city name and slug, so the order is total and stable between reads.
 */
export function sortCities<T extends SortableCity>(cities: readonly T[], sort: CitySort = "km"): T[] {
  const compare = sort === "km"
    ? (a: T, b: T) => cents(b) - cents(a) || b.lineCount - a.lineCount || byName(a, b)
    : sort === "lines"
      ? (a: T, b: T) => b.lineCount - a.lineCount || cents(b) - cents(a) || byName(a, b)
      : (a: T, b: T) => byName(a, b);
  return [...cities].sort(compare);
}
