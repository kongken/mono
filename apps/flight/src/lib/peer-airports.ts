// A short, hand-maintained table of same-city / same-region airport groups (KON-254, A3 first stage), in the same
// spirit as `official-links.ts`. Groups are written out by a person; nothing is inferred from a distance threshold,
// a city name or a country code. A group lists IATA codes only: names, coordinates and distances always come from
// the catalogue the service actually answers with, so an airport the catalogue does not hold is never guessed.
//
// A group is a reading aid for "which other airport could I look at". It does NOT say that a direct route exists,
// that a ticket can be changed for free, or that ground transport between the airports is running.

import { haversineKm } from "@kongken/map-core/distance";
import type { Airport } from "./airport.ts";

export interface PeerGroup {
  /** Stable key, also used in test ids. */
  id: string;
  /** Shown to the reader. */
  name: string;
  /** IATA codes, in the order the group was written down. Order is not used for ranking. */
  members: readonly string[];
  /** The day (YYYY-MM-DD) a person last checked the grouping. */
  reviewedAt: string;
}

export const PEER_GROUPS: readonly PeerGroup[] = [
  { id: "gba", name: "粤港澳大湾区", members: ["HKG", "SZX", "CAN", "MFM"], reviewedAt: "2026-12-14" },
  { id: "beijing", name: "北京", members: ["PEK", "PKX"], reviewedAt: "2026-12-14" },
  { id: "shanghai", name: "上海", members: ["PVG", "SHA"], reviewedAt: "2026-12-14" },
  { id: "tokyo", name: "东京", members: ["NRT", "HND"], reviewedAt: "2026-12-14" },
  { id: "seoul", name: "首尔", members: ["ICN", "GMP"], reviewedAt: "2026-12-14" },
];

/** The group an airport belongs to (by IATA code), or null. Unlisted airports (SIN, BKK, KUL, ...) have none. */
export function peerGroupFor(iata: string): PeerGroup | null {
  return PEER_GROUPS.find((group) => group.members.includes(iata)) ?? null;
}

/** The other members of the airport's group, in table order; empty when it has no group. */
export function peerCodesFor(iata: string): string[] {
  return peerGroupFor(iata)?.members.filter((code) => code !== iata) ?? [];
}

export interface Peer {
  airport: Airport;
  /** Straight-line distance from the current airport in kilometres, or null when either position is unusable. */
  km: number | null;
}

const usable = ({ latitudeDeg: lat, longitudeDeg: lng }: Pick<Airport, "latitudeDeg" | "longitudeDeg">) =>
  Number.isFinite(lat) && Number.isFinite(lng) && Math.abs(lat) <= 90 && Math.abs(lng) <= 180;

/**
 * The straight-line (great-circle) distance between two catalogue positions, or null when either one is missing,
 * not finite or out of range. A position is never repaired, defaulted or looked up elsewhere.
 */
export function distanceKm(from: Airport, to: Airport): number | null {
  if (!usable(from) || !usable(to)) return null;
  return haversineKm({ lat: from.latitudeDeg, lng: from.longitudeDeg }, { lat: to.latitudeDeg, lng: to.longitudeDeg });
}

/**
 * The airports to show next to `current`: only members of its group that the catalogue returned (`found`), never
 * `current` itself and never a duplicate. Sorted by distance (nearest first), ties by IATA code; airports whose
 * distance is unknown go last, also by IATA code, so the order is the same on every load.
 */
export function rankPeers(current: Airport, found: readonly Airport[]): Peer[] {
  const wanted = new Set(peerCodesFor(current.iataCode));
  const seen = new Set<string>();
  const peers: Peer[] = [];
  for (const airport of found) {
    if (!wanted.has(airport.iataCode) || seen.has(airport.iataCode)) continue;
    seen.add(airport.iataCode);
    peers.push({ airport, km: distanceKm(current, airport) });
  }
  return peers.sort((a, b) => {
    if (a.km !== null && b.km !== null && a.km !== b.km) return a.km - b.km;
    if ((a.km === null) !== (b.km === null)) return a.km === null ? 1 : -1;
    return a.airport.iataCode.localeCompare(b.airport.iataCode);
  });
}

/** `27 km` for 10 km and up (whole kilometres), `4.8 km` below. */
export function formatKm(km: number): string {
  return Math.round(km * 10) / 10 < 10 ? `${km.toFixed(1)} km` : `${Math.round(km)} km`;
}
