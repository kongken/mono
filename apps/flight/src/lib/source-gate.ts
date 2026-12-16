// Which airport service a build talks to. This file is read by vite.config.ts at build time.
//
// There are two sources:
//   bff           the real one: the generated `bff.flight.v1.AirportService` client calling the BFF at an absolute
//                 address (VITE_API_BASE_URL). This is what a build is unless it says otherwise.
//   test-fixture  the in-app synthetic airports, for the browser tests and for looking at the layout. It has to
//                 be asked for by name (VITE_FLIGHT_SOURCE=test-fixture).
// A build that names neither a valid BFF address nor the synthetic source is refused: a production build must
// never fall back to made-up airports by itself, nor start without knowing where its data comes from.

export const TEST_FIXTURE_SOURCE = "test-fixture";
export const BFF_SOURCE = "bff";

export type SourceDecision = { ok: true; source: typeof BFF_SOURCE; apiBase: string } | { ok: true; source: typeof TEST_FIXTURE_SOURCE } | { ok: false; error: string };

export type ApiBase = { ok: true; value: string } | { ok: false; error: string };

const EXAMPLE = "https://api.example.com/api";

/** `localhost`, `127.0.0.1` and `[::1]`: the only hosts for which plain http is accepted. */
function loopback(hostname: string): boolean {
  return hostname === "localhost" || hostname === "127.0.0.1" || hostname === "[::1]";
}

/**
 * The BFF's RPC base: an absolute https URL (plain http only for a loopback host, for local work), with an
 * optional path such as /api, and without credentials, query or fragment. It is a public build setting, not a
 * secret, and a relative or empty value is refused: the page calls the BFF's own address, never "whatever serves
 * this page".
 */
export function parseApiBase(raw: string | undefined, name = "VITE_API_BASE_URL"): ApiBase {
  const value = raw?.trim();
  if (!value) return { ok: false, error: `${name} is required` };
  let url: URL;
  try {
    url = new URL(value);
  } catch {
    return { ok: false, error: `${name} must be an absolute URL such as ${EXAMPLE}` };
  }
  if (url.protocol !== "https:" && !(url.protocol === "http:" && loopback(url.hostname))) return { ok: false, error: `${name} must be https (plain http is only accepted for localhost)` };
  if (url.username || url.password || url.search || url.hash) return { ok: false, error: `${name} must not contain credentials, a query or a fragment` };
  return { ok: true, value: url.href.replace(/\/+$/, "") };
}

export function resolveFlightSource(command: "build" | "serve", env: { source?: string; apiBase?: string }): SourceDecision {
  const source = env.source?.trim() || BFF_SOURCE;
  if (source === TEST_FIXTURE_SOURCE) return { ok: true, source: TEST_FIXTURE_SOURCE };
  if (source !== BFF_SOURCE) {
    return { ok: false, error: `VITE_FLIGHT_SOURCE=${JSON.stringify(source)} is not a known source; use ${BFF_SOURCE} (the default) or ${TEST_FIXTURE_SOURCE} for the browser tests` };
  }
  // The dev server may leave the address out and use its own /api proxy to a local BFF (FLIGHT_DEV_BACKEND).
  if (command === "serve" && !env.apiBase?.trim()) return { ok: true, source: BFF_SOURCE, apiBase: "/api" };
  const parsed = parseApiBase(env.apiBase);
  if (!parsed.ok) {
    return {
      ok: false,
      error: `${parsed.error}. Set it to the BFF's public API base (example: ${EXAMPLE}); a build never falls back to synthetic data by itself. For the browser tests set VITE_FLIGHT_SOURCE=${TEST_FIXTURE_SOURCE}`,
    };
  }
  return { ok: true, source: BFF_SOURCE, apiBase: parsed.value };
}

export type DirectoryFlag = { ok: true; enabled: boolean } | { ok: false; error: string };

/**
 * The opt-in switch of the global airport directory (VITE_FLIGHT_DIRECTORY). Off unless asked for: unset, empty,
 * `0`, `false` and `off` build a page with no directory entry and no directory code; `1`, `true` and `on` build one
 * that offers the directory when the service reports it ready. Anything else fails the build, so a typo cannot
 * silently decide whether the public page offers a new entry.
 */
export function parseDirectoryFlag(raw: string | undefined, name = "VITE_FLIGHT_DIRECTORY"): DirectoryFlag {
  const value = raw?.trim().toLowerCase();
  if (!value || value === "0" || value === "false" || value === "off") return { ok: true, enabled: false };
  if (value === "1" || value === "true" || value === "on") return { ok: true, enabled: true };
  return { ok: false, error: `${name}=${JSON.stringify(raw)} is not a valid switch; use 1 or 0 (unset means off)` };
}
