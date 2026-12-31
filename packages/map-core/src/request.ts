/** What every map request is asked with: the address as given, and no cookies, tokens or login of any kind. */
export interface AnonymousRequest {
  url: string;
  credentials: "omit";
}

/**
 * A map's `transformRequest`: every request the map makes (style, TileJSON, tiles, sprites, fonts) is anonymous.
 * `credentials: "omit"` keeps cookies off cross-origin requests to the tile host; nothing else is added.
 */
export function anonymousRequest(url: string): AnonymousRequest {
  return { url, credentials: "omit" };
}
