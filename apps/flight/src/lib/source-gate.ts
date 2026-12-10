// Which airport service a build talks to. This file is read by vite.config.ts at build time.
//
// The only source today is the in-app synthetic one, used for the browser tests and for looking at the layout.
// The real source (the generated `@kongken/api-client` client calling the BFF) can only exist after
// kongken/mono#140 is merged, so a build that does not explicitly ask for the synthetic source is refused:
// a production build must never fall back to made-up airports by itself.

export const TEST_FIXTURE_SOURCE = "test-fixture";

export type SourceDecision = { ok: true; source: typeof TEST_FIXTURE_SOURCE } | { ok: false; error: string };

export function resolveFlightSource(command: "build" | "serve", raw: string | undefined): SourceDecision {
  const value = raw?.trim();
  if (!value) {
    // The dev server is a look-and-feel tool, so it may default to the synthetic source (the page says so).
    if (command === "serve") return { ok: true, source: TEST_FIXTURE_SOURCE };
    return {
      ok: false,
      error:
        `VITE_FLIGHT_SOURCE is not set. The real BFF client is not wired yet (it waits for kongken/mono#140), ` +
        `and a build never falls back to synthetic data by itself. For the browser tests set VITE_FLIGHT_SOURCE=${TEST_FIXTURE_SOURCE}`,
    };
  }
  if (value === TEST_FIXTURE_SOURCE) return { ok: true, source: TEST_FIXTURE_SOURCE };
  return {
    ok: false,
    error: `VITE_FLIGHT_SOURCE=${JSON.stringify(value)} is not a known source; the only one available before kongken/mono#140 is ${TEST_FIXTURE_SOURCE}`,
  };
}
