import { Flask } from "@phosphor-icons/react";
import { useCallback, type ReactNode } from "react";
import { AirlinePage } from "@/components/AirlinePage";
import { AirlineSearchPage } from "@/components/AirlineSearchPage";
import { AirlinesNotConfigured } from "@/components/AirlineParts";
import { ClosingBand, SearchBand } from "@/components/Band";
import { Loading } from "@/components/parts";
import { AirportPage } from "@/components/AirportPage";
import { DirectoryRecordClosed, PilotScopeNotice } from "@/components/PilotScope";
import { SearchPage } from "@/components/SearchPage";
import { SiteFooter, SiteHeader } from "@/components/SiteChrome";
import type { DirectoryInfo } from "@/lib/directory";
import { addressFilters, addressForm } from "@/lib/directory-search";
import type { DirectoryQuery } from "@/lib/query";
import { isDetail, routeUrl, searchEntryBefore, useRoute } from "@/lib/route";
import { usesSyntheticData } from "@/lib/source";
import { useAirportQuery } from "@/lib/useAirportQuery";
import { useAirlineQuery } from "@/lib/useAirlineQuery";
import { useDirectory, type DirectoryAnswered, type DirectorySetup } from "@/lib/useDirectory";
import { useDirectoryView } from "@/lib/useDirectoryView";
import { useEntryForm } from "@/lib/useEntryForm";
import { usePilotIndex } from "@/lib/usePilotIndex";

// The airport entry has two possible sources, never both at once and never two tabs: the global directory when the BFF
// says at run time that it is open (useDirectory; the page ships no data and has no build switch for it), and the
// 20-station pilot otherwise.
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

  // The entry's form, shared by both sources, and what the address on screen asks for. The pilot understands the box
  // alone; the conditions it cannot honour are named in its notice.
  const entry = useEntryForm(route);
  const asked = addressForm(route);

  const directoryReady = readyDirectory(directory);
  const directoryRecord = route.directory?.dir ?? "";
  // The directory is open AND is the view on screen (its list or one record): only then are its own script and the
  // pilot index behind its pilot links (lib/pilot-link.ts) worth a request. A pilot airport's page, the airlines and a
  // page whose directory is closed never pay for them.
  const onDirectory = directoryReady !== null && route.view === "airports" && !route.airport;
  const view = useDirectoryView(onDirectory);
  const pilotQuery = setup.status === "ready" ? setup.query : null;
  const pilot = usePilotIndex(pilotQuery, onDirectory);

  // Why the directory does not answer, or null while it does or is still being asked. Anything but READY with a view
  // to show it (not configured, an older BFF, a damaged version, a failed or timed-out probe, a view that did not
  // load) leaves the entry on the pilot, and says so in place.
  const closed: DirectoryAnswered | null =
    directory.status === "loading"
      ? null
      : directoryReady === null
        ? directory
        : view.state.status === "failed"
          ? { status: "failed", reason: "view", recheck: view.again, busy: view.busy }
          : null;
  const DirectoryView = view.state.status === "done" ? view.state.value : null;

  // One slate band per page, always around the next lookup: the head of a browse page (its search card sits on the
  // band's lower edge), or the foot of a detail page. Its light crosses again whenever the address changes.
  const detail = isDetail(route);
  const address = routeUrl(route);

  return (
    <div className="flex min-h-dvh flex-col bg-pm-canvas text-pm-ink">
      <SiteHeader view={route.view} go={go} />
      {usesSyntheticData ? (
        <div className="mx-auto w-full max-w-(--pm-shell-width) px-(--pm-margin) pb-4">
          <div
            role="note"
            data-testid="test-mode-banner"
            className="flex items-start gap-2 rounded-tile border border-pm-caution-border bg-pm-caution-surface px-4 py-3 text-meta text-pm-caution-ink"
          >
            <Flask className="mt-0.5 size-4 shrink-0" aria-hidden />
            <span>测试模式：下面的机场和航司是合成数据，尚未接入真实服务，不是已核对的资料。</span>
          </div>
        </div>
      ) : null}
      {detail ? null : <SearchBand view={route.view} signal={address} />}
      <main className={`relative mx-auto w-full max-w-(--pm-shell-width) flex-1 px-(--pm-margin) pb-16 ${detail ? "" : "-mt-(--pm-band-overlap)"}`}>
        {route.view === "airlines" ? (
          airlineSetup.status === "loading" ? (
            <Narrow>
              <Loading label="正在准备航司查询…" />
            </Narrow>
          ) : airlineSetup.status === "not-configured" ? (
            <Narrow>
              <AirlinesNotConfigured />
            </Narrow>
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
        ) : closed && directoryRecord ? (
          // A directory record lives in the global directory: while it is not open the page says which of the reasons
          // applies instead of showing the pilot's "no such airport".
          <Narrow>
            <DirectoryRecordClosed setup={closed} sourceId={directoryRecord} go={go} />
          </Narrow>
        ) : closed ? (
          setup.status === "loading" ? null : setup.status === "not-configured" ? (
            <NotConfigured />
          ) : (
            <SearchPage
              query={setup.query}
              q={asked.text}
              text={entry.form.text}
              setText={entry.setText}
              search={search}
              open={openAirport}
              notice={<PilotScopeNotice setup={closed} filters={asked.conditions} />}
            />
          )
        ) : directoryReady && DirectoryView ? (
          <DirectoryView
            query={directoryReady.query}
            info={directoryReady.info}
            checking={directory.status === "ready" && directory.busy}
            directory={route.directory ?? { dir: "", filters: addressFilters(route) }}
            pilot={pilot}
            pilotQuery={pilotQuery}
            entry={entry}
            go={go}
            back={back}
          />
        ) : (
          // The list and a directory record wait for the probe and the view's script, each bounded by PROBE_TIMEOUT_MS:
          // one stable loading state, never the pilot first and the directory a moment later.
          <Narrow>
            <Loading label={directoryRecord ? "正在读取机场资料…" : "正在准备机场查询…"} />
          </Narrow>
        )}
      </main>
      {detail ? <ClosingBand view={route.view} signal={address} go={go} /> : null}
      <SiteFooter go={go} />
    </div>
  );
}

/** One column of content in the wide page: a single card, a loading state, a notice. */
function Narrow({ children }: { children: ReactNode }) {
  return <div className="mx-auto max-w-(--pm-content-width)">{children}</div>;
}

function NotConfigured() {
  return (
    <Narrow>
      <div role="alert" data-testid="not-configured" className="pm-paper border-pm-danger-border bg-pm-danger-surface">
        <div className="text-card-title font-semibold text-pm-danger">这个版本没有配置机场服务</div>
        <p className="mt-2 text-body text-pm-secondary">页面不会用其他数据代替。请使用接入了真实机场服务的构建。</p>
      </div>
    </Narrow>
  );
}

/** The directory's answer when it is open (`READY` with its snapshot), or null for every other outcome. */
function readyDirectory(setup: DirectorySetup): { query: DirectoryQuery; info: DirectoryInfo } | null {
  if (setup.status !== "ready" || setup.availability.kind !== "ready") return null;
  return { query: setup.query, info: setup.availability.info };
}
