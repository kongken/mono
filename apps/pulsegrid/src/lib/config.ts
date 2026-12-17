import { parseStyleUrl, type StyleUrlResult } from "@kongken/map-core/style-url";

/**
 * The public OpenFreeMap Liberty style entry point (no API key, CORS enabled): the same default `apps/maps`
 * uses. The style names its own TileJSON, tiles and glyph server; no tile path is written down here.
 */
export const DEFAULT_STYLE_URL = "https://tiles.lovec.at/styles/liberty";

export const STYLE_URL_NAME = "VITE_PULSEGRID_STYLE_URL";

/**
 * The style address from configuration. Unset or blank means the default; a value that cannot be used (not an
 * absolute http(s) address, credentials, a query string or fragment that would carry an API key) is an error and
 * never a silent fallback to the default.
 */
export function resolveStyleUrl(raw: string | undefined): StyleUrlResult {
  if ((raw?.trim() ?? "") === "") return { ok: true, url: DEFAULT_STYLE_URL };
  return parseStyleUrl(raw, { name: STYLE_URL_NAME });
}

export const MAX_SPEED = 8;

/**
 * Optional play-test settings in the page address: `?speed=4` runs the game up to 8 times faster than real time
 * (for trying the late game quickly and for the browser tests), `?seed=12` replays the same order sequence.
 * Anything else is ignored.
 */
export function parseRunOptions(search: string): { speed: number; seed: number | null } {
  const params = new URLSearchParams(search);
  const speed = Number(params.get("speed"));
  const rawSeed = params.get("seed");
  const seed = rawSeed !== null && /^\d{1,9}$/.test(rawSeed) ? Number(rawSeed) : null;
  return { speed: Number.isFinite(speed) && speed >= 1 && speed <= MAX_SPEED ? speed : 1, seed };
}

/**
 * The map asked for in the page address (`?map=guangzhou-liwan`), or null when there is none. Whether the id names a
 * map that exists is decided by the caller; an unknown id falls back to the default map and is never an error.
 */
export function parseMapId(search: string): string | null {
  const raw = new URLSearchParams(search).get("map");
  return raw !== null && /^[a-z][a-z0-9-]{0,40}$/.test(raw) ? raw : null;
}
