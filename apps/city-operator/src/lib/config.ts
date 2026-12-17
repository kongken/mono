import { parseStyleUrl, type StyleUrlResult } from "@kongken/map-core/style-url";

/** The public OpenFreeMap Liberty style, the same default apps/maps uses (no API key, CORS enabled). */
export const DEFAULT_STYLE_URL = "https://tiles.lovec.at/styles/liberty";

/** The build variable the base-map style comes from; named in every refusal so it tells the reader what to fix. */
export const STYLE_VARIABLE = "VITE_CITY_OPERATOR_STYLE_URL";

/**
 * The style entry point comes from configuration so a new style version or host needs a rebuild, not a code change.
 * The style names its own TileJSON, tiles and fonts. Unset or blank means the default; a value that cannot be used
 * (not http(s), credentials, a query string or fragment) is an error, never a silent fallback to the default.
 */
export function parseStyleSetting(raw: string | undefined): StyleUrlResult {
  if ((raw?.trim() ?? "") === "") return { ok: true, url: DEFAULT_STYLE_URL };
  return parseStyleUrl(raw, { name: STYLE_VARIABLE });
}
