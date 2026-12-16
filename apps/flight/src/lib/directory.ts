// The read model of the global airport directory (docs/flight/airport-directory.md, docs/flight/web.md). It is this
// app's own type, mapped from `bff.flight.v1.AirportDirectoryService`. Source fields stay the strings the source
// published: "" means the source has no value, and nothing is derived (no timezone, no default coordinates).

/** One directory record. Numbers are kept as the source's text. */
export interface DirectoryAirport {
  /** The upstream (OurAirports) id: the stable identity. IATA and ICAO codes can be empty or shared. */
  sourceId: string;
  ident: string;
  /** The source type: large_airport, medium_airport, small_airport, heliport, seaplane_base, balloonport, closed. */
  type: string;
  name: string;
  latitudeDeg: string;
  longitudeDeg: string;
  elevationFt: string;
  isoCountry: string;
  isoRegion: string;
  municipality: string;
  /** The source's own "yes"/"no" claim, not verified. */
  scheduledService: string;
  icaoCode: string;
  iataCode: string;
  /** GPS and local codes are different codes: never shown as an ICAO code. */
  gpsCode: string;
  localCode: string;
  homeLink: string;
  wikipediaLink: string;
  /** True when the record is in the default passenger scope of this snapshot. */
  inDefaultScope: boolean;
  countryName: string;
  regionName: string;
}

export interface DirectorySource {
  table: string;
  url: string;
  license: string;
  licenseUrl: string;
  retrievedAt: string;
  inputSha256: string;
  rows: number;
}

/** The snapshot an answer came from. */
export interface DirectoryInfo {
  snapshotId: string;
  airportCount: number;
  defaultScopeAirportCount: number;
  dataDictionaryUrl: string;
  sources: DirectorySource[];
}

export type DirectoryAvailability =
  | { kind: "ready"; info: DirectoryInfo }
  /** The service has no directory configured: the page says so; the pilot queries are unaffected. */
  | { kind: "not_configured" }
  /** A version is configured but failed verification and is not served. */
  | { kind: "unavailable" }
  /** The BFF answered that it has no such method (an older BFF, before the directory existed): same as not configured for the reader. */
  | { kind: "not_offered" };

/** The longest the page waits for the directory probe; a probe that does not answer in time is "could not ask". */
export const PROBE_TIMEOUT_MS = 5_000;

export type DirectoryScope = "passenger" | "all";
export type DirectoryCodeField = "any" | "iata" | "icao";

/** Every condition the reader can set. They all apply together. */
export interface DirectoryFilters {
  scope: DirectoryScope;
  q: string;
  country: string;
  region: string;
  type: string;
  code: string;
  field: DirectoryCodeField;
}

export const EMPTY_FILTERS: DirectoryFilters = { scope: "passenger", q: "", country: "", region: "", type: "", code: "", field: "any" };

export interface DirectoryPage {
  airports: DirectoryAirport[];
  /** Matches of the whole query, not of this page. */
  totalMatches: number;
  /** Empty on the last page. Held in memory only: it is bound to the snapshot and the query. */
  nextPageToken: string;
  info: DirectoryInfo;
}

export interface DirectoryRecord {
  airport: DirectoryAirport;
  info: DirectoryInfo;
}

export const MAX_DIRECTORY_QUERY = 100;
const COUNTRY_RE = /^[A-Za-z]{2}$/;
const REGION_RE = /^[A-Za-z0-9]{1,8}(-[A-Za-z0-9]{1,8}){1,2}$/;
const CODE_RE = /^[A-Za-z0-9-]{1,20}$/;

/** What the filters are missing or got wrong, in words; null when they can be sent. Nothing invalid is sent. */
export function filterProblem(f: DirectoryFilters): string | null {
  if (f.q.length > MAX_DIRECTORY_QUERY) return "关键词太长，请缩短到 100 个字符以内";
  if (f.country && !COUNTRY_RE.test(f.country)) return "国家或地区代码是两个字母，例如 JP";
  if (f.region && !REGION_RE.test(f.region)) return "行政区代码的格式像 US-CA";
  if (f.code && !CODE_RE.test(f.code)) return "机场代码最多 20 位字母、数字或连字符";
  return null;
}

export function normalizeFilters(f: DirectoryFilters): DirectoryFilters {
  const text = (value: string) => value.trim().replace(/\s+/g, " ");
  return {
    scope: f.scope,
    q: text(f.q),
    country: f.country.trim().toUpperCase(),
    region: f.region.trim().toUpperCase(),
    type: f.type,
    code: f.code.trim().toUpperCase(),
    field: f.code.trim() ? f.field : "any",
  };
}

/** A stable text for a set of filters: the identity of one result list. */
export function filtersKey(f: DirectoryFilters): string {
  return JSON.stringify([f.scope, f.q, f.country, f.region, f.type, f.code, f.field]);
}

export function hasAdvancedFilters(f: DirectoryFilters): boolean {
  return f.country !== "" || f.region !== "" || f.type !== "" || f.code !== "" || f.scope === "all";
}

/** The types the source uses, in the words the page shows. Unknown types are shown as the source wrote them. */
const TYPE_LABEL: Record<string, string> = {
  large_airport: "大型机场",
  medium_airport: "中型机场",
  small_airport: "小型机场",
  heliport: "直升机场",
  seaplane_base: "水上机场",
  balloonport: "热气球场",
  closed: "已关闭",
};

export const DEFAULT_SCOPE_TYPES = ["large_airport", "medium_airport", "small_airport"];
export const ALL_SCOPE_TYPES = [...DEFAULT_SCOPE_TYPES, "heliport", "seaplane_base", "balloonport", "closed"];

export function typeLabel(type: string): string {
  return TYPE_LABEL[type] ?? (type ? `类型：${type}` : "类型未提供");
}

export function isClosed(a: DirectoryAirport): boolean {
  return a.type === "closed";
}

export function hasCodes(a: DirectoryAirport): boolean {
  return a.iataCode !== "" || a.icaoCode !== "";
}

/** Only an https address is a link; any other value is shown as plain text, unverified. */
export function httpsLink(value: string): string | null {
  try {
    const url = new URL(value);
    return url.protocol === "https:" && !url.username && !url.password ? url.href : null;
  } catch {
    return null;
  }
}

/** A source id that can go in an address: the canonical positive decimal the service accepts. */
export function isSourceId(value: string): boolean {
  return /^[1-9][0-9]{0,19}$/.test(value);
}

/** A coordinate the source gave as text, shown with its hemisphere, or null when it is not a usable number. */
export function coordinate(text: string, axis: "lat" | "lon"): string | null {
  if (text.trim() === "") return null;
  const n = Number(text);
  const limit = axis === "lat" ? 90 : 180;
  if (!Number.isFinite(n) || Math.abs(n) > limit) return null;
  const hemi = axis === "lat" ? (n < 0 ? "南纬" : "北纬") : n < 0 ? "西经" : "东经";
  return `${Math.abs(n).toFixed(4)}° ${hemi}`;
}
