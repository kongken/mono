import { EMPTY_FILTERS, hasAdvancedFilters, isSourceId, normalizeFilters, type DirectoryCodeField, type DirectoryFilters } from "./directory.ts";
import { classifyCode } from "./search.ts";

// The directory's part of the address (the app keeps all state in the query string):
//   ?q=tokyo&country=JP       conditions; they all apply together
//   ?scope=all&type=closed    the explicit all-types scope
//   ?scope=passenger&q=hong   a keyword although it is shaped like a code (see directoryParams)
//   ?dir=4170                 one record, by its source id
//   ?view=directory&q=tokyo   the shape older links use for the same conditions: read, never written
// The page token is never in the address: it is bound to the snapshot and the query, and lives in memory.
//
// A bare `?q=` is deliberately *not* a directory address: it is the one search box of the single airport entry, and
// whether the global directory or the 20-station pilot answers it is decided at run time (useDirectory). Only a
// parameter the pilot cannot honour (`dir`, `scope`, `country`, `region`, `type`, `code`) makes an address a
// directory one.

export interface DirectoryRoute {
  /** A source id for a detail page, or "". */
  dir: string;
  filters: DirectoryFilters;
}

const FIELDS: DirectoryCodeField[] = ["any", "iata", "icao"];
/** The parameters only the global directory understands. One of them, with a value, makes the address a directory one. */
const DIRECTORY_PARAMS = ["dir", "scope", "country", "region", "type", "code"] as const;

/** The directory parts of an address, or null when it names no directory condition. */
export function parseDirectoryRoute(search: string): DirectoryRoute | null {
  const params = new URLSearchParams(search);
  // The other details win, exactly as they do for the airport and airline views.
  if (params.get("airport") || params.get("airline")) return null;
  if (params.get("view") === "airlines") return null;
  const dir = params.get("dir") ?? "";
  const named = params.get("view") === "directory" || DIRECTORY_PARAMS.some((name) => (params.get(name) ?? "") !== "");
  if (!named) return null;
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

/**
 * The query string of a directory address (without the leading `?`). The older `view=directory` is never written.
 *
 * A bare `?q=` is the one box, where "hong" is a code first. A search for it by name or city therefore writes its
 * (default) scope out, which makes it a directory address whose `q` is the keyword condition and nothing else.
 */
export function directoryParams(route: DirectoryRoute): URLSearchParams {
  const params = new URLSearchParams();
  if (route.dir) {
    params.set("dir", route.dir);
    return params;
  }
  const f = route.filters;
  if (f.scope === "all" || (!hasAdvancedFilters(f) && classifyCode(f.q))) params.set("scope", f.scope);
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
