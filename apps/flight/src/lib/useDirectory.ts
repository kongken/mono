import { useCallback, useEffect, useRef, useState } from "react";
import { PROBE_TIMEOUT_MS, type DirectoryAvailability } from "./directory.ts";
import type { DirectoryQuery } from "./query.ts";
import { openDirectoryQuery } from "./source.ts";

export type DirectorySetup =
  /** The first probe has not answered yet. The airport entry waits for it (bounded); nothing else does. */
  | { status: "loading" }
  | DirectoryAnswered;

/** What the probe learned once it has answered: one of the two outcomes the page acts on. */
export type DirectoryAnswered =
  /** The BFF answered; `availability` says whether the directory is ready, not configured, unavailable or not offered. */
  | { status: "ready"; query: DirectoryQuery; availability: DirectoryAvailability; recheck: () => void; busy: boolean }
  /**
   * The BFF could not be asked: a network failure, a reply that is not the contract, or no reply within
   * PROBE_TIMEOUT_MS. `reason` tells a timeout apart from a failure, because the page words them differently.
   */
  | { status: "failed"; reason: "timeout" | "error"; recheck: () => void; busy: boolean };

/** True when the global directory is open and can answer: the only state in which it replaces the pilot on the entry. */
export function directoryOpen(setup: DirectorySetup): boolean {
  return setup.status === "ready" && setup.availability.kind === "ready";
}

/**
 * Finds out at run time whether the global airport directory is open: one anonymous `GetDirectoryInfo` per page
 * load (and one per explicit re-check, never two at once), bounded by PROBE_TIMEOUT_MS. There is no build switch,
 * so turning the directory on or off in the backend needs only a page refresh or "重新检查", never a rebuild.
 *
 * The probe runs in an effect and never unmounts anything: a re-check leaves the page that is on screen exactly as
 * it is (the pilot list keeps its results and the reader's draft) until the new answer arrives, and the answer is
 * shared with the directory view so that opening it does not ask again.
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
    // The query's own timeout covers the BFF client; this one covers every source (and a hung import), and it is
    // what tells the page that the probe timed out rather than failed.
    let timedOut = false;
    const timer = setTimeout(() => {
      timedOut = true;
      controller.abort();
    }, PROBE_TIMEOUT_MS);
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
        () => done({ status: "failed", reason: timedOut ? "timeout" : "error", recheck, busy: false }),
      );
    return () => {
      clearTimeout(timer);
      inFlight.current = false;
      controller.abort("superseded");
    };
  }, [attempt, recheck]);
  return setup.status === "loading" ? setup : { ...setup, busy };
}
