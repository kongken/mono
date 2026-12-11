import type { AirportQuery } from "./query.ts";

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
