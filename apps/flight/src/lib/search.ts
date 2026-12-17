import type { AirportCode } from "./query.ts";

export const MAX_QUERY_LENGTH = 100;

/** How one search box entry is answered. */
export type SearchPlan =
  /** Nothing typed: the pilot airports. */
  | { kind: "browse" }
  /** Looks like an airport code: ask `GetAirport`; when the catalogue does not hold it, search names and cities. */
  | { kind: "code"; code: AirportCode; text: string }
  /** A name or city: `ListAirports`. */
  | { kind: "text"; text: string }
  | { kind: "too-long" };

/** Trims and folds runs of white space, the same way the service reads a query. */
export function normalizeQuery(raw: string): string {
  return raw.trim().replace(/\s+/g, " ");
}

/** Three letters are an IATA code; three or four letters or digits otherwise are tried as an ICAO code. */
export function classifyCode(text: string): AirportCode | null {
  if (/^[A-Za-z]{3}$/.test(text)) return { type: "iata", value: text.toUpperCase() };
  if (/^[A-Za-z0-9]{3,4}$/.test(text)) return { type: "icao", value: text.toUpperCase() };
  return null;
}

export function planSearch(raw: string): SearchPlan {
  const text = normalizeQuery(raw);
  if (text === "") return { kind: "browse" };
  if (text.length > MAX_QUERY_LENGTH) return { kind: "too-long" };
  const code = classifyCode(text);
  return code ? { kind: "code", code, text } : { kind: "text", text };
}
