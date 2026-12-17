import { useEffect, useState } from "react";
import type { AirportQuery } from "./query.ts";
import { openAirportQuery } from "./source.ts";

export type QuerySetup = { status: "loading" } | { status: "ready"; query: AirportQuery } | { status: "not-configured" };

/** Opens the build's airport service once. A build without one reports it instead of using anything else. */
export function useAirportQuery(): QuerySetup {
  const [setup, setSetup] = useState<QuerySetup>({ status: "loading" });
  useEffect(() => {
    let live = true;
    openAirportQuery().then(
      (query) => live && setSetup({ status: "ready", query }),
      () => live && setSetup({ status: "not-configured" }),
    );
    return () => {
      live = false;
    };
  }, []);
  return setup;
}
