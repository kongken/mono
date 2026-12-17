/** The public OpenFreeMap Liberty style served from tiles.lovec.at (no API key, CORS enabled). */
export const DEFAULT_STYLE_URL = "https://tiles.lovec.at/styles/liberty";

export type StyleUrlResult = { ok: true; url: string } | { ok: false; error: string };

/**
 * The style entry point comes from configuration (`VITE_MAPS_STYLE_URL`) so a new style version or host needs
 * a rebuild, not a code change. The style names its own TileJSON, tiles, fonts and sprites; no versioned tile
 * path is written down here. Unset or blank means the default; a value that cannot be used is an error, never
 * a silent fallback to the default.
 */
export function parseStyleUrl(raw: string | undefined): StyleUrlResult {
  const text = raw?.trim() ?? "";
  if (text === "") return { ok: true, url: DEFAULT_STYLE_URL };
  let url: URL;
  try {
    url = new URL(text);
  } catch {
    return { ok: false, error: "VITE_MAPS_STYLE_URL must be an absolute http(s) URL" };
  }
  if (url.protocol !== "https:" && url.protocol !== "http:") {
    return { ok: false, error: "VITE_MAPS_STYLE_URL must use http or https" };
  }
  if (url.username !== "" || url.password !== "") {
    return { ok: false, error: "VITE_MAPS_STYLE_URL must not carry credentials" };
  }
  if (url.search !== "" || url.hash !== "") {
    return { ok: false, error: "VITE_MAPS_STYLE_URL must not carry a query string or fragment (no API keys in a static build)" };
  }
  return { ok: true, url: url.toString() };
}
