import { Airplane, Flask } from "@phosphor-icons/react";
import { lazy, Suspense, useCallback } from "react";
import { AirlinePage } from "@/components/AirlinePage";
import { AirlineSearchPage } from "@/components/AirlineSearchPage";
import { AirlinesNotConfigured } from "@/components/AirlineParts";
import { Disc, Loading, ValueStrip } from "@/components/parts";
import { AirportPage } from "@/components/AirportPage";
import { SearchPage } from "@/components/SearchPage";
import { searchEntryBefore, useRoute } from "@/lib/route";
import { usesSyntheticData } from "@/lib/source";
import { useAirportQuery } from "@/lib/useAirportQuery";
import { useAirlineQuery } from "@/lib/useAirlineQuery";
import { useDirectory } from "@/lib/useDirectory";
import type { View } from "@/lib/route";

// The global airport directory is opt-in at build time (VITE_FLIGHT_DIRECTORY): without it this constant is false,
// the view is never imported, and the bundle holds none of its components or its client.
const DirectoryView = __FLIGHT_DIRECTORY__ ? lazy(() => import("@/components/DirectoryView")) : null;

export default function App() {
  const setup = useAirportQuery();
  const rawRoute = useRoute();
  const directory = useDirectory();
  // A build without the directory reads a directory address as the airport home, as it always has.
  const route = rawRoute.route.view === "directory" && !DirectoryView ? { view: "airports" as const, q: "", airport: "", airline: "" } : rawRoute.route;
  const { go } = rawRoute;
  const airlineSetup = useAirlineQuery(route.view === "airlines");
  const openAirport = useCallback((iata: string, replace: boolean) => go({ airport: iata }, replace ? "replace" : "push"), [go]);
  const openPeer = useCallback((iata: string) => go({ airport: iata }), [go]);
  const search = useCallback((q: string) => go({ q }), [go]);
  const canonical = useCallback((iata: string) => go({ airport: iata }, "replace"), [go]);
  const openAirline = useCallback((code: string, replace: boolean) => go({ airline: code }, replace ? "replace" : "push"), [go]);
  const searchAirlines = useCallback((q: string) => go({ view: "airlines", q }), [go]);
  const canonicalAirline = useCallback((code: string) => go({ airline: code }, "replace"), [go]);
  const back = useCallback(() => {
    // Back to the search the reader came from when this very history entry was pushed from one; otherwise (opened
    // directly, or reached some other way) open the app's own browse page rather than trust the browser history.
    if (searchEntryBefore()) window.history.back();
    else go({ view: route.view });
  }, [go, route.view]);

  return (
    <div className="min-h-dvh bg-pm-canvas text-pm-ink">
      <header className="mx-auto max-w-(--pm-content-width) px-(--pm-margin) pt-8">
        <div className="flex items-start justify-between gap-3">
          <div className="min-w-0">
            <a
              href={window.location.pathname}
              onClick={(e) => {
                e.preventDefault();
                go({});
              }}
              className="block rounded-chip text-display font-semibold text-pm-slate no-underline"
            >
              机场查询
            </a>
            <p className="mt-1 text-meta text-pm-secondary">只读目录 · 无需登录</p>
          </div>
          <Disc className="mt-1">
            <Airplane className="size-5" weight="fill" aria-hidden />
          </Disc>
        </div>
        <div className="mt-4">
          <ValueStrip />
        </div>
        <nav aria-label="查询类型" className="mt-4 flex gap-1 rounded-segment border border-pm-hairline bg-pm-surface p-1">
          <NavTab view="airports" current={route.view} label="机场" go={go} />
          <NavTab view="airlines" current={route.view} label="航司" go={go} />
          {DirectoryView && directory.status === "ready" && directory.availability.kind === "ready" ? <NavTab view="directory" current={route.view} label="全部机场" go={go} /> : null}
        </nav>
        {usesSyntheticData ? (
          <div
            role="note"
            data-testid="test-mode-banner"
            className="mt-4 flex items-start gap-2 rounded-tile border border-pm-caution-border bg-pm-caution-surface px-4 py-3 text-meta text-pm-caution-ink"
          >
            <Flask className="mt-0.5 size-4 shrink-0" aria-hidden />
            <span>测试模式：下面的机场和航司是合成数据，尚未接入真实服务，不是已核对的资料。</span>
          </div>
        ) : null}
      </header>
      <main className="mx-auto max-w-(--pm-content-width) px-(--pm-margin) pt-6 pb-12">
        {route.view === "directory" && DirectoryView ? (
          <Suspense fallback={<Loading label="正在准备全部机场目录…" />}>
            <DirectoryView setup={directory} route={route} go={go} back={back} />
          </Suspense>
        ) : route.view === "airlines" ? (
          airlineSetup.status === "loading" ? (
            <Loading label="正在准备航司查询…" />
          ) : airlineSetup.status === "not-configured" ? (
            <AirlinesNotConfigured />
          ) : route.airline ? (
            <AirlinePage key={route.airline} query={airlineSetup.query} code={route.airline} back={back} canonical={canonicalAirline} />
          ) : (
            <AirlineSearchPage query={airlineSetup.query} q={route.q} search={searchAirlines} open={openAirline} />
          )
        ) : setup.status === "loading" ? null : setup.status === "not-configured" ? (
          <div role="alert" data-testid="not-configured" className="pm-paper border-pm-danger-border bg-pm-danger-surface">
            <div className="text-card-title font-semibold text-pm-danger">这个版本没有配置机场服务</div>
            <p className="mt-2 text-body text-pm-secondary">页面不会用其他数据代替。请使用接入了真实机场服务的构建。</p>
          </div>
        ) : route.airport ? (
          <AirportPage key={route.airport} query={setup.query} code={route.airport} back={back} canonical={canonical} open={openPeer} />
        ) : (
          <SearchPage query={setup.query} q={route.q} search={search} open={openAirport} />
        )}
      </main>
    </div>
  );
}

function NavTab({ view, current, label, go }: { view: View; current: View; label: string; go: ReturnType<typeof useRoute>["go"] }) {
  const active = view === current;
  const href = view === "airlines" ? `${window.location.pathname}?view=airlines` : view === "directory" ? `${window.location.pathname}?view=directory` : window.location.pathname;
  return (
    <a
      href={href}
      aria-current={active ? "page" : undefined}
      data-testid={`nav-${view}`}
      onClick={(event) => {
        if (event.defaultPrevented || event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
        event.preventDefault();
        // The tab you are on opens its own browse page; the other tab opens the other list.
        go({ view });
      }}
      className={`flex min-h-11 flex-1 items-center justify-center rounded-segment-item px-4 text-tab font-medium no-underline ${active ? "bg-pm-tonal-deep text-pm-slate-deep" : "text-pm-secondary hover:bg-pm-tonal hover:text-pm-slate-deep"}`}
    >
      {label}
    </a>
  );
}
