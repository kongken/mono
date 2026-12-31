// A static geographic package served to the browser tests: the shape `docs/metro/osm-geo.md` publishes, with reserved
// example addresses only. No spec reaches a real package host.
import type { BrowserContext, Route } from "@playwright/test";

/** The reserved example host the package build points its address at. */
export const GEO_HOST = "geo.example.test";
export const GEO_BASE = `https://${GEO_HOST}/metro`;
/** The cookie planted for the package host: a request that carries it was not anonymous. */
export const GEO_COOKIE = { name: "geo_host_session", value: "must-never-be-sent" };

/** The snapshot directory the manifest points its cities at; a content hash in a real package. */
export const SNAPSHOT = "0f3a1c9d2b7e4a55";
export const manifestPath = "/metro/manifest.json";
export const cityPath = (slug: string) => `/metro/${SNAPSHOT}/${slug}.geojson`;

/** Shanghai, in the two lines the fake catalogue carries, with a station on each and a code the catalogue lacks. */
const shanghai = {
  type: "FeatureCollection",
  features: [
    {
      type: "Feature",
      properties: { kind: "line", line_code: "sh-1" },
      // Passes through the centre of the extent below, so a click at the middle of the fitted view lands on it.
      geometry: { type: "MultiLineString", coordinates: [[[121.40, 31.20], [121.45, 31.245], [121.50, 31.24]]] },
    },
    {
      type: "Feature",
      properties: { kind: "line", line_code: "sh-2" },
      geometry: { type: "MultiLineString", coordinates: [[[121.35, 31.19], [121.44, 31.22], [121.55, 31.26]]] },
    },
    // A code the catalogue does not have: drawn neutral grey, never in a catalogue colour.
    {
      type: "Feature",
      properties: { kind: "line", line_code: "sh-99" },
      geometry: { type: "MultiLineString", coordinates: [[[121.38, 31.30], [121.52, 31.28]]] },
    },
    {
      type: "Feature",
      properties: { kind: "station", name: "人民广场", line_codes: ["sh-1", "sh-2"] },
      geometry: { type: "Point", coordinates: [121.47, 31.23] },
    },
    {
      type: "Feature",
      properties: { kind: "station", name: "陆家嘴", line_codes: ["sh-2"] },
      geometry: { type: "Point", coordinates: [121.50, 31.24] },
    },
  ],
};

/** The manifest: the same fields a real package writes, trimmed to what a reader uses. */
export function manifest(cities: { slug: string; lineCodes: string[] }[] = [{ slug: "shanghai", lineCodes: ["sh-1", "sh-2", "sh-99"] }]) {
  return {
    format: "metro-osm-geo",
    schema_version: 1,
    built_at: "2026-12-31T09:00:00Z",
    snapshot: { id: SNAPSHOT, directory: SNAPSHOT, extracts: ["china-latest.osm.pbf"], replication_timestamp: "2026-12-30T21:21:26Z", writing_tools: ["osmium"] },
    source: { provider: "OpenStreetMap", copyright_url: "https://www.openstreetmap.org/copyright" },
    license: { id: "ODbL-1.0", url: "https://opendatacommons.org/licenses/odbl/1-0/", attribution_text: "© OpenStreetMap contributors · ODbL 1.0" },
    files: { notice: { path: "NOTICE" }, report: { path: "report.json" }, city_pattern: `${SNAPSHOT}/{city_slug}.geojson` },
    cities: cities.map((c) => ({
      slug: c.slug,
      path: `${SNAPSHOT}/${c.slug}.geojson`,
      line_codes: c.lineCodes,
      lines: c.lineCodes.length,
      stations: 2,
      bbox: [121.35, 31.19, 121.55, 31.30],
      center: [121.45, 31.245],
    })),
    totals: { cities: cities.length, lines: cities.reduce((n, c) => n + c.lineCodes.length, 0), stations: 2, bytes: 4096 },
  };
}

export type GeoBehaviour = "ok" | "fail" | "missing" | "abort" | "hang" | "malformed" | "wrong-format";

export interface GeoHost {
  /** How the manifest and the city documents are answered; change them between a failure and its retry. */
  mode: { manifest: GeoBehaviour; city: GeoBehaviour };
  counts: { manifest: number; city: number; control: number };
  /** The path of every request to the package host. */
  paths: string[];
  /** Every request to the package host that carried a Cookie, Authorization or similar header. */
  identified: string[];
  /** Whether the harness can see a cookie at all (a control request made with credentials). */
  sawControlCookie: boolean;
}

const cors = { "access-control-allow-origin": "*" };

/** Answer the package host and record who asked for what, and with which credentials. */
export async function serveGeoPackage(context: BrowserContext, origin: string, initial: Partial<GeoHost["mode"]> = {}): Promise<GeoHost> {
  const host: GeoHost = {
    mode: { manifest: "ok", city: "ok", ...initial },
    counts: { manifest: 0, city: 0, control: 0 },
    paths: [],
    identified: [],
    sawControlCookie: false,
  };
  const answer = (route: Route, mode: GeoBehaviour, body: unknown, type = "application/json") =>
    mode === "hang"
      ? new Promise<void>(() => {})
      : mode === "abort"
        ? route.abort()
        : mode === "missing"
          ? route.fulfill({ status: 404, headers: cors, body: "" })
          : mode === "fail"
            ? route.fulfill({ status: 500, headers: cors, body: "unavailable" })
            : route.fulfill({ contentType: type, headers: cors, body: typeof body === "string" ? body : JSON.stringify(body) });

  await context.route(`https://${GEO_HOST}/**`, async (route) => {
    const request = route.request();
    const url = new URL(request.url());
    const headers = await request.allHeaders();
    const carried = ["cookie", "authorization", "x-csrf-token", "proxy-authorization"].filter((name) => headers[name]);
    if (url.pathname === "/control") {
      host.counts.control++;
      host.sawControlCookie ||= Boolean(headers["cookie"]);
      return route.fulfill({ status: 204, headers: { ...cors, "access-control-allow-credentials": "true", "access-control-allow-origin": origin } });
    }
    host.paths.push(url.pathname);
    if (carried.length > 0) host.identified.push(`${url.pathname} (${carried.join(", ")})`);
    if (url.pathname === manifestPath) {
      host.counts.manifest++;
      const body = host.mode.manifest === "wrong-format" ? { ...manifest(), format: "metro-geo/9" } : host.mode.manifest === "malformed" ? "{not json" : manifest();
      return answer(route, host.mode.manifest === "wrong-format" || host.mode.manifest === "malformed" ? "ok" : host.mode.manifest, body);
    }
    if (url.pathname.startsWith(`/metro/${SNAPSHOT}/`) && url.pathname.endsWith(".geojson")) {
      host.counts.city++;
      const body = host.mode.city === "malformed" ? '{"type":"FeatureCollection","features":[]}' : shanghai;
      return answer(route, host.mode.city === "malformed" ? "ok" : host.mode.city, body, "application/geo+json");
    }
    return route.fulfill({ status: 404, headers: cors, body: "" });
  });
  return host;
}
