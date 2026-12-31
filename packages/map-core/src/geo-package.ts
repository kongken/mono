/**
 * The static geographic package (`docs/metro/osm-geo.md`): where it is served from, what its manifest says and how
 * a city document becomes the shapes a map draws. Pure functions and types only — no MapLibre, no fetch — so the
 * rules are unit tested without a browser and the page can decide what to do before any request is made.
 *
 * The package is a Produced Work of OpenStreetMap under ODbL 1.0. It is never stored in the Metro database: the
 * only link to the catalog is the `(city_slug, line_code)` pair a reader joins on.
 */

/** Why a base address was refused, or the address a package path is appended to (`null`: no package at all). */
export type GeoBaseUrlResult = { ok: true; url: string | null } | { ok: false; error: string };

export interface GeoBaseUrlOptions {
  /** The build variable the address comes from, named in every error so the refusal tells the reader what to fix. */
  name?: string;
}

const DEFAULT_NAME = "VITE_METRO_GEOJSON_BASE_URL";

/**
 * The address the geographic package is served from: an absolute `https:` or `http:` URL without a user name, a
 * password, a query string or a fragment (a static build has nowhere to keep a key, so a key in the address is
 * refused instead of shipped). A path is allowed — a package may live under a prefix — and is kept without its
 * trailing slash, because every request appends `/manifest.json` or a manifest-declared path to it. Unset or blank
 * means the build has no geographic package (`url: null`), which is the base-map-only behaviour; any other value
 * must be usable, and is an error rather than a silent fallback.
 */
export function parseGeoBaseUrl(raw: string | undefined | null, options: GeoBaseUrlOptions = {}): GeoBaseUrlResult {
  const name = options.name ?? DEFAULT_NAME;
  const text = raw?.trim() ?? "";
  if (text === "") return { ok: true, url: null };
  if (/[?#]/.test(text)) return { ok: false, error: `${name} must not carry a query string or fragment (no API keys in a static build)` };
  let url: URL;
  try {
    url = new URL(text);
  } catch {
    return { ok: false, error: `${name} must be an absolute http(s) URL` };
  }
  if (url.protocol !== "https:" && url.protocol !== "http:") return { ok: false, error: `${name} must use http or https` };
  if (url.username !== "" || url.password !== "") return { ok: false, error: `${name} must not carry credentials` };
  if (url.host === "") return { ok: false, error: `${name} must name a host` };
  const path = url.pathname.replace(/\/+$/, "");
  return { ok: true, url: `${url.origin}${path}` };
}

/**
 * An address inside the package: the base, then `relative`. The result is always inside the base's directory — a
 * path that would climb out of it (`..`, `.`), an absolute path or another scheme is refused rather than fetched,
 * because a manifest is a file from a host this build trusts, not an authority over what the page requests.
 */
export function geoPackageUrl(base: string, relative: string): string | null {
  const path = relative.trim();
  if (path === "" || path.startsWith("/") || path.startsWith("\\") || /^[a-z][a-z0-9+.-]*:/i.test(path)) return null;
  if (path.split("/").some((segment) => segment === ".." || segment === ".")) return null;
  try {
    const root = new URL(`${base}/`);
    const resolved = new URL(path, root);
    if (resolved.origin !== root.origin || !resolved.pathname.startsWith(root.pathname)) return null;
    return resolved.toString();
  } catch {
    return null;
  }
}

/** A `[west, south, east, north]` extent in WGS 84 degrees, as the package writes it. */
export type GeoBBox = [number, number, number, number];

/** One city of a manifest: where its document is and how much of it there is. */
export interface GeoCityEntry {
  slug: string;
  path: string;
  lineCodes: string[];
  stations: number;
  lines: number;
  bbox?: GeoBBox;
  center?: [number, number];
}

/** What a display needs from `manifest.json`; everything else in the file is for a publisher or a reviewer. */
export interface GeoManifest {
  format: string;
  schemaVersion: number;
  snapshot: string;
  builtAt: string;
  /** The credit the package's licence requires wherever it is drawn, as the package itself states it. */
  attribution: string;
  /** The package's `NOTICE` path, relative to the package root, when it names one. */
  notice?: string;
  cities: Map<string, GeoCityEntry>;
}

/** The format and schema this reader understands. Another version is refused instead of read as this one. */
export const GEO_FORMAT = "metro-osm-geo";
export const GEO_SCHEMA_VERSION = 1;
/** The credit shown before the manifest is read, or when the manifest does not name one. */
export const GEO_ATTRIBUTION = "© OpenStreetMap contributors · ODbL 1.0";

/** Why a manifest was refused, or what it says. */
export type GeoManifestResult = { ok: true; manifest: GeoManifest } | { ok: false; error: string };

type Json = Record<string, unknown>;
const object = (v: unknown): Json | null => (typeof v === "object" && v !== null && !Array.isArray(v) ? (v as Json) : null);
const text = (v: unknown): string | undefined => (typeof v === "string" && v.trim() !== "" ? v : undefined);
const count = (v: unknown): number => (typeof v === "number" && Number.isFinite(v) && v >= 0 ? v : 0);

function bboxOf(raw: unknown): GeoBBox | undefined {
  if (!Array.isArray(raw) || raw.length !== 4) return undefined;
  if (!raw.every((n) => typeof n === "number" && Number.isFinite(n))) return undefined;
  const [west, south, east, north] = raw as number[];
  if (Math.abs(south) > 90 || Math.abs(north) > 90 || Math.abs(west) > 180 || Math.abs(east) > 180) return undefined;
  if (west > east || south > north) return undefined;
  return [west, south, east, north];
}

function centerOf(raw: unknown): [number, number] | undefined {
  if (!Array.isArray(raw) || raw.length !== 2) return undefined;
  const [lon, lat] = raw;
  if (typeof lon !== "number" || typeof lat !== "number" || !Number.isFinite(lon) || !Number.isFinite(lat)) return undefined;
  if (Math.abs(lat) > 90 || Math.abs(lon) > 180) return undefined;
  return [lon, lat];
}

/**
 * Reads `manifest.json`. Only the fields a display uses are required. A document of another format or schema is
 * refused, and so is one with no usable city, because a display that cannot join geometry to the catalog must fall
 * back to the plain base map rather than draw lines it cannot name. A malformed city entry is skipped, not fatal:
 * one bad entry must not cost every other city its overlay.
 */
export function parseGeoManifest(raw: unknown): GeoManifestResult {
  const doc = object(raw);
  if (!doc) return { ok: false, error: "manifest is not a JSON object" };
  if (text(doc.format) !== GEO_FORMAT) return { ok: false, error: `manifest format is not ${GEO_FORMAT}` };
  if (doc.schema_version !== GEO_SCHEMA_VERSION) return { ok: false, error: `manifest schema_version is not ${GEO_SCHEMA_VERSION}` };
  const snapshotDoc = object(doc.snapshot);
  const snapshot = text(snapshotDoc?.directory) ?? text(snapshotDoc?.id);
  if (!snapshot) return { ok: false, error: "manifest names no snapshot" };
  const cities = new Map<string, GeoCityEntry>();
  for (const item of Array.isArray(doc.cities) ? doc.cities : []) {
    const city = object(item);
    const slug = text(city?.slug);
    const path = text(city?.path);
    if (!city || !slug || !path) continue;
    const codes = Array.isArray(city.line_codes) ? city.line_codes.filter((c): c is string => typeof c === "string" && c !== "") : [];
    cities.set(slug, {
      slug,
      path,
      lineCodes: codes,
      stations: count(city.stations),
      lines: count(city.lines) || codes.length,
      bbox: bboxOf(city.bbox),
      center: centerOf(city.center),
    });
  }
  if (cities.size === 0) return { ok: false, error: "manifest lists no usable city" };
  const files = object(doc.files);
  const notice = object(files?.notice);
  return {
    ok: true,
    manifest: {
      format: GEO_FORMAT,
      schemaVersion: GEO_SCHEMA_VERSION,
      snapshot,
      builtAt: text(doc.built_at) ?? "",
      attribution: text(object(doc.license)?.attribution_text) ?? GEO_ATTRIBUTION,
      notice: text(notice?.path) ?? text(files?.notice),
      cities,
    },
  };
}

/** Whether the package draws this city at all. */
export function geoCityIn(manifest: GeoManifest, slug: string): GeoCityEntry | null {
  return manifest.cities.get(slug) ?? null;
}

/** One line of a city document: its catalog code and its geometry, as GeoJSON coordinates. */
export interface GeoLine {
  code: string;
  /** MultiLineString coordinates: one array of `[lon, lat]` per track segment. */
  segments: [number, number][][];
}

/** One station of a city document: its name, its point and the catalog lines that call at it. */
export interface GeoStation {
  name: string;
  position: [number, number];
  lineCodes: string[];
}

/** A city document as the display uses it. */
export interface GeoCity {
  lines: GeoLine[];
  stations: GeoStation[];
  /** The extent of everything drawn, or null when the document carried no usable coordinate. */
  bbox: GeoBBox | null;
}

/** Why a city document was refused, or what it draws. */
export type GeoCityResult = { ok: true; city: GeoCity } | { ok: false; error: string };

const point = (raw: unknown): [number, number] | null => {
  if (!Array.isArray(raw) || raw.length < 2) return null;
  const [lon, lat] = raw;
  if (typeof lon !== "number" || typeof lat !== "number" || !Number.isFinite(lon) || !Number.isFinite(lat)) return null;
  if (Math.abs(lat) > 90 || Math.abs(lon) > 180) return null;
  return [lon, lat];
};

/** A line's coordinates as segments of at least two points: anything shorter is a point, not a track. */
function segmentsOf(geometry: Json): [number, number][][] | null {
  const type = text(geometry.type);
  const coordinates = geometry.coordinates;
  if (!Array.isArray(coordinates)) return null;
  const parts = type === "LineString" ? [coordinates] : type === "MultiLineString" ? coordinates : null;
  if (!parts) return null;
  const segments: [number, number][][] = [];
  for (const part of parts) {
    if (!Array.isArray(part)) continue;
    const line: [number, number][] = [];
    for (const raw of part) {
      const p = point(raw);
      if (p) line.push(p);
    }
    if (line.length >= 2) segments.push(line);
  }
  return segments.length > 0 ? segments : null;
}

/**
 * Reads a city document. Line features are joined to the catalog by `line_code`; a feature without one is dropped,
 * because the display cannot name it. A station keeps the codes it names. Nothing here knows the catalog: matching
 * a code to a line, and deciding which line is drawn on top, is {@link planLinePaint}'s job.
 */
export function parseGeoCity(raw: unknown): GeoCityResult {
  const doc = object(raw);
  if (!doc || text(doc.type) !== "FeatureCollection" || !Array.isArray(doc.features)) return { ok: false, error: "city document is not a FeatureCollection" };
  const lines: GeoLine[] = [];
  const stations: GeoStation[] = [];
  let west = Infinity, south = Infinity, east = -Infinity, north = -Infinity;
  const extend = ([lon, lat]: [number, number]) => {
    if (lon < west) west = lon;
    if (lon > east) east = lon;
    if (lat < south) south = lat;
    if (lat > north) north = lat;
  };
  for (const item of doc.features) {
    const feature = object(item);
    const properties = object(feature?.properties);
    const geometry = object(feature?.geometry);
    if (!properties || !geometry) continue;
    if (text(properties.kind) === "line") {
      const code = text(properties.line_code);
      const segments = segmentsOf(geometry);
      if (!code || !segments) continue;
      for (const segment of segments) for (const p of segment) extend(p);
      lines.push({ code, segments });
    } else if (text(properties.kind) === "station") {
      const position = point(geometry.coordinates);
      if (!position) continue;
      const codes = Array.isArray(properties.line_codes) ? properties.line_codes.filter((c): c is string => typeof c === "string" && c !== "") : [];
      extend(position);
      stations.push({ name: text(properties.name) ?? "", position, lineCodes: codes });
    }
  }
  if (lines.length === 0) return { ok: false, error: "city document draws no line" };
  const bbox: GeoBBox | null = Number.isFinite(west) ? [west, south, east, north] : null;
  return { ok: true, city: { lines, stations, bbox } };
}

/**
 * Which band of the drawing a line belongs to, bottom to top: `unknown` (a code the catalog does not have), `muted`
 * (hidden by the page's filter), `base` (the rest of the network), `focus` (what the page's filter keeps, when the
 * filter narrows the network) and `ridden` (what the reader has ridden).
 *
 * Painting the ridden lines last is what keeps a through-running overlap (Beijing 1 and Batong, Shenzhen 2 and 8,
 * Suzhou 3 and 11) from hiding the ridden line under the unridden one: a map has no z-index per feature, only the
 * order in which its layers were added, so the order here is the order the layers are stacked in.
 */
export type LineTier = "unknown" | "muted" | "base" | "focus" | "ridden";

/** The tiers from the bottom of the stack to the top. */
export const LINE_TIERS: readonly LineTier[] = ["unknown", "muted", "base", "focus", "ridden"];

/** One line of a city as the map paints it. */
export interface PlannedLine {
  code: string;
  tier: LineTier;
}

/** The page's own filter, when it has one that the map can reflect. */
export type LineFilter = "all" | "ridden" | "todo";

/**
 * Plans the band of every line of a city.
 *
 * `ridden` is the set of codes this city's reader has ridden, or null when nobody is signed in (or no record of theirs
 * touches this city) — then nothing is marked as ridden or muted and the whole network is drawn at full strength,
 * because a reader browsing a city should see its network, not a faded copy of it. `filter` is the city page's own
 * "全部 / 已坐过 / 未坐过" switch: the lines it keeps are drawn at full strength and the ones it hides recede, so the
 * map says the same thing as the list below it while still showing the shape of the whole network.
 */
export function planLinePaint(geoCodes: readonly string[], catalog: ReadonlySet<string>, options: { ridden: ReadonlySet<string> | null; filter?: LineFilter } = { ridden: null }): PlannedLine[] {
  const filter = options.filter ?? "all";
  const ridden = options.ridden;
  const plan: PlannedLine[] = [];
  for (const code of new Set(geoCodes)) {
    if (!catalog.has(code)) {
      plan.push({ code, tier: "unknown" });
      continue;
    }
    if (ridden === null) {
      plan.push({ code, tier: "base" });
      continue;
    }
    const isRidden = ridden.has(code);
    if (filter !== "all" && (filter === "ridden") !== isRidden) {
      plan.push({ code, tier: "muted" });
      continue;
    }
    if (isRidden) plan.push({ code, tier: "ridden" });
    // A narrowing filter keeps the lines it shows at full strength; without one, the unridden lines recede.
    else plan.push({ code, tier: filter === "all" ? "base" : "focus" });
  }
  return plan;
}

/** The lines of a plan in drawing order: bottom tier first, and within a tier the order the document gave them. */
export function linesInDrawOrder(plan: readonly PlannedLine[]): PlannedLine[] {
  return LINE_TIERS.flatMap((tier) => plan.filter((line) => line.tier === tier));
}

/** How a line is drawn, given its band and whether the reader has a ride set at all. */
export interface LineStyle {
  color: string;
  opacity: number;
  width: number;
  /** `true` for a line drawn at full strength: a ridden one, or any known one when nobody has a ride set. */
  highlighted: boolean;
}

/** The neutral grey of a code the catalog does not have: visible, never mistaken for a line's own colour. */
export const GEO_UNKNOWN_COLOR = "#8a9490";
/** The colour used when a catalog line carries no usable `#RRGGBB` (the catalog requires one; this is a guard). */
export const GEO_FALLBACK_COLOR = "#5b6660";
const HEX = /^#[0-9a-f]{6}$/i;

/**
 * The paint of one line. A ridden line is the catalog colour, opaque and wide; an unridden one is thinner and
 * partly transparent, so the ridden ones read first. With no ride set (`hasRideSet: false`) every known line is
 * drawn as a ridden one would be, which is the visitor's view. A muted line is fainter still, because the page's
 * filter is hiding it, but it stays visible: the map is a picture of the network, not of the filter. An unknown code
 * is neutral grey and always thin: it is geometry the catalog cannot name, so it must not compete with a real line.
 */
export function lineStyle(color: string, options: { tier: LineTier; hasRideSet: boolean }): LineStyle {
  const paint = HEX.test(color) ? color : GEO_FALLBACK_COLOR;
  switch (options.tier) {
    case "unknown":
      return { color: GEO_UNKNOWN_COLOR, opacity: 0.5, width: 1.4, highlighted: false };
    case "muted":
      return { color: paint, opacity: 0.14, width: 1.4, highlighted: false };
    case "ridden":
      return { color: paint, opacity: 1, width: 3.4, highlighted: true };
    case "focus":
      // What the page's filter keeps, drawn like a ridden line: the map says what the list says.
      return { color: paint, opacity: 1, width: 3.4, highlighted: true };
    case "base":
      // Without a ride set there is nothing to recede from: the visitor sees the whole network at full strength.
      return options.hasRideSet
        ? { color: paint, opacity: 0.34, width: 1.8, highlighted: false }
        : { color: paint, opacity: 1, width: 3.4, highlighted: true };
  }
}

/** How much wider a line is drawn at a zoom: lines are screen pixels, so a network that fills the viewport at 10 is a solid block at 7. */
export function lineWidthAt(zoom: number): number {
  if (zoom < 8) return 0.75;
  if (zoom < 11) return 1;
  if (zoom < 13) return 1.25;
  return 1.5;
}

/** Station dots and their names appear only from this zoom: below it, thousands of labels are a grey smear. */
export const GEO_STATION_MIN_ZOOM = 12;

/** Whether station dots and names are drawn at a zoom. */
export const stationsVisibleAt = (zoom: number): boolean => zoom >= GEO_STATION_MIN_ZOOM;

/**
 * The view of a city's network: its document's extent, or the manifest's, or the catalog position as one point.
 * Padding is the map's job, not this function's; what it decides is what to fit, so a city whose catalog centre
 * sits away from its network (Macau, Jinhua) still opens on the lines rather than on empty ground.
 */
export function fitExtent(bbox: GeoBBox | null | undefined, center: readonly [number, number] | null | undefined): GeoBBox | null {
  if (bbox) return bbox;
  if (center && Number.isFinite(center[0]) && Number.isFinite(center[1])) return [center[0], center[1], center[0], center[1]];
  return null;
}

/** What the map says under itself once the network is on it: which geometry is OpenStreetMap's and which is the site's. */
export const GEO_NOTE = "线网与站点几何来自 OpenStreetMap（ODbL 1.0）；线路名称、编号、色值与已坐过/未坐过状态来自本站的线路目录与乘坐记录。图上可能与目录不完全一致。";

/** The note while the network is being read or after it failed: the base map's own, unchanged. */
export const GEO_NOTE_PLAIN = "这是城市的地理底图，不含本站的线路与乘坐记录；图上的轨道与站点来自 OpenStreetMap，可能与线路目录不同。";
