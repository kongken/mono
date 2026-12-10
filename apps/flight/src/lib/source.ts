import type { AirportQuery } from "./query.ts";

/** Set by vite.config.ts from the build's decision (see source-gate.ts); nothing else can change it. */
declare const __FLIGHT_SOURCE__: string;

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
 * Opens the airport service of this build. The synthetic one is imported only behind the constant below, so a
 * bundle built for another source does not contain it; there is no other source yet and no fallback.
 */
export async function openAirportQuery(): Promise<AirportQuery> {
  if (__FLIGHT_SOURCE__ === "test-fixture") {
    const { createSyntheticAirportQuery } = await import("../test-support/synthetic-query.ts");
    return createSyntheticAirportQuery();
  }
  throw new SourceNotConfigured();
}
