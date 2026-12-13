import { useEffect, useState } from "react";
import type { AirlineQuery } from "./query.ts";
import { openAirlineQuery } from "./source.ts";

export type AirlineQuerySetup = { status: "loading" } | { status: "ready"; query: AirlineQuery } | { status: "not-configured" };

/**
 * Opens the build's airline service once, and only when the airline view is shown, so the airport pages never wait
 * for it. A build without one reports it instead of using anything else.
 */
export function useAirlineQuery(enabled: boolean): AirlineQuerySetup {
  const [setup, setSetup] = useState<AirlineQuerySetup>({ status: "loading" });
  useEffect(() => {
    if (!enabled) return;
    let live = true;
    openAirlineQuery().then(
      (query) => live && setSetup({ status: "ready", query }),
      () => live && setSetup({ status: "not-configured" }),
    );
    return () => {
      live = false;
    };
  }, [enabled]);
  return setup;
}
