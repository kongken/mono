// The synthetic global airport directory: made-up records answered in the browser with the rules the internal
// flight service documents (docs/flight/airport-directory.md): a default passenger scope (scheduled large, medium and
// small airports) and an explicit all-types scope, conditions that all apply together, a total order (folded name,
// then source id), and page tokens bound to the snapshot and the query. Like the other synthetic services it exists
// only for the browser tests, it is imported only by a build that asks for VITE_FLIGHT_SOURCE=test-fixture
// (src/lib/source.ts), and it is never part of a build for a real service. Every name starts with "Synthetic". The playwright specs steer it through `window.__flightFake`.

import { filtersKey, type DirectoryAirport, type DirectoryAvailability, type DirectoryFilters, type DirectoryInfo } from "../lib/directory.ts";
import { AirportQueryError, type DirectoryQuery } from "../lib/query.ts";
import type { FakeControls } from "./synthetic-query.ts";

const PAGE = 50;

function record(id: number, name: string, type: string, extra: Partial<DirectoryAirport> = {}): DirectoryAirport {
  const scheduled = extra.scheduledService ?? "yes";
  const passenger = scheduled === "yes" && ["large_airport", "medium_airport", "small_airport"].includes(type);
  return {
    sourceId: String(id),
    ident: extra.ident ?? `ZZ-${String(id).padStart(4, "0")}`,
    type,
    name,
    latitudeDeg: "1.5",
    longitudeDeg: "2.5",
    elevationFt: "",
    isoCountry: "ZZ",
    isoRegion: "ZZ-1",
    municipality: "",
    scheduledService: scheduled,
    icaoCode: "",
    iataCode: "",
    gpsCode: "",
    localCode: "",
    homeLink: "",
    wikipediaLink: "",
    inDefaultScope: passenger,
    countryName: "",
    regionName: "",
    ...extra,
  };
}

const NAMED: DirectoryAirport[] = [
  record(1, "Synthetic Alpha International", "large_airport", { municipality: "Alphaville", iataCode: "SAA", icaoCode: "ZSAA", ident: "ZSAA", gpsCode: "ZSAA", countryName: "Zedland", regionName: "Zed North", elevationFt: "13", homeLink: "https://synthetic.example/alpha", wikipediaLink: "http://synthetic.example/wiki-alpha" }),
  record(2, "Synthetic Beta Regional", "medium_airport", { municipality: "Betaburg", iataCode: "SBB", icaoCode: "ZSBB", ident: "ZSBB", isoRegion: "ZZ-2", countryName: "Zedland", regionName: "Zed South" }),
  record(3, "Synthetic Gamma Closed", "closed", { municipality: "Gammaton", iataCode: "SCC", icaoCode: "ZSCC", ident: "ZSCC", countryName: "Zedland" }),
  record(4, "Synthetic Delta Heliport", "heliport", { municipality: "Alphaville", scheduledService: "no", gpsCode: "ZH04", localCode: "H4", countryName: "Zedland" }),
  record(5, "Synthetic Epsilon Field", "small_airport", { scheduledService: "no", gpsCode: "ZSAA", localCode: "EP1", isoRegion: "ZZ-2", countryName: "Zedland" }),
  record(6, "Synthetic Dup One", "medium_airport", { municipality: "Dupone", iataCode: "DUP", icaoCode: "ZDUA", ident: "ZDUA", countryName: "Zedland" }),
  record(7, "Synthetic Dup Two", "medium_airport", { municipality: "Duptwo", iataCode: "DUP", icaoCode: "YDUB", ident: "YDUB", isoCountry: "YY", isoRegion: "YY-1", countryName: "Yonland" }),
  record(8, "Synthetic Waters Seaplane Base", "seaplane_base", { municipality: "Waterton", isoCountry: "YY", isoRegion: "YY-1", countryName: "Yonland" }),
  record(9, "Synthetic Hotel Heliport", "heliport", { municipality: "Hoteltown", iataCode: "SHH", countryName: "Zedland" }),
  record(10, "Synthetic Tokyo Haneda", "large_airport", { municipality: "Tokyo", isoCountry: "JP", isoRegion: "JP-13", iataCode: "SHD", icaoCode: "RJTX", ident: "RJTX", countryName: "Japan", regionName: "Tokyo" }),
  record(11, "Synthetic Tokyo Water Heliport", "heliport", { municipality: "Tokyo", isoCountry: "JP", isoRegion: "JP-13", countryName: "Japan", regionName: "Tokyo" }),
  record(12, "Synthetic Tokyo Closed Strip", "closed", { municipality: "Tokyo", isoCountry: "JP", isoRegion: "JP-13", countryName: "Japan", regionName: "Tokyo" }),
  // The pilot link's positive case: the same upstream id as the pilot's HKG (26535), so the two catalogues join on it
  // even though every other field here is the directory's own.
  record(26535, "Synthetic Hong Kong International Airport", "large_airport", { municipality: "Hong Kong", isoCountry: "HK", isoRegion: "HK-HK", iataCode: "HKG", icaoCode: "VHHH", ident: "VHHH", countryName: "Hong Kong", regionName: "Hong Kong" }),
  // The interference the link must ignore: the pilot's name with another id, the pilot's IATA code with another id, a
  // record whose ident is the pilot's ICAO code, and a closed record sharing the pilot's SZX id.
  record(910001, "Synthetic Hong Kong International Airport (copy)", "large_airport", { municipality: "Hong Kong", isoCountry: "HK", isoRegion: "HK-HK", iataCode: "ZHK", icaoCode: "ZHKX", ident: "ZHKX", countryName: "Hong Kong", regionName: "Hong Kong" }),
  record(910002, "Synthetic Kowloon Bay Heliport", "heliport", { municipality: "Hong Kong", isoCountry: "HK", isoRegion: "HK-HK", iataCode: "HKG", countryName: "Hong Kong", regionName: "Hong Kong" }),
  record(910003, "Synthetic Tuen Mun Strip", "small_airport", { municipality: "Hong Kong", isoCountry: "HK", isoRegion: "HK-HK", ident: "VHHH", countryName: "Hong Kong", regionName: "Hong Kong" }),
  record(27198, "Synthetic Shenzhen Closed Strip", "closed", { municipality: "Shenzhen", isoCountry: "CN", isoRegion: "CN-GD", iataCode: "SZX", icaoCode: "ZGSZ", ident: "ZGSZ", countryName: "China", regionName: "Guangdong" }),
];

// A bulk of default-scope airports, to page: 120 + 5 named = 125 in the default scope, three pages of 50.
const BULK: DirectoryAirport[] = Array.from({ length: 120 }, (_, i) =>
  record(100 + i, `Synthetic Bulk ${String(i + 1).padStart(3, "0")}`, "small_airport", { municipality: "Bulkton", isoCountry: "YY", isoRegion: "YY-1", countryName: "Yonland" }),
);

const fold = (text: string) => text.trim().replace(/\s+/g, " ").toLowerCase();

export const SYNTHETIC_DIRECTORY: DirectoryAirport[] = [...NAMED, ...BULK].sort((a, b) => {
  const byName = fold(a.name).localeCompare(fold(b.name));
  return byName !== 0 ? byName : Number(a.sourceId) - Number(b.sourceId);
});

function infoFor(controls: FakeControls): DirectoryInfo {
  return {
    snapshotId: `synthetic-snapshot-${controls.directorySnapshot ?? "1"}`.padEnd(64, "0"),
    airportCount: SYNTHETIC_DIRECTORY.length,
    defaultScopeAirportCount: SYNTHETIC_DIRECTORY.filter((a) => a.inDefaultScope).length,
    dataDictionaryUrl: "",
    sources: ["airports", "countries", "regions"].map((table) => ({
      table,
      url: `https://synthetic.example/${table}.csv`,
      license: "仅用于测试",
      licenseUrl: "",
      retrievedAt: "2026-12-14",
      inputSha256: "a".repeat(64),
      rows: table === "airports" ? SYNTHETIC_DIRECTORY.length : 3,
    })),
  };
}

function matches(a: DirectoryAirport, f: DirectoryFilters): boolean {
  if (f.scope === "passenger" && !a.inDefaultScope) return false;
  if (f.q && !fold(a.name).includes(fold(f.q)) && !fold(a.municipality).includes(fold(f.q))) return false;
  if (f.country && a.isoCountry !== f.country.toUpperCase()) return false;
  if (f.region && a.isoRegion !== f.region.toUpperCase()) return false;
  if (f.type && a.type !== f.type) return false;
  if (f.code) {
    const code = f.code.toUpperCase();
    const hit = f.field === "iata" ? a.iataCode === code : f.field === "icao" ? a.icaoCode === code : a.iataCode === code || a.icaoCode === code || a.ident === code;
    if (!hit) return false;
  }
  return true;
}

export function createSyntheticDirectoryQuery(): DirectoryQuery {
  const controls = (): FakeControls => (window.__flightFake ??= {});

  async function gate(call: string, signal: AbortSignal | undefined): Promise<FakeControls> {
    const c = controls();
    (c.calls ??= []).push(call);
    if (c.delayMs) {
      await new Promise<void>((resolve, reject) => {
        const timer = setTimeout(resolve, c.delayMs);
        signal?.addEventListener("abort", () => {
          clearTimeout(timer);
          reject(new DOMException("aborted", "AbortError"));
        });
      });
    }
    if (signal?.aborted) throw new DOMException("aborted", "AbortError");
    if (c.down) throw new AirportQueryError("unavailable");
    // `failNext` counts the reads a spec steers (searches and details); the page's own probe at load must not use them up.
    if (c.failNext && c.failNext > 0 && call !== "GetDirectoryInfo") {
      c.failNext -= 1;
      throw new AirportQueryError("unavailable");
    }
    return c;
  }

  /** The directory's own state: not configured and unavailable answer only the directory methods. */
  function requireReady(c: FakeControls) {
    if (c.directory === "not_configured" || c.directory === "not_offered") throw new AirportQueryError("not_configured");
    if (c.directory === "unavailable") throw new AirportQueryError("unavailable");
  }

  return {
    async getInfo(signal): Promise<DirectoryAvailability> {
      const c = await gate("GetDirectoryInfo", signal);
      if (c.directoryProbeDelayMs) await new Promise<void>((resolve) => setTimeout(resolve, c.directoryProbeDelayMs));
      if (c.directoryProbe === "fail") throw new AirportQueryError("unavailable");
      if (c.directoryProbe === "stall") {
        await new Promise<never>((_, reject) => signal?.addEventListener("abort", () => reject(new DOMException("aborted", "AbortError"))));
      }
      if (c.directory === "not_offered") return { kind: "not_offered" };
      if (c.directory === "not_configured") return { kind: "not_configured" };
      if (c.directory === "unavailable") return { kind: "unavailable" };
      return { kind: "ready", info: infoFor(c) };
    },
    async search(filters, pageToken, signal) {
      const c = await gate(`SearchDirectoryAirports:${filtersKey(filters)}${pageToken ? `|${pageToken}` : ""}`, signal);
      requireReady(c);
      const info = infoFor(c);
      let offset = 0;
      if (pageToken) {
        if (c.directoryExpireToken) {
          c.directoryExpireToken = false;
          throw new AirportQueryError("expired_token");
        }
        const [snapshot, key, position] = pageToken.split("~");
        // Bound to the snapshot and the query, as the real token is.
        if (snapshot !== info.snapshotId || key !== filtersKey(filters)) throw new AirportQueryError("expired_token");
        offset = Number(position);
        if (!Number.isInteger(offset) || offset < 0) throw new AirportQueryError("invalid");
      }
      const all = SYNTHETIC_DIRECTORY.filter((a) => matches(a, filters));
      const page = all.slice(offset, offset + PAGE);
      const next = offset + PAGE < all.length ? `${info.snapshotId}~${filtersKey(filters)}~${offset + PAGE}` : "";
      return { airports: page, totalMatches: all.length, nextPageToken: next, info };
    },
    async getAirport(sourceId, signal) {
      const c = await gate(`GetDirectoryAirport:${sourceId}`, signal);
      requireReady(c);
      const airport = SYNTHETIC_DIRECTORY.find((a) => a.sourceId === sourceId);
      if (!airport) throw new AirportQueryError("not_found");
      return { airport, info: infoFor(c) };
    },
  };
}
