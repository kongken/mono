import { useCallback, useEffect, useState } from "react";

// The app is one static page, so the state lives in the query string (no server rewrite rules are needed):
//   /                 browse the pilot airports
//   /?q=hong          name or city search (a code typed in the box is also kept here)
//   /?airport=HKG     one airport's detail; `airport` is an IATA or ICAO code
export interface Route {
  q: string;
  airport: string;
}

export function parseRoute(search: string): Route {
  const params = new URLSearchParams(search);
  return { q: params.get("q") ?? "", airport: params.get("airport") ?? "" };
}

export function routeUrl(route: Partial<Route>): string {
  const params = new URLSearchParams();
  if (route.airport) params.set("airport", route.airport);
  else if (route.q) params.set("q", route.q);
  const query = params.toString();
  return `${window.location.pathname}${query ? `?${query}` : ""}`;
}

// True once this page itself pushed an entry, so "back" can use the browser history instead of a new entry.
let pushedByApp = false;
export const cameFromApp = () => pushedByApp;

export function useRoute() {
  const [route, setRoute] = useState<Route>(() => parseRoute(window.location.search));
  useEffect(() => {
    const onPop = () => setRoute(parseRoute(window.location.search));
    window.addEventListener("popstate", onPop);
    return () => window.removeEventListener("popstate", onPop);
  }, []);
  const go = useCallback((next: Partial<Route>, mode: "push" | "replace" = "push") => {
    const url = routeUrl(next);
    if (mode === "replace") window.history.replaceState(null, "", url);
    else {
      window.history.pushState(null, "", url);
      pushedByApp = true;
    }
    setRoute(parseRoute(window.location.search));
  }, []);
  return { route, go };
}
