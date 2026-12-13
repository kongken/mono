import { Code, ConnectError, createClient } from "@connectrpc/connect";
import { createConnectTransport } from "@connectrpc/connect-web";
import {
  AirlineService,
  type Airline as WireAirline,
  type AirlineCatalogInfo as WireCatalog,
  type Claim as WireClaim,
} from "@kongken/api-client/bff/flight/v1/airline_pb";
import type { Airline, AirlineAnswer, AirlineCatalogInfo, AirlineList, Claim } from "./airline.ts";
import { AirportQueryError, type AirlineCode, type AirlineQuery, type ListRequest } from "./query.ts";
import type { BffOptions } from "./bff-query.ts";

/** The longest the page waits for one answer (the BFF itself gives up after 10 seconds). */
const TIMEOUT_MS = 9_000;

/**
 * The real airline lookup sample: the generated `bff.flight.v1.AirlineService` client against the BFF.
 *
 * Anonymous exactly like the airport client: every request is sent with `credentials: "omit"`, with no
 * Authorization, CSRF or user header. It never talks to flight directly.
 */
export function createBffAirlineQuery(options: BffOptions): AirlineQuery {
  const base = options.fetch ?? ((input, init) => fetch(input, init));
  const anonymousFetch: typeof fetch = (input, init) => base(input, { ...init, credentials: "omit" });
  const client = createClient(AirlineService, createConnectTransport({ baseUrl: options.baseUrl, fetch: anonymousFetch }));

  return {
    async getAirline(code: AirlineCode, signal?: AbortSignal): Promise<AirlineAnswer> {
      const response = await call(() =>
        client.getAirline({ code: code.type === "iata" ? { case: "iataCode", value: code.value } : { case: "icaoCode", value: code.value } }, { signal, timeoutMs: TIMEOUT_MS }),
      );
      if (!response.airline || !response.catalog) throw malformed();
      return { airline: airlineOf(response.airline), catalog: catalogOf(response.catalog) };
    },
    async listAirlines(request: ListRequest, signal?: AbortSignal): Promise<AirlineList> {
      const response = await call(() => client.listAirlines({ query: request.query, limit: request.limit ?? 0 }, { signal, timeoutMs: TIMEOUT_MS }));
      if (!response.catalog) throw malformed();
      return {
        airlines: response.airlines.map(airlineOf),
        totalMatches: response.totalMatches,
        truncated: response.truncated,
        catalog: catalogOf(response.catalog),
      };
    },
  };
}

/**
 * Sorts a failed call into the kinds the pages tell apart. NOT_FOUND and INVALID_ARGUMENT are answers about the
 * question; FAILED_PRECONDITION is the service saying it has no airline catalogue ("not configured", not an outage
 * and not "no such airline"); everything else is "could not answer now", which can be retried.
 */
async function call<T>(run: () => Promise<T>): Promise<T> {
  try {
    return await run();
  } catch (error) {
    if (error instanceof AirportQueryError) throw error;
    const connect = ConnectError.from(error);
    if (connect.code === Code.NotFound) throw new AirportQueryError("not_found");
    if (connect.code === Code.InvalidArgument) throw new AirportQueryError("invalid");
    if (connect.code === Code.FailedPrecondition) throw new AirportQueryError("not_configured");
    throw new AirportQueryError("unavailable");
  }
}

function malformed() {
  return new AirportQueryError("unavailable", "the airline answer is missing its record or its catalogue information");
}

/** Unset optional values (a code, the group, evidence, an applicable date) stay unset, never a guessed value. */
const set = (value: string | undefined) => (value ? value : undefined);

function claimOf(wire: WireClaim | undefined): Claim {
  const value = wire?.value || "Unknown";
  const e = wire?.evidence;
  return {
    value,
    evidence: e ? { kind: e.kind, sourceUrl: e.sourceUrl, asOf: set(e.asOf), reviewedAt: e.reviewedAt } : undefined,
  };
}

function airlineOf(wire: WireAirline): Airline {
  return {
    wikidataId: wire.wikidataId,
    name: wire.name,
    iataCode: set(wire.iataCode),
    icaoCode: set(wire.icaoCode),
    wikidataReviewedAt: wire.wikidataReviewedAt,
    pilotBasis: claimOf(wire.pilotBasis),
    // An answer without a classification is an unknown one: the label is never guessed from the name or code.
    operatingModel: claimOf(wire.operatingModel),
    group: wire.group ? claimOf(wire.group) : undefined,
    hubs: wire.hubs.map(claimOf),
  };
}

function catalogOf(wire: WireCatalog): AirlineCatalogInfo {
  return {
    sourceName: wire.sourceName,
    sourceUrl: wire.sourceUrl,
    license: wire.license,
    licenseUrl: wire.licenseUrl,
    iataProperty: wire.iataProperty,
    icaoProperty: wire.icaoProperty,
    scopeStatus: wire.scopeStatus,
    scopeBasis: wire.scopeBasis,
    scopeReviewedAt: wire.scopeReviewedAt,
    airlineCount: wire.airlineCount,
  };
}
