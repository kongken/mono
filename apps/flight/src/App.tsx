import { Airplane, Flask } from "@phosphor-icons/react";
import { lazy, Suspense, useCallback, useState } from "react";
import { AirlinePage } from "@/components/AirlinePage";
import { AirlineSearchPage } from "@/components/AirlineSearchPage";
import { AirlinesNotConfigured } from "@/components/AirlineParts";
import { Disc, Loading, ValueStrip } from "@/components/parts";
import { AirportPage } from "@/components/AirportPage";
import { DirectoryRecordClosed, PilotScopeNotice } from "@/components/PilotScope";
import { SearchPage } from "@/components/SearchPage";
import { EMPTY_FILTERS, type DirectoryFilters, type DirectoryInfo } from "@/lib/directory";
import type { DirectoryQuery } from "@/lib/query";
import { searchEntryBefore, useRoute } from "@/lib/route";
import { usesSyntheticData } from "@/lib/source";
import { useAirportQuery } from "@/lib/useAirportQuery";
import { useAirlineQuery } from "@/lib/useAirlineQuery";
import { useDirectory, type DirectorySetup } from "@/lib/useDirectory";
import { usePilotIndex } from "@/lib/usePilotIndex";
import type { View } from "@/lib/route";

// The global airport directory is its own chunk, fetched only when the airport entry actually answers from it.
// Whether it does is decided at run time by the BFF (useDirectory): the page ships no data and has no build switch
// for it, and there is no second airport tab either — one entry, two possible sources, never both at once.
const DirectoryView = lazy(() => import("@/components/DirectoryView"));

export default function App() {
  const setup = useAirportQuery();
  const rawRoute = useRoute();
  const directory = useDirectory();
  const route = rawRoute.route;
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

  // The one search box of the airport entry. It lives here, not in either list, so that a re-check switching the
  // entry between the pilot and the global directory keeps the reader's draft instead of clearing or overwriting it.
  const [entryText, setEntryText] = useState(route.q);
  const [entryTextFor, setEntryTextFor] = useState(route.q);
  if (route.q !== entryTextFor) {
    setEntryTextFor(route.q);
    setEntryText(route.q);
  }

  // The directory is open only when the BFF says READY; anything else (not configured, an older BFF, a damaged
  // version, a failed or timed-out probe) leaves the entry on the 20-station pilot, and says so in place.
  const directoryAnswered = directory.status === "loading" ? null : directory;
  const directoryReady = readyDirectory(directory);
  const directoryRecord = route.directory?.dir ?? "";
  // A directory address carries its conditions; a plain `?q=` is the same box, and the source decides what it means.
  const filters: DirectoryFilters = route.directory?.filters ?? { ...EMPTY_FILTERS, q: route.q };

  // The pilot index for the pilot entry on directory cards and details (lib/pilot-link.ts): built once, and only when
  // the directory is open AND is the view on screen (a directory list or record) — a pilot airport's page, the
  // airlines and a page whose directory is closed never pay for it.
  const pilotQuery = setup.status === "ready" ? setup.query : null;
  const pilot = usePilotIndex(pilotQuery, directoryReady !== null && !route.airport && route.view === "airports");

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
        {route.view === "airlines" ? (
          airlineSetup.status === "loading" ? (
            <Loading label="正在准备航司查询…" />
          ) : airlineSetup.status === "not-configured" ? (
            <AirlinesNotConfigured />
          ) : route.airline ? (
            <AirlinePage key={route.airline} query={airlineSetup.query} code={route.airline} back={back} canonical={canonicalAirline} />
          ) : (
            <AirlineSearchPage query={airlineSetup.query} q={route.q} search={searchAirlines} open={openAirline} />
          )
        ) : route.airport ? (
          // A pilot airport's page never waits for the directory probe and never depends on it.
          setup.status === "loading" ? null : setup.status === "not-configured" ? (
            <NotConfigured />
          ) : (
            <AirportPage key={route.airport} query={setup.query} code={route.airport} back={back} canonical={canonical} open={openPeer} />
          )
        ) : directoryRecord ? (
          // A directory record lives in the global directory: while it is not open the page says which of the five
          // reasons applies instead of showing the pilot's "no such airport".
          directoryReady ? (
            <Suspense fallback={<Loading label="正在读取机场资料…" />}>
              <DirectoryView query={directoryReady.query} info={directoryReady.info} directory={route.directory!} pilot={pilot} pilotQuery={pilotQuery} text={entryText} setText={setEntryText} go={go} back={back} />
            </Suspense>
          ) : directoryAnswered ? (
            <DirectoryRecordClosed setup={directoryAnswered} sourceId={directoryRecord} go={go} />
          ) : (
            <Loading label="正在检查全球机场目录…" />
          )
        ) : directory.status === "loading" ? (
          // The one address that waits for the probe, bounded by PROBE_TIMEOUT_MS: a single stable loading state,
          // never the pilot first and the directory a moment later.
          <Loading label="正在准备机场查询…" />
        ) : directoryReady ? (
          <Suspense fallback={<Loading label="正在准备全球机场目录…" />}>
            <DirectoryView query={directoryReady.query} info={directoryReady.info} directory={route.directory ?? { dir: "", filters }} pilot={pilot} pilotQuery={pilotQuery} text={entryText} setText={setEntryText} go={go} back={back} />
          </Suspense>
        ) : setup.status === "loading" ? null : setup.status === "not-configured" ? (
          <NotConfigured />
        ) : (
          <>
            <PilotScopeNotice setup={directoryAnswered!} filters={filters} />
            <SearchPage
              query={setup.query}
              q={route.q}
              text={entryText}
              setText={setEntryText}
              search={search}
              open={openAirport}
            />
          </>
        )}
      </main>
    </div>
  );
}

function NotConfigured() {
  return (
    <div role="alert" data-testid="not-configured" className="pm-paper border-pm-danger-border bg-pm-danger-surface">
      <div className="text-card-title font-semibold text-pm-danger">这个版本没有配置机场服务</div>
      <p className="mt-2 text-body text-pm-secondary">页面不会用其他数据代替。请使用接入了真实机场服务的构建。</p>
    </div>
  );
}

/** The directory's answer when it is open (`READY` with its snapshot), or null for every other outcome. */
function readyDirectory(setup: DirectorySetup): { query: DirectoryQuery; info: DirectoryInfo } | null {
  if (setup.status !== "ready" || setup.availability.kind !== "ready") return null;
  return { query: setup.query, info: setup.availability.info };
}

function NavTab({ view, current, label, go }: { view: View; current: View; label: string; go: ReturnType<typeof useRoute>["go"] }) {
  const active = view === current;
  const href = view === "airlines" ? `${window.location.pathname}?view=airlines` : window.location.pathname;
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
