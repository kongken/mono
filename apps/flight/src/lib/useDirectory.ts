import { useCallback, useEffect, useState } from "react";
import type { DirectoryAvailability } from "./directory.ts";
import type { DirectoryQuery } from "./query.ts";
import { directoryEnabled, openDirectoryQuery } from "./source.ts";

export type DirectorySetup =
  /** This build does not offer the directory at all (the default). Nothing is requested. */
  | { status: "off" }
  | { status: "loading" }
  /** The service answered; `availability` says whether the directory is ready, not configured or unavailable. */
  | { status: "ready"; query: DirectoryQuery; availability: DirectoryAvailability; recheck: () => void }
  /** The directory service could not be asked right now (network, outage). The rest of the page does not depend on it. */
  | { status: "failed"; recheck: () => void };

/**
 * Asks the directory service once, in a build that has the directory switched on, and says whether to offer it.
 * Only a ready directory gets a tab; the other states are told to a reader who opens the directory address.
 * Whatever happens here, the airport and airline pages never wait for it.
 */
export function useDirectory(): DirectorySetup {
  const [attempt, setAttempt] = useState(0);
  const [setup, setSetup] = useState<DirectorySetup>(directoryEnabled ? { status: "loading" } : { status: "off" });
  const recheck = useCallback(() => setAttempt((n) => n + 1), []);
  useEffect(() => {
    if (!directoryEnabled) return;
    const controller = new AbortController();
    openDirectoryQuery()
      .then((query) => query.getInfo(controller.signal).then((availability) => ({ query, availability })))
      .then(
        ({ query, availability }) => !controller.signal.aborted && setSetup({ status: "ready", query, availability, recheck }),
        () => !controller.signal.aborted && setSetup({ status: "failed", recheck }),
      );
    return () => controller.abort();
  }, [attempt, recheck]);
  return setup;
}
