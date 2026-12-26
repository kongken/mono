// The synthetic airport service: made-up catalogue snapshot, answered in the browser with the same rules the
// internal flight service documents (docs/flight/service.md). It exists only for the browser tests and for
// looking at the layout, it is imported only by a build that asks for VITE_FLIGHT_SOURCE=test-fixture
// (src/lib/source.ts), and it is never part of a build for a real service.
//
// The values are NOT the verified catalogue: the source says so, and the coordinates, zones and dates are test
// data. The playwright specs steer it through `window.__flightFake` (set before the page loads).

import type { Airport, CatalogInfo } from "../lib/airport.ts";
import { AirportQueryError, type AirportQuery } from "../lib/query.ts";

export interface FakeControls {
  /** The next N calls (of any method) fail with UNAVAILABLE. */
  failNext?: number;
  /** Every call fails with UNAVAILABLE while this is true (the directory's own service included). */
  down?: boolean;
  /** The pilot airport service alone fails with UNAVAILABLE while this is true (the directory keeps answering). */
  pilotDown?: boolean;
  /** Milliseconds every answer waits, to see the loading state. */
  delayMs?: number;
  /** Lower the result cap, to see the truncation note. */
  maxResults?: number;
  /** Answer without a source name, to see the "no source" display. */
  withoutSource?: boolean;
  /** Also serve the other pilot airports of the same-city / regional groups (MFM, PEK, PKX, PVG, SHA, NRT, HND, ICN, GMP). */
  moreAirports?: boolean;
  /** IATA codes whose coordinates are answered out of range (latitude 999), to see "distance unknown". */
  badCoordinates?: string[];
  /** IATA codes the catalogue does not hold at all (answered NOT_FOUND, and left out of lists). */
  hideCodes?: string[];
  /** `GetAirport` for these IATA codes fails with UNAVAILABLE (the airport's own page loads, a peer cannot). */
  failCodes?: string[];
  /** Every airline call answers "not configured" (the service has no airline catalogue; see synthetic-airline-query.ts). */
  airlinesNotConfigured?: boolean;
  /** What the global airport directory reports (see synthetic-directory-query.ts); `ready` when unset. */
  directory?: "ready" | "not_configured" | "unavailable" | "not_offered";
  /** How the directory probe (`GetDirectoryInfo`) itself fails, whatever `directory` says: it errors ("fail") or never answers ("stall"). */
  directoryProbe?: "fail" | "stall";
  /** The directory probe answers this many milliseconds late (the rest of the page does not wait for it). */
  directoryProbeDelayMs?: number;
  /** The next directory call that carries a page token is answered as "expired token" (ABORTED), once. */
  directoryExpireToken?: boolean;
  /** Changes the directory's snapshot id: page tokens issued before no longer match it. */
  directorySnapshot?: string;
  /** Every call that reached the fake: `GetAirport:HKG`, `ListAirports:hong`, `GetAirline:CX`, `ListAirlines:air`, `GetDirectoryInfo`, `SearchDirectoryAirports:<filters>`, `GetDirectoryAirport:4`. */
  calls?: string[];
}

declare global {
  interface Window {
    __flightFake?: FakeControls;
  }
}

const SYNTHETIC_AIRPORTS: Airport[] = [
  { sourceId: "26535", iataCode: "HKG", icaoCode: "VHHH", name: "Synthetic Hong Kong International Airport", serviceCity: "Hong Kong", countryCode: "HK", latitudeDeg: 22.308, longitudeDeg: 113.9185, timezone: "Asia/Hong_Kong" },
  { sourceId: "27198", iataCode: "SZX", icaoCode: "ZGSZ", name: "Synthetic Shenzhen Bao'an International Airport", serviceCity: "Shenzhen", countryCode: "CN", latitudeDeg: 22.6393, longitudeDeg: 113.8107, timezone: "Asia/Shanghai" },
  { sourceId: "27194", iataCode: "CAN", icaoCode: "ZGGG", name: "Synthetic Guangzhou Baiyun International Airport", serviceCity: "Guangzhou", countryCode: "CN", latitudeDeg: 23.3924, longitudeDeg: 113.2988, timezone: "Asia/Shanghai" },
  { sourceId: "26887", iataCode: "SIN", icaoCode: "WSSS", name: "Synthetic Singapore Changi Airport", serviceCity: "Singapore", countryCode: "SG", latitudeDeg: 1.3502, longitudeDeg: 103.9944, timezone: "Asia/Singapore" },
  { sourceId: "5528", iataCode: "TPE", icaoCode: "RCTP", name: "Synthetic Taiwan Taoyuan International Airport", serviceCity: "Taipei", countryCode: "TW", latitudeDeg: 25.0777, longitudeDeg: 121.2328, timezone: "Asia/Taipei" },
  // Test data: no verified zone, no serving city, and a southern/western position for the sign handling.
  { sourceId: "900001", iataCode: "ZZA", icaoCode: "ZZZA", name: "Synthetic Unverified Zone Airfield", serviceCity: "", countryCode: "AR", latitudeDeg: -34.5592, longitudeDeg: -58.4156, timezone: "unknown" },
];

// Test data for the same-city / regional groups (docs/flight/web.md), served only when a spec asks for them so the
// six-airport catalogue the other specs count stays as it is.
const MORE_AIRPORTS: Airport[] = [
  { sourceId: "27195", iataCode: "MFM", icaoCode: "VMMC", name: "Synthetic Macau International Airport", serviceCity: "Macau", countryCode: "MO", latitudeDeg: 22.1496, longitudeDeg: 113.5916, timezone: "Asia/Macau" },
  { sourceId: "28627", iataCode: "PEK", icaoCode: "ZBAA", name: "Synthetic Beijing Capital International Airport", serviceCity: "Beijing", countryCode: "CN", latitudeDeg: 40.0801, longitudeDeg: 116.5846, timezone: "Asia/Shanghai" },
  { sourceId: "28628", iataCode: "PKX", icaoCode: "ZBAD", name: "Synthetic Beijing Daxing International Airport", serviceCity: "Beijing", countryCode: "CN", latitudeDeg: 39.5098, longitudeDeg: 116.4105, timezone: "Asia/Shanghai" },
  { sourceId: "28721", iataCode: "PVG", icaoCode: "ZSPD", name: "Synthetic Shanghai Pudong International Airport", serviceCity: "Shanghai", countryCode: "CN", latitudeDeg: 31.1434, longitudeDeg: 121.8052, timezone: "Asia/Shanghai" },
  { sourceId: "28722", iataCode: "SHA", icaoCode: "ZSSS", name: "Synthetic Shanghai Hongqiao International Airport", serviceCity: "Shanghai", countryCode: "CN", latitudeDeg: 31.1979, longitudeDeg: 121.3363, timezone: "Asia/Shanghai" },
  { sourceId: "28219", iataCode: "NRT", icaoCode: "RJAA", name: "Synthetic Narita International Airport", serviceCity: "Tokyo", countryCode: "JP", latitudeDeg: 35.772, longitudeDeg: 140.3929, timezone: "Asia/Tokyo" },
  { sourceId: "28629", iataCode: "HND", icaoCode: "RJTT", name: "Synthetic Tokyo Haneda Airport", serviceCity: "Tokyo", countryCode: "JP", latitudeDeg: 35.5494, longitudeDeg: 139.7798, timezone: "Asia/Tokyo" },
  { sourceId: "28725", iataCode: "ICN", icaoCode: "RKSI", name: "Synthetic Incheon International Airport", serviceCity: "Seoul", countryCode: "KR", latitudeDeg: 37.4602, longitudeDeg: 126.4407, timezone: "Asia/Seoul" },
  { sourceId: "28726", iataCode: "GMP", icaoCode: "RKSS", name: "Synthetic Gimpo International Airport", serviceCity: "Seoul", countryCode: "KR", latitudeDeg: 37.5583, longitudeDeg: 126.7906, timezone: "Asia/Seoul" },
];

/** The airports this call can see: the six, plus the group members when asked, with out-of-range positions when asked. */
function airportsFor(controls: FakeControls): Airport[] {
  const all = controls.moreAirports ? [...SYNTHETIC_AIRPORTS, ...MORE_AIRPORTS] : SYNTHETIC_AIRPORTS;
  const bad = new Set(controls.badCoordinates ?? []);
  const hidden = new Set(controls.hideCodes ?? []);
  return all.filter((a) => !hidden.has(a.iataCode)).map((a) => (bad.has(a.iataCode) ? { ...a, latitudeDeg: 999 } : a));
}

function catalog(controls: FakeControls): CatalogInfo {
  return {
    sourceName: controls.withoutSource ? "" : "合成测试数据（不是真实机场目录）",
    sourceUrl: "",
    license: controls.withoutSource ? "" : "仅用于测试",
    sourceVersion: "synthetic-1",
    snapshotDate: "2026-12-01",
    retrievedAt: "2026-12-08",
    timezoneSourceName: "合成测试数据",
    timezoneSourceVersion: "synthetic-1",
    airportCount: airportsFor(controls).length,
  };
}

function withoutSnapshotDate(info: CatalogInfo): CatalogInfo {
  const { snapshotDate: _unused, ...rest } = info;
  return rest;
}

const fold = (text: string) => text.trim().replace(/\s+/g, " ").toLowerCase();

export function createSyntheticAirportQuery(): AirportQuery {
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
    if (c.down || c.pilotDown) throw new AirportQueryError("unavailable");
    if (c.failNext && c.failNext > 0) {
      c.failNext -= 1;
      throw new AirportQueryError("unavailable");
    }
    return c;
  }

  return {
    async getAirport(code, signal) {
      const c = await gate(`GetAirport:${code.value}`, signal);
      if (c.failCodes?.includes(code.value)) throw new AirportQueryError("unavailable");
      const airport = airportsFor(c).find((a) => (code.type === "iata" ? a.iataCode : a.icaoCode) === code.value);
      if (!airport) throw new AirportQueryError("not_found");
      // The unverified airfield also has no upstream snapshot date, to see an unset date.
      const info = catalog(c);
      return { airport, catalog: airport.iataCode === "ZZA" ? withoutSnapshotDate(info) : info };
    },
    async listAirports(request, signal) {
      const c = await gate(`ListAirports:${request.query}`, signal);
      const needle = fold(request.query);
      const cap = Math.min(c.maxResults ?? 100, 100);
      const limit = Math.min(request.limit && request.limit > 0 ? request.limit : 50, cap);
      const matches = airportsFor(c).filter((a) => needle === "" || fold(a.name).includes(needle) || fold(a.serviceCity).includes(needle)).sort((a, b) =>
        a.iataCode.localeCompare(b.iataCode),
      );
      return { airports: matches.slice(0, limit), totalMatches: matches.length, truncated: matches.length > limit, catalog: catalog(c) };
    },
  };
}
