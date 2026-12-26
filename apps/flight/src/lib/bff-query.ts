import { Code, ConnectError, createClient } from "@connectrpc/connect";
import { createConnectTransport } from "@connectrpc/connect-web";
import { AirportService, type Airport as WireAirport, type CatalogInfo as WireCatalog } from "@kongken/api-client/bff/flight/v1/airport_pb";
import type { Airport, AirportAnswer, AirportList, CatalogInfo } from "./airport.ts";
import { AirportQueryError, type AirportCode, type AirportQuery, type ListRequest } from "./query.ts";

/** The longest the page waits for one answer (the BFF itself gives up after 10 seconds). */
const TIMEOUT_MS = 9_000;

export interface BffOptions {
  /** The BFF's absolute RPC base, for example `https://api.example.com/api`. */
  baseUrl: string;
  /** Tests hand in a fake; the page uses the browser's. */
  fetch?: typeof fetch;
}

/**
 * The real airport service: the generated `bff.flight.v1.AirportService` client against the BFF.
 *
 * It is anonymous on purpose. Every request is sent with `credentials: "omit"`, so no Cookie goes out, and it adds
 * no Authorization, CSRF or user header: the browser is nobody, which is what the BFF expects of these two
 * methods. It never talks to flight directly.
 */
export function createBffAirportQuery(options: BffOptions): AirportQuery {
  const base = options.fetch ?? ((input, init) => fetch(input, init));
  const anonymousFetch: typeof fetch = (input, init) => base(input, { ...init, credentials: "omit" });
  const client = createClient(AirportService, createConnectTransport({ baseUrl: options.baseUrl, fetch: anonymousFetch }));

  return {
    async getAirport(code: AirportCode, signal?: AbortSignal): Promise<AirportAnswer> {
      const response = await call(() =>
        client.getAirport({ code: code.type === "iata" ? { case: "iataCode", value: code.value } : { case: "icaoCode", value: code.value } }, { signal, timeoutMs: TIMEOUT_MS }),
      );
      if (!response.airport || !response.catalog) throw malformed();
      return { airport: airportOf(response.airport), catalog: catalogOf(response.catalog) };
    },
    async listAirports(request: ListRequest, signal?: AbortSignal): Promise<AirportList> {
      const response = await call(() => client.listAirports({ query: request.query, limit: request.limit ?? 0 }, { signal, timeoutMs: TIMEOUT_MS }));
      if (!response.catalog) throw malformed();
      return {
        airports: response.airports.map(airportOf),
        totalMatches: response.totalMatches,
        truncated: response.truncated,
        catalog: catalogOf(response.catalog),
      };
    },
  };
}

/**
 * Sorts a failed call into the three kinds the pages tell apart. Only NOT_FOUND and INVALID_ARGUMENT are answers
 * about the question; everything else (UNAVAILABLE, a resource limit, a timeout, a network failure, a reply that is
 * not the contract) is "could not answer now", which the reader can retry and which never reads as "no such airport".
 */
async function call<T>(run: () => Promise<T>): Promise<T> {
  try {
    return await run();
  } catch (error) {
    if (error instanceof AirportQueryError) throw error;
    const connect = ConnectError.from(error);
    if (connect.code === Code.NotFound) throw new AirportQueryError("not_found");
    if (connect.code === Code.InvalidArgument) throw new AirportQueryError("invalid");
    throw new AirportQueryError("unavailable");
  }
}

function malformed() {
  return new AirportQueryError("unavailable", "the airport answer is missing its record or its catalogue information");
}

function airportOf(wire: WireAirport): Airport {
  return {
    // The directory publishes the same upstream id (`DirectoryAirport.sourceId`): it is the only key the two
    // catalogues can be joined on, so it is carried through unchanged.
    sourceId: wire.sourceId,
    iataCode: wire.iataCode,
    icaoCode: wire.icaoCode,
    name: wire.name,
    serviceCity: wire.serviceCity,
    countryCode: wire.countryCode,
    latitudeDeg: wire.latitudeDeg,
    longitudeDeg: wire.longitudeDeg,
    // The catalogue's own word: a reviewed IANA zone or "unknown". Nothing is derived from the coordinates.
    timezone: wire.timezone || "unknown",
  };
}

/** Optional fields the import was not given arrive unset (or empty); they stay unset, never a guessed value. */
function catalogOf(wire: WireCatalog): CatalogInfo {
  const set = (value: string | undefined) => (value ? value : undefined);
  return {
    sourceName: wire.sourceName,
    sourceUrl: wire.sourceUrl,
    license: wire.license,
    sourceVersion: set(wire.sourceVersion),
    snapshotDate: set(wire.snapshotDate),
    retrievedAt: set(wire.retrievedAt),
    timezoneSourceName: wire.timezoneSourceName,
    timezoneSourceVersion: wire.timezoneSourceVersion,
    airportCount: wire.airportCount,
  };
}
