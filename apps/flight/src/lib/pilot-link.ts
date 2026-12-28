import type { Airport } from "./airport.ts";
import { isClosed, isSourceId, type DirectoryAirport } from "./directory.ts";

// The one reliable link between the global directory's record and the 20-station pilot's own page. The two sources
// are independent snapshots with their own codes: IATA and ICAO codes can be missing, shared, or reused, and the
// names are free text. The only key both sides publish that identifies the same airport is the upstream
// (OurAirports) source id: `DirectoryAirport.sourceId` and `Airport.sourceId` are that same number, and the pilot
// catalogue is validated at import time to have it non-empty and unique. Everything here matches on that id alone.

/** Where a directory record's pilot page is, when the two catalogues hold the same airport. */
export interface PilotLink {
  /** The pilot airport's IATA code: the address of its page (`/?airport=<IATA>`). */
  iataCode: string;
  /** The pilot record itself (its reviewed zone, position and source are the page's). */
  airport: Airport;
}

/** True when this directory record can be linked at all: it is not closed and its source id is canonical. */
function linkable(record: DirectoryAirport): boolean {
  return !isClosed(record) && isSourceId(record.sourceId);
}

/**
 * The pilot page for one directory record, or null. Matching is exact and on the source id only: a record whose id
 * is not canonical, a closed record, an id the pilot index does not hold, or a pilot record without an IATA code
 * (there is no page to open) all answer null. Names and shared codes are never consulted.
 */
export function pilotLinkFor(record: DirectoryAirport, pilotBySourceId: ReadonlyMap<string, Airport>): PilotLink | null {
  if (!linkable(record)) return null;
  const pilot = pilotBySourceId.get(record.sourceId);
  if (!pilot || !pilot.iataCode) return null;
  return { iataCode: pilot.iataCode, airport: pilot };
}

/** Indexes pilot airports by their source id, dropping any record whose id is not canonical (or empty). */
export function indexPilots(airports: readonly Airport[]): Map<string, Airport> {
  const index = new Map<string, Airport>();
  for (const airport of airports) {
    if (!isSourceId(airport.sourceId)) continue;
    if (!index.has(airport.sourceId)) index.set(airport.sourceId, airport);
  }
  return index;
}

/**
 * The one detail lookup allowed when the pilot list came back truncated (the pilot is 20 stations, so this cannot
 * happen today; it is the honest fallback for the day it is not). The answer is accepted only when it is the very
 * same record: its source id must equal the directory record's, which is checked again here, not assumed.
 */
export function pilotLinkFromLookup(record: DirectoryAirport, answer: Airport): PilotLink | null {
  if (!linkable(record)) return null;
  if (answer.sourceId !== record.sourceId) return null;
  if (!answer.iataCode) return null;
  return { iataCode: answer.iataCode, airport: answer };
}
