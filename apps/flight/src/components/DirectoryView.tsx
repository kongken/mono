import { useCallback } from "react";
import type { DirectoryFilters, DirectoryInfo } from "@/lib/directory";
import type { DirectoryRoute } from "@/lib/directory-route";
import type { AirportQuery, DirectoryQuery } from "@/lib/query";
import type { Go } from "@/lib/route";
import type { PilotIndex } from "@/lib/usePilotIndex";
import { DirectoryAirportPage } from "./DirectoryAirportPage";
import { DirectorySearchPage } from "./DirectorySearchPage";

/**
 * The global airport directory view, loaded as its own chunk the first time the airport entry answers from the
 * directory (App.tsx). The run-time probe has already answered `READY` by then: whether the directory is open is
 * decided once, in App, so the two airport sources are never mixed and the pilot is never shown first and then
 * replaced. A condition that stops being answerable later (a damaged version, a removed configuration) is still
 * told apart from "no results" by the results themselves (DirectoryResults).
 *
 * The keyword box is the entry's own draft (App.tsx), handed in so that switching the entry between the pilot and
 * the directory never clears what the reader typed. The pilot index (lib/usePilotIndex.ts) is what turns a record
 * into a link to the pilot's own page; it is fetched once in App, never per card.
 */
export default function DirectoryView({
  query,
  info,
  directory,
  pilot,
  pilotQuery,
  text,
  setText,
  go,
  back,
}: {
  query: DirectoryQuery;
  info: DirectoryInfo;
  directory: DirectoryRoute;
  pilot: PilotIndex;
  /** The pilot service, for the one fallback lookup a detail page may make (see usePilotLinkOnDetail). */
  pilotQuery: AirportQuery | null;
  text: string;
  setText: (text: string) => void;
  go: Go;
  back: () => void;
}) {
  const search = useCallback((filters: DirectoryFilters) => go({ directory: { dir: "", filters } }), [go]);
  const open = useCallback((sourceId: string) => go({ directory: { dir: sourceId, filters: directory.filters } }), [go, directory.filters]);

  if (directory.dir) {
    return <DirectoryAirportPage key={directory.dir} query={query} sourceId={directory.dir} pilot={pilot} pilotQuery={pilotQuery} back={back} />;
  }
  return (
    <DirectorySearchPage
      query={query}
      info={info}
      filters={directory.filters}
      text={text}
      setText={setText}
      pilotBySourceId={pilot.bySourceId}
      search={search}
      open={open}
    />
  );
}
