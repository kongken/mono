import { geoPackageUrl, parseGeoCity, parseGeoManifest, type GeoCity, type GeoCityEntry, type GeoManifest } from "./geo-package.ts";

/**
 * Reading the static geographic package over the network.
 *
 * Every request is anonymous: `credentials: "omit"` is written at each call site, not left to a default, so the
 * OzID / BFF session Cookie cannot travel to a static hosting host. The package is public data served from a host
 * this build names, and nothing about the reader is sent to it.
 */

/** How a read ended: the data, or why it could not be used. A reader shows the reason and offers a retry. */
export type GeoRead<T> = { ok: true; value: T } | { ok: false; error: string };

/** The fetch a read goes through: the platform's own, or a test's table. */
export type GeoFetch = typeof fetch;

/** How a read may be tuned: which fetch, and how long one file may take. */
export interface GeoReadOptions {
  fetch?: GeoFetch;
  timeoutMs?: number;
}

/** Why a read failed, in the reader's own words: the status for an HTTP failure, or a plain reason otherwise. */
export type GeoFailure = "missing" | "unavailable" | "timeout" | "offline" | "malformed";

/** How long one package file may take. A static file from a CDN is fast; anything slower is a host that is not answering. */
export const GEO_TIMEOUT_MS = 12000;

/** The failure a read ended in, for the component to phrase. */
export interface GeoError {
  kind: GeoFailure;
  /** The HTTP status, when there was one. */
  status?: number;
  /** What went wrong with the document itself, when it arrived but could not be read. */
  detail?: string;
}

const message = (e: GeoError): string => {
  switch (e.kind) {
    case "missing": return e.status === 404 ? "地理包不存在" : `地理包请求失败（HTTP ${e.status ?? "?"}）`;
    case "unavailable": return "地理包暂时不可用";
    case "timeout": return "地理包响应超时";
    case "offline": return "网络不通，无法读取地理包";
    case "malformed": return e.detail ?? "地理包内容无法解析";
  }
};

/** The failure as one line of text, for the map's notice. */
export const describeGeoError = (error: GeoError): string => message(error);

/** Reads one package file. `credentials: "omit"` is not negotiable here: it is the whole reason this is a module. */
async function readJson(url: string, fetchImpl: GeoFetch, timeoutMs: number): Promise<GeoRead<unknown>> {
  const controller = new AbortController();
  const timer = setTimeout(() => controller.abort(), timeoutMs);
  try {
    const response = await fetchImpl(url, {
      // Explicit, even though it is the default for a cross-origin GET: the session Cookie must never be offered.
      credentials: "omit",
      // No referrer either: the package host has no business knowing which page drew the map.
      referrerPolicy: "no-referrer",
      // The package is static and versioned by content; a cache is welcome, a cookie is not.
      cache: "default",
      signal: controller.signal,
    });
    if (!response.ok) return { ok: false, error: `HTTP ${response.status}` };
    try {
      return { ok: true, value: await response.json() };
    } catch {
      // A body that is not JSON is not the network's fault: the package itself is wrong.
      return { ok: false, error: JSON_BODY };
    }
  } catch (e) {
    return { ok: false, error: e instanceof Error ? e.message : String(e) };
  } finally {
    clearTimeout(timer);
  }
}

/** The marker for a body that arrived but is not JSON. */
const JSON_BODY = "a body that is not JSON";

/** Turns a failed read into the failure the reader sees, telling a missing package from an unreachable host. */
function classify(error: string): GeoError {
  if (error === JSON_BODY) return { kind: "malformed", detail: "地理包内容不是 JSON，无法解析" };
  const status = /^HTTP (\d{3})$/.exec(error);
  if (status) {
    const code = Number(status[1]);
    if (code === 404 || code === 410) return { kind: "missing", status: code };
    return { kind: "unavailable", status: code };
  }
  if (/abort|timeout|timed out/i.test(error)) return { kind: "timeout" };
  if (/failed to fetch|networkerror|load failed|network request failed/i.test(error)) return { kind: "offline" };
  return { kind: "unavailable" };
}

/**
 * The manifest of the package at `base`, or why it cannot be used. A manifest of another format, another schema or
 * with no usable city is `malformed`: the display falls back to the plain base map instead of drawing something it
 * cannot name.
 */
export async function loadGeoManifest(base: string, options: GeoReadOptions = {}): Promise<GeoRead<GeoManifest>> {
  const url = geoPackageUrl(base, "manifest.json");
  if (!url) return { ok: false, error: "地理包地址不可用" };
  const read = await readJson(url, options.fetch ?? globalThis.fetch, options.timeoutMs ?? GEO_TIMEOUT_MS);
  if (!read.ok) return { ok: false, error: describeGeoError(classify(read.error)) };
  const parsed = parseGeoManifest(read.value);
  return parsed.ok ? { ok: true, value: parsed.manifest } : { ok: false, error: describeGeoError({ kind: "malformed", detail: parsed.error }) };
}

/** One city's document, read from the path the manifest names for it. */
export async function loadGeoCity(base: string, entry: GeoCityEntry, options: GeoReadOptions = {}): Promise<GeoRead<GeoCity>> {
  const url = geoPackageUrl(base, entry.path);
  if (!url) return { ok: false, error: describeGeoError({ kind: "malformed", detail: "地理包里这座城市的路径不可用" }) };
  const read = await readJson(url, options.fetch ?? globalThis.fetch, options.timeoutMs ?? GEO_TIMEOUT_MS);
  if (!read.ok) return { ok: false, error: describeGeoError(classify(read.error)) };
  const parsed = parseGeoCity(read.value);
  return parsed.ok ? { ok: true, value: parsed.city } : { ok: false, error: describeGeoError({ kind: "malformed", detail: parsed.error }) };
}

/**
 * A cache of one page's reads, so opening the map again — or a second city of the same package — does not fetch the
 * manifest twice. It lives as long as the page: the manifest is a small, revalidated file, and a reload is the
 * reader's way to pick up a new snapshot.
 */
export interface GeoCache {
  /** The manifest, once read; a failed read is not kept, so a retry asks again. */
  manifest?: GeoManifest;
  /** City documents by slug; a failed read is not kept either. */
  cities: Map<string, GeoCity>;
  /** The read in flight, so two callers share one request rather than racing. */
  pending?: Promise<GeoRead<GeoManifest>>;
}

export const createGeoCache = (): GeoCache => ({ cities: new Map() });

/**
 * The manifest from the cache, or read now and kept. A failed read is returned but not cached: the map's retry must
 * reach the host again rather than replay the failure for the life of the page.
 */
export async function cachedGeoManifest(cache: GeoCache, base: string, options: GeoReadOptions = {}): Promise<GeoRead<GeoManifest>> {
  if (cache.manifest) return { ok: true, value: cache.manifest };
  if (!cache.pending) {
    cache.pending = loadGeoManifest(base, options).then((read) => {
      if (read.ok) cache.manifest = read.value;
      return read;
    }).finally(() => {
      cache.pending = undefined;
    });
  }
  return cache.pending;
}

/** One city's document from the cache, or read now and kept. */
export async function cachedGeoCity(cache: GeoCache, base: string, entry: GeoCityEntry, options: GeoReadOptions = {}): Promise<GeoRead<GeoCity>> {
  const kept = cache.cities.get(entry.slug);
  if (kept) return { ok: true, value: kept };
  const read = await loadGeoCity(base, entry, options);
  if (read.ok) cache.cities.set(entry.slug, read.value);
  return read;
}
