/**
 * Search over the offline catalogue of cities and airports: pure string matching, no network and no map.
 * Names in Chinese, English and common aliases, IATA and ICAO codes. Nothing outside the catalogue is found,
 * and the module never guesses: a query that matches nothing returns nothing.
 */
import type { Place } from "./places.ts";

/** Most results shown at once; `total` still reports how many matched. */
export const MAX_RESULTS = 8;

const CJK = /[\u3040-\u30ff\u3400-\u9fff\uf900-\ufaff\uac00-\ud7af]/;
const MARKS = /\p{M}/gu;
const APOSTROPHES = /['’‘`´ʼ]/g;
const SEPARATORS = /[\s\-_.,/·・()（）:：]+/g;

/** Lower case, accents and apostrophes removed, separators collapsed to one space: "Xi'an" and "XIAN" meet. */
export function normalize(text: string): string {
  return text.normalize("NFKD").replace(MARKS, "").toLowerCase().replace(APOSTROPHES, "").replace(SEPARATORS, " ").trim();
}

type Key = { spaced: string; compact: string; weight: number; whole: boolean };
type Entry = { place: Place; order: number; keys: Key[]; hay: string; iata: string; icao: string };
export type PlaceIndex = readonly Entry[];

const key = (text: string, weight = 1, whole = false): Key => {
  const spaced = normalize(text);
  return { spaced, compact: spaced.replace(/ /g, ""), weight, whole };
};

/** Prepare the places for searching. The order they are given in is the order of equal matches. */
export function buildIndex(places: readonly Place[]): PlaceIndex {
  return places.map((place, order) => {
    const keys = [key(place.name), key(place.nameEn), ...place.aliases.map((alias) => key(alias))];
    // The city an airport serves finds the airport too, but weaker than the city itself and only as a whole name or its start.
    if (place.cityZh) keys.push(key(place.cityZh, 0.6, true));
    if (place.cityEn) keys.push(key(place.cityEn, 0.6, true));
    const kept = keys.filter((entry) => entry.compact !== "");
    return {
      place,
      order,
      keys: kept,
      hay: kept.map((entry) => entry.spaced).join(" "),
      iata: (place.iata ?? "").toLowerCase(),
      icao: (place.icao ?? "").toLowerCase(),
    };
  });
}

type Query = { spaced: string; compact: string; tokens: string[]; cjk: boolean };

function query(spaced: string): Query {
  return { spaced, compact: spaced.replace(/ /g, ""), tokens: spaced.split(" "), cjk: CJK.test(spaced) };
}

/** What was typed, plus for "上海机场" the reading "上海 机场" (the airports of 上海: both words, which only airport names contain). */
function parse(raw: string): Query[] {
  const typed = query(normalize(raw));
  // A lone Latin letter matches half the catalogue; one CJK character is a real name part (京, 沪).
  if (typed.compact === "" || (!typed.cjk && typed.compact.length < 2)) return [];
  const generic = typed.cjk ? /^(.+?)(?:国际机场|机场)$/.exec(typed.compact) : null;
  return generic?.[1] ? [typed, query(`${generic[1]} 机场`)] : [typed];
}

const minSubstring = (query: Query) => (query.cjk ? 2 : 3);

function scoreKey(entry: Key, query: Query): number {
  let score = 0;
  if (entry.compact === query.compact) score = 1000;
  else if (entry.compact.startsWith(query.compact)) score = Math.max(600, 800 - (entry.compact.length - query.compact.length));
  else if (` ${entry.spaced}`.includes(` ${query.spaced}`)) score = 550;
  else if (!entry.whole && query.compact.length >= minSubstring(query) && entry.compact.includes(query.compact)) score = 300;
  return score * entry.weight;
}

function scoreEntry(entry: Entry, queries: Query[]): number {
  return Math.max(...queries.map((query) => scoreAgainst(entry, query)));
}

function scoreAgainst(entry: Entry, query: Query): number {
  let best = 0;
  if (query.compact.length === 3 && query.compact === entry.iata) best = 1100;
  else if (query.compact.length === 4 && query.compact === entry.icao) best = 900;
  for (const k of entry.keys) best = Math.max(best, scoreKey(k, query));
  if (best === 0 && query.tokens.length > 1) {
    // "shanghai airport": every word is somewhere in the place's names.
    const padded = ` ${entry.hay}`;
    const every = query.tokens.every((token) => padded.includes(` ${token}`) || (token.length >= minSubstring(query) && entry.hay.includes(token)));
    if (every) best = 450;
  }
  return best;
}

export type SearchResult = { items: Place[]; total: number };

/** The best matches for what was typed: strongest first, a city before an airport of an equal match. */
export function searchPlaces(index: PlaceIndex, raw: string, limit = MAX_RESULTS): SearchResult {
  const queries = parse(raw);
  if (queries.length === 0) return { items: [], total: 0 };
  const hits: { entry: Entry; score: number }[] = [];
  for (const entry of index) {
    const score = scoreEntry(entry, queries);
    if (score > 0) hits.push({ entry, score });
  }
  hits.sort((a, b) => b.score - a.score || Number(b.entry.place.kind === "city") - Number(a.entry.place.kind === "city") || a.entry.order - b.entry.order);
  return { items: hits.slice(0, limit).map((hit) => hit.entry.place), total: hits.length };
}
