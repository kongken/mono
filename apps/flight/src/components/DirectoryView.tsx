import { useCallback } from "react";
import type { DirectoryFilters, DirectoryInfo } from "@/lib/directory";
import type { DirectoryRoute } from "@/lib/directory-route";
import type { AirportQuery, DirectoryQuery } from "@/lib/query";
import type { Go } from "@/lib/route";
import type { EntryFormState } from "@/lib/useEntryForm";
import type { PilotIndex } from "@/lib/usePilotIndex";
import { DirectoryAirportPage } from "./DirectoryAirportPage";
import { DirectorySearchPage } from "./DirectorySearchPage";

/**
 * The global airport directory view, loaded as its own chunk the first time the airport entry answers from the
 * directory (lib/useDirectoryView.ts). The run-time probe has already answered `READY` by then: whether the directory
 * is open is decided once, in App, so the two airport sources are never mixed and the pilot is never shown first and
 * then replaced. A directory that stops answering later fails a read here, which makes App probe again (`checking`
 * meanwhile) and, when it is really gone, take the entry back to the pilot.
 *
 * The form is the entry's own (lib/useEntryForm.ts), handed in so that switching the entry between the pilot and the
 * directory never clears what the reader typed. The pilot index (lib/usePilotIndex.ts) is what turns a record into a
 * link to the pilot's own page; it is fetched once in App, never per card.
 */
export default function DirectoryView({
  query,
  info,
  checking,
  directory,
  pilot,
  pilotQuery,
  entry,
  go,
  back,
}: {
  query: DirectoryQuery;
  info: DirectoryInfo;
  /** The directory is being probed again because a read failed: wait for the answer instead of showing the failure. */
  checking: boolean;
  directory: DirectoryRoute;
  pilot: PilotIndex;
  /** The pilot service, for the one fallback lookup a detail page may make (see usePilotLinkOnDetail). */
  pilotQuery: AirportQuery | null;
  entry: EntryFormState;
  go: Go;
  back: () => void;
}) {
  const search = useCallback((filters: DirectoryFilters) => go({ directory: { dir: "", filters } }), [go]);
  const openPilot = useCallback((iata: string) => go({ airport: iata }), [go]);
  const open = useCallback((sourceId: string) => go({ directory: { dir: sourceId, filters: directory.filters } }), [go, directory.filters]);

  if (directory.dir) {
    return <DirectoryAirportPage key={directory.dir} query={query} sourceId={directory.dir} checking={checking} pilot={pilot} pilotQuery={pilotQuery} openPilot={openPilot} back={back} />;
  }
  return (
    <DirectorySearchPage
      query={query}
      info={info}
      checking={checking}
      filters={directory.filters}
      entry={entry}
      pilotBySourceId={pilot.bySourceId}
      search={search}
      open={open}
      openPilot={openPilot}
    />
  );
}
