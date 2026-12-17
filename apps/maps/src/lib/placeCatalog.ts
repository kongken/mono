import { CATALOG_INFO, PLACES } from "../data/places.generated.ts";
import { buildIndex, searchPlaces, type SearchResult } from "./placeSearch.ts";

export { CATALOG_INFO };

const index = buildIndex(PLACES);

/** Search the bundled catalogue of common cities and main airports. */
export function searchCatalog(query: string): SearchResult {
  return searchPlaces(index, query);
}
