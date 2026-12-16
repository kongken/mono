import { useCallback } from "react";
import { EMPTY_FILTERS, type DirectoryFilters } from "@/lib/directory";
import type { Route } from "@/lib/route";
import type { DirectorySetup } from "@/lib/useDirectory";
import { DirectoryAirportPage } from "./DirectoryAirportPage";
import { DirectorySearchPage } from "./DirectorySearchPage";
import { Loading, NoMatch, SecondaryButton, Unavailable } from "./parts";

type Go = (next: Partial<Route>, mode?: "push" | "replace") => void;

/**
 * The global airport directory view, loaded as its own chunk when the directory address is opened (App.tsx). It
 * reads the run-time probe's answer (useDirectory) and never asks again by itself.
 *
 * The directory is a separate service state: not configured (or not offered by an older BFF), unavailable and
 * "could not ask" are told apart, none of them changes anything on the airport and airline pages, and none is shown
 * as "no results". Each can be re-checked in place, so a backend switch needs a refresh or a click, not a rebuild.
 */
export default function DirectoryView({ setup, route, go, back }: { setup: DirectorySetup; route: Route; go: Go; back: () => void }) {
  const directory = route.directory ?? { dir: "", filters: EMPTY_FILTERS };
  const search = useCallback((filters: DirectoryFilters) => go({ view: "directory", directory: { dir: "", filters } }), [go]);
  const open = useCallback((sourceId: string) => go({ view: "directory", directory: { dir: sourceId, filters: directory.filters } }), [go, directory.filters]);

  if (setup.status === "loading" || (setup.status === "failed" && setup.busy)) return <Loading label="正在检查全部机场目录…" />;
  if (setup.status === "failed") return <Unavailable onRetry={setup.recheck} subject="全部机场目录" missing="机场" />;
  const { availability } = setup;
  if (availability.kind === "not_configured" || availability.kind === "not_offered") {
    return (
      <div data-testid="directory-not-configured">
        <NoMatch
          title="全部机场目录暂未开放"
          note={availability.kind === "not_offered" ? "这个服务版本还没有提供全球机场目录。试点机场和航司查询不受影响。" : "服务没有配置全球机场目录。试点机场和航司查询不受影响。"}
        >
          <div className="mt-3 flex flex-wrap gap-2">
            <SecondaryButton onClick={() => go({})}>回到试点机场</SecondaryButton>
            <SecondaryButton onClick={setup.recheck} disabled={setup.busy}>
              重新检查
            </SecondaryButton>
          </div>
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
