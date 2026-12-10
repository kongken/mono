export type TileProvider = "osm" | "mapbox";

export type TileConfig = {
  url: string;
  maxZoom: number;
  /** HTML shown in the map attribution; always credits OpenStreetMap. */
  attribution: string;
  /**
   * "mapbox" means url is this site's own tile proxy (the Mapbox token stays on the
   * server), so the Mapbox logo and credits are required next to the map.
   */
  provider: TileProvider;
};

export const DEFAULT_TILE_URL = "https://tile.openstreetmap.org/{z}/{x}/{y}.png";
const DEFAULT_MAX_ZOOM = 19;

const OSM_CREDIT =
  '&copy; <a href="https://www.openstreetmap.org/copyright" target="_blank" rel="noreferrer">OpenStreetMap</a> contributors';

// Mapbox requires the text credits "© Mapbox", "© OpenStreetMap" and "Improve this
// map"; the logo is drawn by the map component. The feedback link's coordinates are
// filled in from the current view (see mapboxFeedbackUrl).
const MAPBOX_FEEDBACK = "https://apps.mapbox.com/feedback/";
const MAPBOX_CREDIT =
  '&copy; <a href="https://www.mapbox.com/about/maps/" target="_blank" rel="noreferrer">Mapbox</a>';
const MAPBOX_IMPROVE = `<strong><a data-mapbox-feedback href="${MAPBOX_FEEDBACK}" target="_blank" rel="noreferrer">Improve this map</a></strong>`;

type TileEnv = {
  VITE_OSM_TILE_URL?: string;
  VITE_OSM_TILE_MAX_ZOOM?: string;
  VITE_OSM_TILE_ATTRIBUTION?: string;
  VITE_OSM_TILE_PROVIDER?: string;
  VITE_OSM_TILE_VERSION?: string;
};

// Matches the server's mapbox_tiles.style_version: short and plain, so it is safe in a URL.
const STYLE_VERSION = /^[A-Za-z0-9_-]{1,32}$/;

const hasTileTokens = (url: string) =>
  ["{z}", "{x}", "{y}"].every((token) => url.includes(token));

/** Same-origin path ("/api/tiles/...") or an absolute http(s) address, never protocol-relative. */
const isProxyUrl = (url: string) =>
  (/^\/(?!\/)/.test(url) || /^https?:\/\//i.test(url)) &&
  !/access_token/i.test(url);

/**
 * Resolve the raster tile source from build-time env. Invalid values fall back to
 * the OSM defaults so a typo never leaves the basemap blank.
 *
 * VITE_OSM_TILE_PROVIDER=mapbox declares that VITE_OSM_TILE_URL is this site's own
 * Mapbox tile proxy (a relative path for same-origin deployments, or the BFF's
 * absolute address). It only takes effect with such a URL, so Mapbox credits are
 * never shown on other tiles, and a URL carrying an access token is refused: the
 * token belongs to the server.
 *
 * VITE_OSM_TILE_VERSION (Mapbox proxy only) is the label of the style the server
 * serves, equal to its mapbox_tiles.style_version. It goes into every tile URL as
 * "?v=<label>", so switching styles changes the URLs and browsers never show tiles
 * of the old style from their cache. It is public and unrelated to the token.
 */
export function resolveTileConfig(env: TileEnv = {}): TileConfig {
  const rawUrl = env.VITE_OSM_TILE_URL?.trim();
  const wantsMapbox = env.VITE_OSM_TILE_PROVIDER?.trim().toLowerCase() === "mapbox";
  const validUrl = rawUrl && hasTileTokens(rawUrl) ? rawUrl : undefined;
  const mapbox = Boolean(wantsMapbox && validUrl && isProxyUrl(validUrl));
  // A Mapbox declaration that does not hold up (no URL, or a URL with a token) goes
  // back to OSM entirely rather than keeping a half-trusted custom address.
  const version = env.VITE_OSM_TILE_VERSION?.trim() ?? "";
  const versioned =
    mapbox && STYLE_VERSION.test(version) && !/[?#]/.test(validUrl!)
      ? `${validUrl}?v=${version}`
      : validUrl;
  const url = mapbox ? versioned! : wantsMapbox ? DEFAULT_TILE_URL : (validUrl ?? DEFAULT_TILE_URL);
  const zoom = Number(env.VITE_OSM_TILE_MAX_ZOOM);
  const maxZoom =
    Number.isInteger(zoom) && zoom >= 1 && zoom <= 22
      ? zoom
      : url === DEFAULT_TILE_URL
        ? DEFAULT_MAX_ZOOM
        : 18;
  const extra = env.VITE_OSM_TILE_ATTRIBUTION?.trim();
  const credits = mapbox
    ? [MAPBOX_CREDIT, OSM_CREDIT, MAPBOX_IMPROVE]
    : [OSM_CREDIT];
  const attribution = extra
    ? mapbox
      ? `${credits.join(" ")}, ${extra}`
      : `${OSM_CREDIT}, ${extra}`
    : credits.join(" ");
  return { url, maxZoom, attribution, provider: mapbox ? "mapbox" : "osm" };
}

/** Mapbox's "Improve this map" address for the current view. */
export function mapboxFeedbackUrl(view: {
  lng: number;
  lat: number;
  zoom: number;
}): string {
  const round = (n: number, digits: number) => Number(n.toFixed(digits));
  return `${MAPBOX_FEEDBACK}#/${round(view.lng, 4)}/${round(view.lat, 4)}/${round(view.zoom, 2)}`;
}

export type TileSourceInfo = {
  /** Provider shown in messages. */
  name: string;
  /** Label for the map and for load failures, such as "Mapbox 底图". */
  label: string;
  /** Text of the basemap toggle. */
  toggle: string;
  /** Tooltip telling people where the browser really fetches tiles from. */
  hint: string;
};

/** Describe where tiles come from without claiming OSM's servers when they are not used. */
export function describeTileSource(config: TileConfig): TileSourceInfo {
  const sameOrigin = config.url.startsWith("/");
  let host = "本站服务";
  if (!sameOrigin) {
    try {
      host = new URL(config.url).hostname;
    } catch {
      host = "自定义瓦片服务";
    }
  }
  if (config.provider === "mapbox") {
    return {
      name: "Mapbox",
      label: "Mapbox 底图",
      toggle: "联网底图",
      hint: `开启后会通过${host}加载 Mapbox 地图瓦片`,
    };
  }
  if (config.url === DEFAULT_TILE_URL) {
    return {
      name: "OpenStreetMap",
      label: "OpenStreetMap 底图",
      toggle: "OSM 底图",
      hint: "开启后会向 openstreetmap.org 请求地图瓦片",
    };
  }
  return {
    name: "自定义瓦片服务",
    label: "底图",
    toggle: "联网底图",
    hint: `开启后会向 ${host} 请求地图瓦片`,
  };
}

/**
 * Optional OpenFreeMap vector basemap (MapLibre GL), configured separately from the
 * PNG source above. When it is not configured, nothing about the PNG basemap changes.
 */
export type VectorBasemapConfig =
  | { enabled: false }
  | {
      enabled: true;
      /** Absolute address of the MapLibre style JSON (for example OpenFreeMap's Liberty). */
      styleUrl: string;
      maxZoom: number;
      /** HTML credits shown while the vector basemap is in use. */
      attribution: string;
    };

export const DEFAULT_VECTOR_MAX_ZOOM = 18;

// OpenFreeMap asks for its own name, OpenMapTiles and OpenStreetMap to be credited
// (https://openfreemap.org/ and the attribution field of its TileJSON).
export const VECTOR_ATTRIBUTION =
  '<a href="https://openfreemap.org" target="_blank" rel="noreferrer">OpenFreeMap</a> ' +
  '<a href="https://www.openmaptiles.org/" target="_blank" rel="noreferrer">&copy; OpenMapTiles</a> ' +
  'Data from <a href="https://www.openstreetmap.org/copyright" target="_blank" rel="noreferrer">OpenStreetMap</a>';

type VectorEnv = {
  VITE_VECTOR_BASEMAP_STYLE_URL?: string;
  VITE_VECTOR_BASEMAP_MAX_ZOOM?: string;
};

/**
 * Resolve the vector basemap from build-time env. Only an absolute http(s) style
 * address without credentials, query keys or a fragment enables it; anything else
 * leaves it off, so a typo never starts a half-configured vector map.
 */
export function resolveVectorBasemap(env: VectorEnv = {}): VectorBasemapConfig {
  const raw = env.VITE_VECTOR_BASEMAP_STYLE_URL?.trim();
  if (!raw) return { enabled: false };
  let url: URL;
  try {
    url = new URL(raw);
  } catch {
    return { enabled: false };
  }
  if (
    !/^https?:$/.test(url.protocol) ||
    url.username ||
    url.password ||
    url.search ||
    url.hash
  )
    return { enabled: false };
  const zoom = Number(env.VITE_VECTOR_BASEMAP_MAX_ZOOM);
  const maxZoom =
    Number.isInteger(zoom) && zoom >= 1 && zoom <= 22
      ? zoom
      : DEFAULT_VECTOR_MAX_ZOOM;
  return {
    enabled: true,
    styleUrl: url.href,
    maxZoom,
    attribution: VECTOR_ATTRIBUTION,
  };
}

/** Describe the vector basemap and its PNG fallback for the toggle and messages. */
export function describeVectorSource(
  vector: Extract<VectorBasemapConfig, { enabled: true }>,
  png: TileConfig,
): TileSourceInfo {
  const host = new URL(vector.styleUrl).hostname;
  const pngHost = png.url.startsWith("/")
    ? "本站服务"
    : (() => {
        try {
          return new URL(png.url).hostname;
        } catch {
          return "自定义瓦片服务";
        }
      })();
  return {
    name: "OpenFreeMap",
    label: "OpenFreeMap 矢量底图",
    toggle: "矢量底图",
    hint: `开启后会向 ${host} 请求矢量样式、地图数据、字体和图标；不可用时改用 ${pngHost} 的 PNG 底图`,
  };
}
