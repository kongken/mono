import { MAX_QUERY_LENGTH, normalizeQuery } from "./search.ts";
import type { AirlineCode } from "./query.ts";

export { MAX_QUERY_LENGTH, normalizeQuery };

/** How one airline search box entry is answered. */
export type AirlineSearchPlan =
  /** Nothing typed: the sample list. */
  | { kind: "browse" }
  /** Looks like an airline designator: ask `GetAirline`; when the sample does not hold it, search names and designators. */
  | { kind: "code"; code: AirlineCode; text: string }
  /** A name: `ListAirlines`. */
  | { kind: "text"; text: string }
  | { kind: "too-long" };

/**
 * Two letters or digits (at least one letter) are an IATA designator, three letters an ICAO designator. Anything
 * else, including words that merely look like one such as "Air" or "Peach", is a name.
 */
export function classifyAirlineCode(text: string): AirlineCode | null {
  if (/^[A-Za-z0-9]{2}$/.test(text) && /[A-Za-z]/.test(text)) return { type: "iata", value: text.toUpperCase() };
  if (/^[A-Za-z]{3}$/.test(text)) return { type: "icao", value: text.toUpperCase() };
  return null;
}

export function planAirlineSearch(raw: string): AirlineSearchPlan {
  const text = normalizeQuery(raw);
  if (text === "") return { kind: "browse" };
  if (text.length > MAX_QUERY_LENGTH) return { kind: "too-long" };
  const code = classifyAirlineCode(text);
  return code ? { kind: "code", code, text } : { kind: "text", text };
}
