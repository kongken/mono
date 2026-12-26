import { useEffect, useState } from "react";
import type { Airport } from "./airport.ts";
import type { DirectoryAirport } from "./directory.ts";
import { indexPilots, pilotLinkFromLookup, pilotLinkFor, type PilotLink } from "./pilot-link.ts";
import type { AirportQuery } from "./query.ts";

/** What is known about the pilot catalogue so far: only ever a convenience, never a reason to hide a directory record. */
export interface PilotIndex {
  /** The pilot airports by source id; empty until (or unless) the pilot list answers. */
  bySourceId: ReadonlyMap<string, Airport>;
  /** The pilot list came back truncated: an id missing from the index may still be a pilot airport. */
  truncated: boolean;
}

const EMPTY: PilotIndex = { bySourceId: new Map(), truncated: false };

/**
 * Builds the pilot index once, for the lifetime of the page, and only when it is asked for: the directory view asks
 * on its first render (it is only mounted when the directory is open), so the airline pages, the pilot pages and a
 * page whose directory is closed never trigger it.
 *
 * Everything here is best effort and isolated: a pilot service that is down, times out or is not configured leaves
 * the index empty and shows nothing — no banner, no empty state, no effect on the directory's own results, paging or
 * details. A missing index only means a record shows no pilot link, which is always the honest default.
 */
export function usePilotIndex(query: AirportQuery | null, enabled: boolean): PilotIndex {
  const [index, setIndex] = useState<PilotIndex>(EMPTY);
  useEffect(() => {
    if (!enabled || !query) return;
    const controller = new AbortController();
    query
      // The pilot catalogue is 20 stations; 100 is the service's cap and leaves room to grow several times over.
      .listAirports({ query: "", limit: 100 }, controller.signal)
      .then(
        (list) => {
          if (!controller.signal.aborted) setIndex({ bySourceId: indexPilots(list.airports), truncated: list.truncated });
        },
        () => {
          if (!controller.signal.aborted) setIndex(EMPTY);
        },
      );
    return () => controller.abort();
  }, [query, enabled]);
  return index;
}

/**
 * The pilot page for one directory record from the index alone; null when it is not there. This is what result cards
 * use: no per-card request, so a list of 50 records never fans out into 50 pilot lookups.
 */
export function pilotLinkIn(index: PilotIndex, record: DirectoryAirport): PilotLink | null {
  return pilotLinkFor(record, index.bySourceId);
}

/**
 * The pilot page for one directory record on its own detail page, with the one fallback that is worth a request: a
 * record missing from an index that came back truncated (the pilot is 20 stations today, so this is for the day it
 * is not). The answer is accepted only when it is the very same record, checked again on the source id.
 */
export function usePilotLinkOnDetail(query: AirportQuery | null, index: PilotIndex, record: DirectoryAirport | null): PilotLink | null {
  const immediate = record ? pilotLinkFor(record, index.bySourceId) : null;
  const code = record ? record.iataCode || record.icaoCode : "";
  const sourceId = record?.sourceId ?? "";
  const wanted = query !== null && immediate === null && record !== null && index.truncated && code !== "";
  const [answer, setAnswer] = useState<{ key: string; link: PilotLink | null } | null>(null);
  const key = `${sourceId}:${code}`;

  useEffect(() => {
    if (!wanted || !record || !query) return;
    const controller = new AbortController();
    const lookup = /^[A-Za-z]{3}$/.test(code) ? { type: "iata" as const, value: code.toUpperCase() } : { type: "icao" as const, value: code.toUpperCase() };
    query.getAirport(lookup, controller.signal).then(
      (result) => {
        if (!controller.signal.aborted) setAnswer({ key, link: pilotLinkFromLookup(record, result.airport) });
      },
      // A failed lookup is the same as no match here: no link, and nothing else on the page changes.
      () => {
        if (!controller.signal.aborted) setAnswer({ key, link: null });
      },
    );
    return () => controller.abort();
  }, [query, wanted, record, code, key]);

  return immediate ?? (answer && answer.key === key ? answer.link : null);
}
