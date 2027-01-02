import { useEffect, useRef, useState } from "react";
import { ArrowClockwise, WarningCircle } from "@phosphor-icons/react";
import type { Airport } from "@/lib/airport";
import { failureOf, type DirectoryQuery } from "@/lib/query";
import { pilotLinkFor } from "@/lib/pilot-link";
import { useAsync } from "@/lib/useAsync";
import type { DirectoryAirport, DirectoryFilters, DirectoryPage } from "@/lib/directory";
import { DirectoryCard } from "./DirectoryParts";
import { Loading, NoMatch, QuietButton, SecondaryButton, SectionLabel, Unavailable } from "./parts";

const NO_MATCH_NOTE = "没有匹配的记录不代表机场不存在，也不能说明有没有航线：目录只是一份开放数据的快照。";

interface Extra {
  /** The first page these pages were added to: a different first page makes them void. */
  forPage: DirectoryPage | null;
  airports: DirectoryAirport[];
  next: string;
  more: "idle" | "loading" | "failed";
}

/**
 * The answer to the filters: the first page, then further pages added below it with the token of the previous
 * page (held in memory, never in the address). The caller keys this component by the filters, so a different
 * query always starts from a clean first page. A token the service no longer accepts (another snapshot or
 * another query) is said plainly and the list starts again from its first page: nothing is skipped or repeated.
 */
export function DirectoryResults({
  query,
  checking,
  filters,
  open,
  openPilot,
  pilotBySourceId,
  onShowAll,
  onSearchAsText,
}: {
  query: DirectoryQuery;
  checking: boolean;
  filters: DirectoryFilters;
  open: (sourceId: string) => void;
  openPilot: (iata: string) => void;
  /** The pilot airports by source id, for the pilot page entry on each matching card (see lib/pilot-link.ts). */
  pilotBySourceId: ReadonlyMap<string, Airport>;
  onShowAll: () => void;
  /** Search the code itself as a keyword, for a code the directory does not hold (it may be a name or a city). */
  onSearchAsText: () => void;
}) {
  const { state, retry } = useAsync<DirectoryPage>("directory-first-page", (signal) => query.search(filters, "", signal));
  const [extra, setExtra] = useState<Extra>({ forPage: null, airports: [], next: "", more: "idle" });
  const [expired, setExpired] = useState(false);
  const alive = useRef(true);
  useEffect(() => {
    alive.current = true;
    return () => {
      alive.current = false;
    };
  }, []);

  const first = state.status === "done" ? state.value : null;
  // Pages added to an older first page are not shown.
  const current = first && extra.forPage === first ? extra : { forPage: first, airports: [] as DirectoryAirport[], next: first?.nextPageToken ?? "", more: "idle" as const };

  const loadMore = async () => {
    if (!first || current.more === "loading" || !current.next) return;
    const token = current.next;
    setExtra({ ...current, more: "loading" });
    try {
      const page = await query.search(filters, token);
      if (!alive.current) return;
      setExtra({ forPage: first, airports: [...current.airports, ...page.airports], next: page.nextPageToken, more: "idle" });
    } catch (error) {
      if (!alive.current) return;
      if (failureOf(error) === "expired_token") {
        // The token no longer fits the snapshot or the query: back to the first page, said out loud.
        setExpired(true);
        setExtra({ forPage: null, airports: [], next: "", more: "idle" });
        retry();
      } else {
        setExtra({ ...current, more: "failed" });
      }
    }
  };

  const banner = expired ? (
    <div role="status" data-testid="directory-expired" className="mb-3 flex items-start gap-2 rounded-tile border border-pm-caution-border bg-pm-caution-surface px-4 py-3 text-body text-pm-caution-ink">
      <WarningCircle className="mt-0.5 size-5 shrink-0" aria-hidden />
      <span>翻页令牌已失效：目录数据或查询条件已经变化。已回到第一页，请从头查看，没有跳过或重复的记录。</span>
    </div>
  ) : null;

  if (state.status === "loading") return <>{banner}<Loading label="正在查找…" /></>;
  if (state.status === "failed") {
    if (failureOf(state.error) === "invalid") return <>{banner}<NoMatch title="查询条件的格式不对，请检查后再试" note={NO_MATCH_NOTE} /></>;
    // The directory is being asked whether it is still open: the pilot takes over if not, and the retry is for a
    // directory that is open and failed this one read.
    if (checking) return <>{banner}<Loading label="正在重新检查全球机场目录…" /></>;
    return <>{banner}<Unavailable onRetry={retry} subject="全球机场目录" missing="机场" /></>;
  }

  const page = state.value;
  const airports = [...page.airports, ...current.airports];
  const scopeNote =
    filters.scope === "all"
      ? "全部类型：包含关闭机场、直升机场、水上机场和没有 IATA / ICAO 代码的记录。"
      : "默认范围：数据源标注有定期航班的大型、中型和小型机场。关闭机场、直升机场、水上机场和没有代码的记录不在其中，选择“全部类型”可以查看。";

  if (page.totalMatches === 0) {
    return (
      <>
        {banner}
        <NoMatch title="没有匹配这些条件的机场" note={NO_MATCH_NOTE}>
          {filters.code ? (
            // A code the directory does not hold may still be a name or a city: offered, never guessed at automatically.
            <QuietButton className="mt-3 -ml-3" onClick={onSearchAsText} data-testid="try-as-text">
              把“{filters.code}”按名称或城市再找一次
            </QuietButton>
          ) : null}
          {filters.scope === "passenger" ? (
            <QuietButton className="mt-3 -ml-3" onClick={onShowAll} data-testid="try-all">
              在全部类型里再找一次
            </QuietButton>
          ) : null}
        </NoMatch>
      </>
    );
  }

  return (
    <section aria-label="搜索结果">
      {banner}
      <SectionLabel testId="directory-heading">{`${filters.scope === "all" ? "全部类型" : "默认民航范围"}：共 ${page.totalMatches} 个匹配`}</SectionLabel>
      <p className="mt-2 text-meta text-pm-secondary" data-testid="directory-scope-note">
        {scopeNote}
      </p>
      {filters.code && page.totalMatches > 1 ? (
        <p className="mt-3 rounded-tile border border-pm-caution-border bg-pm-caution-surface px-4 py-3 text-body text-pm-caution-ink" data-testid="directory-candidates">
          代码“{filters.code}”对应 {page.totalMatches} 个不同的机场，全部列在下面，没有替你选其中一个。请按名称、城市或国家确认。
        </p>
      ) : null}
      <ul className="mt-3 grid gap-(--pm-card-gap) md:grid-cols-2">
        {airports.map((airport) => (
          <li key={airport.sourceId}>
            <DirectoryCard airport={airport} open={open} openPilot={openPilot} pilotIata={pilotLinkFor(airport, pilotBySourceId)?.iataCode} />
          </li>
        ))}
      </ul>
      <div className="mt-4" data-testid="directory-footer">
        <p className="text-meta text-pm-secondary" data-testid="directory-count">
          已显示 {airports.length} / {page.totalMatches} 个
        </p>
        {current.next ? (
          current.more === "failed" ? (
            <div role="alert" data-testid="directory-more-failed" className="mt-2 rounded-tile border border-pm-danger-border bg-pm-danger-surface px-4 py-3">
              <div className="text-body text-pm-danger">没能加载下一页，已显示的结果没有变化。</div>
              <SecondaryButton className="mt-3" onClick={loadMore}>
                <ArrowClockwise aria-hidden /> 重试加载下一页
              </SecondaryButton>
            </div>
          ) : (
            <SecondaryButton className="mt-2 w-full sm:w-auto" onClick={loadMore} disabled={current.more === "loading"} data-testid="directory-more">
              {current.more === "loading" ? "正在加载…" : "加载更多"}
            </SecondaryButton>
          )
        ) : (
          <p className="mt-1 text-meta text-pm-secondary" data-testid="directory-end">
            已经是最后一页。
          </p>
        )}
      </div>
    </section>
  );
}
