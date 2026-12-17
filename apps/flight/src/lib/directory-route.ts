import { EMPTY_FILTERS, isSourceId, normalizeFilters, type DirectoryCodeField, type DirectoryFilters } from "./directory.ts";

// The directory's part of the address (the app keeps all state in the query string):
//   ?view=directory                         the first page of the default (passenger) scope
//   ?view=directory&q=tokyo&country=JP      conditions; they all apply together
//   ?view=directory&scope=all&type=closed   the explicit all-types scope
//   ?dir=4170                               one record, by its source id
// The page token is never in the address: it is bound to the snapshot and the query, and lives in memory.

export interface DirectoryRoute {
  /** A source id for a detail page, or "". */
  dir: string;
  filters: DirectoryFilters;
}

const FIELDS: DirectoryCodeField[] = ["any", "iata", "icao"];

/** The directory parts of an address, or null when it is not a directory address. */
export function parseDirectoryRoute(search: string): DirectoryRoute | null {
  const params = new URLSearchParams(search);
  // The other details win, exactly as they do for the airport and airline views.
  if (params.get("airport") || params.get("airline")) return null;
  const dir = params.get("dir") ?? "";
  if (params.get("view") !== "directory" && !dir) return null;
  const field = params.get("field") as DirectoryCodeField | null;
  return {
    dir: dir && isSourceId(dir) ? dir : dir ? "invalid" : "",
    filters: normalizeFilters({
      ...EMPTY_FILTERS,
      scope: params.get("scope") === "all" ? "all" : "passenger",
      q: params.get("q") ?? "",
      country: params.get("country") ?? "",
      region: params.get("region") ?? "",
      type: params.get("type") ?? "",
      code: params.get("code") ?? "",
      field: field && FIELDS.includes(field) ? field : "any",
    }),
  };
}

/** The query string of a directory address (without the leading `?`). */
export function directoryParams(route: DirectoryRoute): URLSearchParams {
  const params = new URLSearchParams();
  if (route.dir) {
    params.set("dir", route.dir);
    return params;
  }
  params.set("view", "directory");
  const f = route.filters;
  if (f.scope === "all") params.set("scope", "all");
  if (f.q) params.set("q", f.q);
  if (f.country) params.set("country", f.country);
  if (f.region) params.set("region", f.region);
  if (f.type) params.set("type", f.type);
  if (f.code) {
    params.set("code", f.code);
    if (f.field !== "any") params.set("field", f.field);
  }
  return params;
}
