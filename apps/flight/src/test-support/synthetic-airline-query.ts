// The synthetic airline lookup sample: made-up airlines answered in the browser with the rules the internal
// flight service documents (docs/flight/service.md). Like the synthetic airports it exists only for the browser
// tests, it is imported only by a build that asks for VITE_FLIGHT_SOURCE=test-fixture (src/lib/source.ts), and it
// is never part of a build for a real service. Every name starts with "Synthetic" and every entity id is Q90000xxxx.
// The playwright specs steer it through `window.__flightFake` (the same controls as the airports) and the extra
// `airlinesNotConfigured`, which makes every airline call answer "not configured".

import type { Airline, AirlineCatalogInfo, Claim, Evidence } from "../lib/airline.ts";
import { AirportQueryError, type AirlineQuery } from "../lib/query.ts";
import type { FakeControls } from "./synthetic-query.ts";

const reviewed = "2026-12-01";
const evidence = (kind: string, asOf?: string): Evidence => ({ kind, sourceUrl: "https://synthetic-airlines.example/source", asOf, reviewedAt: reviewed });
const unknown: Claim = { value: "Unknown" };
const basis = (name: string): Claim => ({ value: `Synthetic sample entry: ${name}`, evidence: evidence("airport_official") });

function synthetic(id: number, name: string, iataCode: string | undefined, icaoCode: string | undefined, extra: Partial<Airline> = {}): Airline {
  return {
    wikidataId: `Q90000${String(id).padStart(4, "0")}`,
    name,
    iataCode,
    icaoCode,
    wikidataReviewedAt: reviewed,
    pilotBasis: basis(name),
    operatingModel: unknown,
    hubs: [],
    ...extra,
  };
}

export const SYNTHETIC_AIRLINES: Airline[] = [
  // Everything the real seed leaves unknown, to show "未知" and "未提供".
  synthetic(1, "Synthetic Harbour Airways", "ZH", "ZHB"),
  // A fully documented entry: a classification, a group and hubs, each with its own citation, one with an applicable date.
  synthetic(2, "Synthetic Lantern Air", "ZL", "ZLN", {
    operatingModel: { value: "LCC", evidence: evidence("airline_official", "2026-06-30") },
    group: { value: "Synthetic Lantern Group", evidence: evidence("group_disclosure") },
    hubs: [
      { value: "ZZA", evidence: evidence("airline_official", "2026-06-30") },
      { value: "ZZB", evidence: evidence("airline_official") },
    ],
  }),
  // No IATA designator at all (an entry may have only one of the two).
  synthetic(3, "Synthetic Orchid Charter", undefined, "ZOC"),
  // Also test data: a designator with a digit, and a name that contains another airline's name.
  synthetic(4, "Synthetic 5 Star Air", "5S", "ZFS"),
  synthetic(5, "Synthetic Harbour Airways Cargo", "ZC", "ZHC"),
  synthetic(6, "Synthetic Quartz Express", "ZQ", "ZQX"),
];

function catalog(): AirlineCatalogInfo {
  return {
    sourceName: "合成航司测试数据（不是真实航司目录）",
    sourceUrl: "",
    license: "仅用于测试",
    licenseUrl: "",
    iataProperty: "P229",
    icaoProperty: "P230",
    scopeStatus: "explicit",
    scopeBasis: "Synthetic test data for the browser specs. Not a real airline list, not current flights, route coverage, a complete airline list or a list of actual operating carriers.",
    scopeReviewedAt: reviewed,
    airlineCount: SYNTHETIC_AIRLINES.length,
  };
}

const fold = (text: string) => text.trim().replace(/\s+/g, " ").toLowerCase();

export function createSyntheticAirlineQuery(): AirlineQuery {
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
    if (c.airlinesNotConfigured) throw new AirportQueryError("not_configured");
    if (c.down) throw new AirportQueryError("unavailable");
    if (c.failNext && c.failNext > 0) {
      c.failNext -= 1;
      throw new AirportQueryError("unavailable");
    }
    return c;
  }

  return {
    async getAirline(code, signal) {
      const c = await gate(`GetAirline:${code.value}`, signal);
      void c;
      const airline = SYNTHETIC_AIRLINES.find((a) => (code.type === "iata" ? a.iataCode : a.icaoCode) === code.value);
      if (!airline) throw new AirportQueryError("not_found");
      return { airline, catalog: catalog() };
    },
    async listAirlines(request, signal) {
      const c = await gate(`ListAirlines:${request.query}`, signal);
      const needle = fold(request.query);
      const code = request.query.trim().toUpperCase();
      const cap = Math.min(c.maxResults ?? 100, 100);
      const limit = Math.min(request.limit && request.limit > 0 ? request.limit : 50, cap);
      // Order: IATA designator, airlines without one last: the order of the service.
      const sorted = [...SYNTHETIC_AIRLINES].sort((a, b) => (a.iataCode ?? "\uffff").localeCompare(b.iataCode ?? "\uffff"));
      const matches = sorted.filter((a) => needle === "" || fold(a.name).includes(needle) || (code !== "" && (a.iataCode === code || a.icaoCode === code)));
      return { airlines: matches.slice(0, limit), totalMatches: matches.length, truncated: matches.length > limit, catalog: catalog() };
    },
  };
}
