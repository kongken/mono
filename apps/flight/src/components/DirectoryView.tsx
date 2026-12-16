import { useCallback } from "react";
import { EMPTY_FILTERS, type DirectoryFilters } from "@/lib/directory";
import type { Route } from "@/lib/route";
import type { DirectorySetup } from "@/lib/useDirectory";
import { DirectoryAirportPage } from "./DirectoryAirportPage";
import { DirectorySearchPage } from "./DirectorySearchPage";
import { Loading, NoMatch, SecondaryButton, Unavailable } from "./parts";

type Go = (next: Partial<Route>, mode?: "push" | "replace") => void;

/**
 * The global airport directory view. This module is loaded only by a build that has the directory switched on
 * (App.tsx imports it behind VITE_FLIGHT_DIRECTORY), so a build without it carries none of this code.
 *
 * The directory is a separate service state: not configured and unavailable are told apart, neither changes
 * anything on the airport and airline pages, and neither is shown as "no results".
 */
export default function DirectoryView({ setup, route, go, back }: { setup: DirectorySetup; route: Route; go: Go; back: () => void }) {
  const directory = route.directory ?? { dir: "", filters: EMPTY_FILTERS };
  const search = useCallback((filters: DirectoryFilters) => go({ view: "directory", directory: { dir: "", filters } }), [go]);
  const open = useCallback((sourceId: string) => go({ view: "directory", directory: { dir: sourceId, filters: directory.filters } }), [go, directory.filters]);

  if (setup.status === "loading" || setup.status === "off") return <Loading label="正在准备全部机场目录…" />;
  if (setup.status === "failed") return <Unavailable onRetry={setup.recheck} subject="全部机场目录" missing="机场" />;
  const { availability } = setup;
  if (availability.kind === "not_configured") {
    return (
      <div data-testid="directory-not-configured">
        <NoMatch title="全部机场目录暂未开放" note="服务没有配置全球机场目录。试点机场和航司查询不受影响。">
          <SecondaryButton className="mt-3" onClick={() => go({})}>
            回到试点机场
          </SecondaryButton>
        </NoMatch>
      </div>
    );
  }
  if (availability.kind === "unavailable") {
    return (
      <div data-testid="directory-unavailable">
        <Unavailable onRetry={setup.recheck} subject="全部机场目录" missing="机场" />
      </div>
    );
  }
  if (directory.dir) return <DirectoryAirportPage key={directory.dir} query={setup.query} sourceId={directory.dir} back={back} />;
  return <DirectorySearchPage query={setup.query} info={availability.info} filters={directory.filters} search={search} open={open} />;
}
