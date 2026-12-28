import { useMemo } from "react";
import type { DirectoryAvailability } from "./directory.ts";
import { watchReads } from "./directory-watch.ts";
import type { DirectoryQuery } from "./query.ts";
import { openDirectoryQuery } from "./source.ts";
import { useBounded } from "./useBounded.ts";

export type DirectorySetup =
  /** The first probe has not answered yet. The airport entry waits for it (bounded); nothing else does. */
  | { status: "loading" }
  | DirectoryAnswered;

/** What the probe learned once it has answered: one of the two outcomes the page acts on. */
export type DirectoryAnswered =
  /** The BFF answered; `availability` says whether the directory is ready, not configured, unavailable or not offered. */
  | { status: "ready"; query: DirectoryQuery; availability: DirectoryAvailability; recheck: () => void; busy: boolean }
  /**
   * The directory could not be asked or shown: a network failure or a reply that is not the contract (`error`), no
   * reply within PROBE_TIMEOUT_MS (`timeout`), or a directory view whose own script did not load (`view`, see
   * useDirectoryView). They are told apart because the page words them differently.
   */
  | { status: "failed"; reason: "timeout" | "error" | "view"; recheck: () => void; busy: boolean };

async function probe(signal: AbortSignal) {
  const query = await openDirectoryQuery();
  return { query, availability: await query.getInfo(signal) };
}

/**
 * Finds out at run time whether the global airport directory is open: one anonymous `GetDirectoryInfo` per page load,
 * one per explicit re-check, and one when a directory read fails (never two at once), each bounded by
 * PROBE_TIMEOUT_MS. There is no build switch, so turning the directory on or off in the backend needs only a page
 * refresh or "重新检查", never a rebuild.
 *
 * Asking again never unmounts anything: the page on screen stays as it is (the pilot list keeps its results, the
 * reader's draft stays) until the new answer arrives. A directory that stops answering after it was READY therefore
 * takes the entry back to the pilot, and one failed read of a directory that is still open does not.
 */
export function useDirectory(): DirectorySetup {
  const { state, busy, again } = useBounded(true, probe);
  const opened = state.status === "done" ? state.value.query : null;
  const query = useMemo(() => (opened ? watchReads(opened, again) : null), [opened, again]);
  if (state.status === "loading") return state;
  if (state.status === "failed" || !query) return { status: "failed", reason: state.status === "failed" ? state.reason : "error", recheck: again, busy };
  return { status: "ready", query, availability: state.value.availability, recheck: again, busy };
}
