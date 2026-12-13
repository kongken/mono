import type { AirlineAnswer, AirlineList } from "./airline.ts";
import type { AirportAnswer, AirportList } from "./airport.ts";

/** A code the user typed, already classified by `search.ts`. */
export interface AirportCode {
  type: "iata" | "icao";
  /** Upper case, no surrounding spaces. */
  value: string;
}

/** What went wrong, in the ways the pages treat differently. */
export type QueryFailure =
  /** A well formed code the catalogue does not hold (NOT_FOUND). Not a failure of the service. */
  | "not_found"
  /** The request itself was refused as malformed (INVALID_ARGUMENT). */
  | "invalid"
  /** The airline lookup sample is not configured on the service (FAILED_PRECONDITION). Airports are unaffected. */
  | "not_configured"
  /** The service could not answer right now (UNAVAILABLE, network, anything unexpected). Can be retried. */
  | "unavailable";

export class AirportQueryError extends Error {
  readonly failure: QueryFailure;
  constructor(failure: QueryFailure, message?: string) {
    super(message ?? failure);
    this.name = "AirportQueryError";
    this.failure = failure;
  }
}

/** Anything that is not an `AirportQueryError` is treated as the service being unavailable. */
export function failureOf(error: unknown): QueryFailure {
  return error instanceof AirportQueryError ? error.failure : "unavailable";
}

export interface ListRequest {
  /** Empty lists the catalogue's pilot airports. */
  query: string;
  limit?: number;
}

/**
 * The read-only query port of this app: the two calls of `bff.flight.v1.AirportService`. It carries no
 * credentials and writes nothing. Implementations throw `AirportQueryError`; the pages never see wire types.
 */
export interface AirportQuery {
  getAirport(code: AirportCode, signal?: AbortSignal): Promise<AirportAnswer>;
  listAirports(request: ListRequest, signal?: AbortSignal): Promise<AirportList>;
}

/** An airline designator the user typed, already classified by `airline-search.ts`. */
export interface AirlineCode {
  type: "iata" | "icao";
  /** Upper case, no surrounding spaces. */
  value: string;
}

/**
 * The read-only query port of the airline lookup sample: the two calls of `bff.flight.v1.AirlineService`. Same
 * rules as `AirportQuery`: anonymous, nothing written, `AirportQueryError` for failures (with `not_configured`
 * when the service has no airline catalogue).
 */
export interface AirlineQuery {
  getAirline(code: AirlineCode, signal?: AbortSignal): Promise<AirlineAnswer>;
  listAirlines(request: ListRequest, signal?: AbortSignal): Promise<AirlineList>;
}
