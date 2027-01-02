import { useCallback, useEffect, useState } from "react";
import { directoryParams, parseDirectoryRoute, type DirectoryRoute } from "./directory-route.ts";

// The app is one static page, so the state lives in the query string (no server rewrite rules are needed):
//   /                          the airport entry: the global directory when the BFF has it open, the 20-station pilot otherwise
//   /?q=hong                   the one search box of that entry (a name, a city, or a code), whichever source answers
//   /?scope=all&country=JP     the directory's own conditions; they all apply together
//   /?dir=4170                 one directory record, by source id
//   /?airport=HKG              one pilot airport's detail; `airport` is an IATA or ICAO code
//   /?view=airlines            browse the airline lookup sample
//   /?view=airlines&q=cathay   airline name search (a designator typed in the box is also kept here)
//   /?airline=CX               one airline's detail; `airline` is an IATA or ICAO designator
//   /?view=directory           the address older links use for the directory: read, never written (see directory-route.ts)
// `airport` and `airline` are detail pages and win over everything else; `view` only chooses which list a `q` belongs to.
export type View = "airports" | "airlines";

export interface Route {
  view: View;
  q: string;
  airport: string;
  airline: string;
  /** Present only when the address names a directory condition or a directory record (see directory-route.ts). */
  directory?: DirectoryRoute;
}

/** What a page calls to move to another address: a push (Back returns) or a replace (the same history entry). */
export type Go = (next: Partial<Route>, mode?: "push" | "replace") => void;

export function parseRoute(search: string): Route {
  const directory = parseDirectoryRoute(search);
  const params = new URLSearchParams(search);
  const airport = params.get("airport") ?? "";
  // A directory address is one of the airport entry's addresses: it is not a third tab.
  if (directory) return { view: "airports", q: directory.filters.q, airport, airline: "", directory };
  const airline = airport ? "" : (params.get("airline") ?? "");
  const view: View = airline || (!airport && params.get("view") === "airlines") ? "airlines" : "airports";
  return { view, q: params.get("q") ?? "", airport, airline };
}

export function routeUrl(route: Partial<Route>): string {
  let params = new URLSearchParams();
  if (route.airport) params.set("airport", route.airport);
  else if (route.airline) params.set("airline", route.airline);
  else if (route.view === "airlines") {
    params.set("view", "airlines");
    if (route.q) params.set("q", route.q);
  } else if (route.directory) params = directoryParams(route.directory);
  else if (route.q) params.set("q", route.q);
  const query = params.toString();
  return `${window.location.pathname}${query ? `?${query}` : ""}`;
}

/** True when the route is a detail page (an airport or an airline), not a list. */
export function isDetail(route: Route): boolean {
  return route.airport !== "" || route.airline !== "" || (route.directory?.dir ?? "") !== "";
}

// What each history entry remembers about how it was reached. The browser keeps `history.state` with the entry
// itself (it survives Back, Forward and reload, and a replaced entry keeps it), so "where did this page come from"
// is answered per entry and never by a flag that lives longer than one entry.
interface EntryState {
  /** The address of the app page this entry was pushed from, which is the entry right before it in the history. */
  from: string;
}

const currentUrl = () => `${window.location.pathname}${window.location.search}`;

/**
 * Where "back to search" can safely go with the browser's Back: only when this very entry was pushed by the app
 * from a search or browse page, so the entry right before it is that page and Back stays inside the app. An entry
 * that was opened directly, reloaded from outside, or reached from a detail page has no such page, and the answer is
 * null: the caller then opens the app's own browse page instead of leaving through history.
 */
export function searchEntryBefore(): string | null {
  const state = window.history.state as Partial<EntryState> | null;
  if (typeof state?.from !== "string") return null;
  return isDetail(parseRoute(new URL(state.from, window.location.origin).search)) ? null : state.from;
}

export function useRoute() {
  const [route, setRoute] = useState<Route>(() => parseRoute(window.location.search));
  useEffect(() => {
    const onPop = () => setRoute(parseRoute(window.location.search));
    window.addEventListener("popstate", onPop);
    return () => window.removeEventListener("popstate", onPop);
  }, []);
  const go = useCallback<Go>((next, mode = "push") => {
    const url = routeUrl(next);
    const left = parseRoute(window.location.search);
    // A replacement is still the same history entry (an IATA address replacing the ICAO one the reader typed), so
    // it keeps what the entry knew about where it came from; a push starts a new entry that remembers the page it left.
    if (mode === "replace") window.history.replaceState(window.history.state, "", url);
    else window.history.pushState({ from: currentUrl() } satisfies EntryState, "", url);
    const opened = parseRoute(window.location.search);
    // Another page starts at its top. A new search on the same page stays where the reader is, next to its results.
    if (mode === "push" && (isDetail(opened) || isDetail(left) || opened.view !== left.view)) window.scrollTo(0, 0);
    setRoute(opened);
  }, []);
  return { route, go };
}
