import { Code, ConnectError, createClient } from "@connectrpc/connect";
import { createConnectTransport } from "@connectrpc/connect-web";
import {
  AirportDirectoryService,
  DirectoryCodeField,
  DirectoryScope,
  DirectoryState,
  type DirectoryAirport as WireAirport,
  type DirectoryInfo as WireInfo,
} from "@kongken/api-client/bff/flight/v1/directory_pb";
import type { BffOptions } from "./bff-query.ts";
import { PROBE_TIMEOUT_MS, type DirectoryAirport, type DirectoryAvailability, type DirectoryFilters, type DirectoryInfo, type DirectoryPage, type DirectoryRecord } from "./directory.ts";
import { AirportQueryError, type DirectoryQuery } from "./query.ts";

/** The longest the page waits for one answer (the BFF itself gives up after 10 seconds). */
const TIMEOUT_MS = 9_000;
/** One page of results: the service's own default is 50 and its cap 100; the page asks for 50. */
export const PAGE_SIZE = 50;

/**
 * The real global airport directory: the generated `bff.flight.v1.AirportDirectoryService` client against the BFF.
 *
 * Anonymous exactly like the airport client: every request is sent with `credentials: "omit"`, with no Cookie,
 * Authorization, CSRF or user header. It never talks to flight directly.
 */
export function createBffDirectoryQuery(options: BffOptions): DirectoryQuery {
  const base = options.fetch ?? ((input, init) => fetch(input, init));
  const anonymousFetch: typeof fetch = (input, init) => base(input, { ...init, credentials: "omit" });
  const client = createClient(AirportDirectoryService, createConnectTransport({ baseUrl: options.baseUrl, fetch: anonymousFetch }));

  return {
    async getInfo(signal?: AbortSignal): Promise<DirectoryAvailability> {
      let response;
      try {
        response = await call(() => client.getDirectoryInfo({}, { signal, timeoutMs: PROBE_TIMEOUT_MS }), true);
      } catch (error) {
        // A BFF from before the directory has no such method (HTTP 404, Connect "unimplemented"): the directory is not
        // offered there. This is an answer, not an outage, and it is only read here, for the probe.
        if (error instanceof ProbeNotOffered) return { kind: "not_offered" };
        throw error;
      }
      switch (response.state) {
        case DirectoryState.READY:
          if (!response.info) throw malformed();
          return { kind: "ready", info: infoOf(response.info) };
        case DirectoryState.NOT_CONFIGURED:
          return { kind: "not_configured" };
        case DirectoryState.UNAVAILABLE:
          return { kind: "unavailable" };
        default:
          throw malformed();
      }
    },
    async search(filters: DirectoryFilters, pageToken: string, signal?: AbortSignal): Promise<DirectoryPage> {
      const response = await call(() =>
        client.searchDirectoryAirports(
          {
            scope: filters.scope === "all" ? DirectoryScope.ALL : DirectoryScope.PASSENGER,
            query: filters.q,
            countryCode: filters.country,
            regionCode: filters.region,
            airportTypes: filters.type ? [filters.type] : [],
            code: filters.code,
            codeField: filters.field === "iata" ? DirectoryCodeField.IATA : filters.field === "icao" ? DirectoryCodeField.ICAO : DirectoryCodeField.UNSPECIFIED,
            pageSize: PAGE_SIZE,
            pageToken,
          },
          { signal, timeoutMs: TIMEOUT_MS },
        ),
      );
      if (!response.info) throw malformed();
      return { airports: response.airports.map(airportOf), totalMatches: response.totalMatches, nextPageToken: response.nextPageToken, info: infoOf(response.info) };
    },
    async getAirport(sourceId: string, signal?: AbortSignal): Promise<DirectoryRecord> {
      const response = await call(() => client.getDirectoryAirport({ sourceId }, { signal, timeoutMs: TIMEOUT_MS }));
      if (!response.airport || !response.info) throw malformed();
      return { airport: airportOf(response.airport), info: infoOf(response.info) };
    },
  };
}

/**
 * Sorts a failed call into the kinds the pages tell apart. NOT_FOUND, INVALID_ARGUMENT, FAILED_PRECONDITION (the
 * service has no directory) and ABORTED (the page token is no longer valid) are answers about the question or the
 * directory; everything else (UNAVAILABLE, a resource limit, a timeout, a network failure, a reply that is not the
 * contract) is "could not answer now", which the reader can retry and which never reads as "no such airport".
 */
async function call<T>(run: () => Promise<T>, probe = false): Promise<T> {
  try {
    return await run();
  } catch (error) {
    if (error instanceof AirportQueryError) throw error;
    const connect = ConnectError.from(error);
    if (probe && connect.code === Code.Unimplemented) throw new ProbeNotOffered();
    if (connect.code === Code.NotFound) throw new AirportQueryError("not_found");
    if (connect.code === Code.InvalidArgument) throw new AirportQueryError("invalid");
    if (connect.code === Code.FailedPrecondition) throw new AirportQueryError("not_configured");
    if (connect.code === Code.Aborted) throw new AirportQueryError("expired_token");
    throw new AirportQueryError("unavailable");
  }
}

/** Internal: the probe reached a BFF that has no directory method. */
class ProbeNotOffered extends Error {}

function malformed() {
  return new AirportQueryError("unavailable", "the directory answer is missing its record or its snapshot information");
}

function airportOf(wire: WireAirport): DirectoryAirport {
  return {
    sourceId: wire.sourceId,
    ident: wire.ident,
    type: wire.type,
    name: wire.name,
    latitudeDeg: wire.latitudeDeg,
    longitudeDeg: wire.longitudeDeg,
    elevationFt: wire.elevationFt,
    isoCountry: wire.isoCountry,
    isoRegion: wire.isoRegion,
    municipality: wire.municipality,
    scheduledService: wire.scheduledService,
    icaoCode: wire.icaoCode,
    iataCode: wire.iataCode,
    gpsCode: wire.gpsCode,
    localCode: wire.localCode,
    homeLink: wire.homeLink,
    wikipediaLink: wire.wikipediaLink,
    inDefaultScope: wire.inDefaultScope,
    countryName: wire.countryName,
    regionName: wire.regionName,
  };
}

function infoOf(wire: WireInfo): DirectoryInfo {
  return {
    snapshotId: wire.snapshotId,
    airportCount: wire.airportCount,
    defaultScopeAirportCount: wire.defaultScopeAirportCount,
    dataDictionaryUrl: wire.dataDictionaryUrl,
    sources: wire.sources.map((s) => ({ table: s.table, url: s.url, license: s.license, licenseUrl: s.licenseUrl, retrievedAt: s.retrievedAt, inputSha256: s.inputSha256, rows: s.rows })),
  };
}
