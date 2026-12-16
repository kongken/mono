import { useCallback, useEffect, useRef, useState } from "react";
import { PROBE_TIMEOUT_MS, type DirectoryAvailability } from "./directory.ts";
import type { DirectoryQuery } from "./query.ts";
import { openDirectoryQuery } from "./source.ts";

export type DirectorySetup =
  /** The first probe has not answered yet. The rest of the page does not wait for it. */
  | { status: "loading" }
  /** The BFF answered; `availability` says whether the directory is ready, not configured, unavailable or not offered. */
  | { status: "ready"; query: DirectoryQuery; availability: DirectoryAvailability; recheck: () => void; busy: boolean }
  /** The BFF could not be asked (network failure, timeout, a reply that is not the contract). Nothing is learned from it. */
  | { status: "failed"; recheck: () => void; busy: boolean };

/** True when the directory is complete enough to be offered: the entry is shown for a ready or a temporarily unavailable directory. */
export function offersEntry(setup: DirectorySetup): boolean {
  return setup.status === "ready" && (setup.availability.kind === "ready" || setup.availability.kind === "unavailable");
}

/**
 * Finds out at run time whether the global airport directory is open: one anonymous `GetDirectoryInfo` per page
 * load (and one per explicit re-check, never two at once), bounded by PROBE_TIMEOUT_MS. There is no build switch,
 * so turning the directory on or off in the backend needs only a page refresh or "retry", never a rebuild.
 *
 * Whatever happens here, the airport and airline pages never wait for it and never depend on it: the probe runs in
 * an effect, its failure changes nothing but the directory entry, and its result is shared with the directory view
 * so that opening the directory does not ask again.
 */
export function useDirectory(): DirectorySetup {
  const [setup, setSetup] = useState<DirectorySetup>({ status: "loading" });
  const [attempt, setAttempt] = useState(0);
  const [busy, setBusy] = useState(false);
  const inFlight = useRef(false);
  const recheck = useCallback(() => {
    if (inFlight.current) return;
    setAttempt((n) => n + 1);
  }, []);
  useEffect(() => {
    const controller = new AbortController();
    inFlight.current = true;
    setBusy(true);
    // The query's own timeout covers the BFF client; this one covers every source (and a hung import).
    const timer = setTimeout(() => controller.abort(), PROBE_TIMEOUT_MS);
    const done = (next: DirectorySetup) => {
      clearTimeout(timer);
      if (controller.signal.reason === "superseded") return;
      inFlight.current = false;
      setBusy(false);
      setSetup(next);
    };
    openDirectoryQuery()
      .then((query) => query.getInfo(controller.signal).then((availability) => ({ query, availability })))
      .then(
        ({ query, availability }) => done({ status: "ready", query, availability, recheck, busy: false }),
        () => done({ status: "failed", recheck, busy: false }),
      );
    return () => {
      clearTimeout(timer);
      inFlight.current = false;
      controller.abort("superseded");
    };
  }, [attempt, recheck]);
  return setup.status === "loading" ? setup : { ...setup, busy };
}
