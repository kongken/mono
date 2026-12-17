import type { AirlineQuery, AirportQuery, DirectoryQuery } from "./query.ts";

/** Set by vite.config.ts from the build's decision (see source-gate.ts); nothing else can change them. */
declare const __FLIGHT_SOURCE__: string;
declare const __FLIGHT_API_BASE__: string;

/** True when this bundle answers from the in-app synthetic airports instead of a real service. */
export const usesSyntheticData: boolean = __FLIGHT_SOURCE__ === "test-fixture";

/** Thrown when a bundle has no airport service wired in. The page shows it as a setup error, not as an outage. */
export class SourceNotConfigured extends Error {
  constructor() {
    super("no airport service is configured in this build");
    this.name = "SourceNotConfigured";
  }
}

/**
 * Opens the airport service of this build. Each source is imported only behind its own constant, so a bundle
 * built for the BFF does not contain the synthetic airports, and there is no fallback from one to the other.
 */
export async function openAirportQuery(): Promise<AirportQuery> {
  if (__FLIGHT_SOURCE__ === "test-fixture") {
    const { createSyntheticAirportQuery } = await import("../test-support/synthetic-query.ts");
    return createSyntheticAirportQuery();
  }
  if (__FLIGHT_SOURCE__ === "bff") {
    const { createBffAirportQuery } = await import("./bff-query.ts");
    return createBffAirportQuery({ baseUrl: __FLIGHT_API_BASE__ });
  }
  throw new SourceNotConfigured();
}

/**
 * Opens the airline lookup sample service of this build, under the same rules as the airport service: the same
 * constants decide, each source is imported only behind its own constant, and a BFF build never contains the
 * synthetic airlines. A BFF whose flight has no airline catalogue answers "not configured" per call.
 */
export async function openAirlineQuery(): Promise<AirlineQuery> {
  if (__FLIGHT_SOURCE__ === "test-fixture") {
    const { createSyntheticAirlineQuery } = await import("../test-support/synthetic-airline-query.ts");
    return createSyntheticAirlineQuery();
  }
  if (__FLIGHT_SOURCE__ === "bff") {
    const { createBffAirlineQuery } = await import("./bff-airline-query.ts");
    return createBffAirlineQuery({ baseUrl: __FLIGHT_API_BASE__ });
  }
  throw new SourceNotConfigured();
}

/**
 * Opens the global airport directory service of this build. Same rules as the others: each source is imported only
 * behind its own constant, and a BFF build never contains the synthetic directory. There is no build switch: whether
 * the directory is offered is decided at run time by the BFF's own `GetDirectoryInfo` (see useDirectory.ts).
 */
export async function openDirectoryQuery(): Promise<DirectoryQuery> {
  if (__FLIGHT_SOURCE__ === "test-fixture") {
    const { createSyntheticDirectoryQuery } = await import("../test-support/synthetic-directory-query.ts");
    return createSyntheticDirectoryQuery();
  }
  if (__FLIGHT_SOURCE__ === "bff") {
    const { createBffDirectoryQuery } = await import("./bff-directory-query.ts");
    return createBffDirectoryQuery({ baseUrl: __FLIGHT_API_BASE__ });
  }
  throw new SourceNotConfigured();
}
