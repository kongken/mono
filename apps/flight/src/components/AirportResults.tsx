import { useEffect } from "react";
import { CaretRight } from "@phosphor-icons/react";
import { countryName } from "@/lib/format";
import { failureOf, type AirportQuery } from "@/lib/query";
import { planSearch } from "@/lib/search";
import { useAsync } from "@/lib/useAsync";
import type { Airport, AirportList, AirportAnswer } from "@/lib/airport";
import { routeUrl } from "@/lib/route";
import { Chip, Loading, NoMatch, Unavailable } from "./parts";

type Outcome = { kind: "too-long" } | { kind: "found"; answer: AirportAnswer } | { kind: "list"; list: AirportList; text: string };

/**
 * The answer to the search box. A code goes to `GetAirport` and, when the catalogue holds it, straight to that
 * airport's page (the same record for HKG and VHHH). Anything else, or a code the catalogue does not hold, is
 * searched by name and serving city with `ListAirports`.
 */
export function AirportResults({ query, q, open, onClear }: { query: AirportQuery; q: string; open: (iata: string, replace: boolean) => void; onClear: () => void }) {
  const { state, retry } = useAsync<Outcome>(`results:${q}`, async (signal) => {
    const plan = planSearch(q);
    if (plan.kind === "too-long") return { kind: "too-long" };
    if (plan.kind === "code") {
      try {
        return { kind: "found", answer: await query.getAirport(plan.code, signal) };
      } catch (error) {
        // Not in the catalogue (or not a code after all): it may still be a name or a city.
        if (failureOf(error) === "unavailable") throw error;
      }
    }
    const text = plan.kind === "browse" ? "" : plan.text;
    return { kind: "list", list: await query.listAirports({ query: text, limit: 50 }, signal), text };
  });

  const found = state.status === "done" && state.value.kind === "found" ? state.value.answer.airport.iataCode : null;
  useEffect(() => {
    // The search entry is replaced by the airport page, so Back leaves the search instead of looping into it.
    if (found) open(found, true);
  }, [found, open]);

  if (state.status === "loading" || found) return <Loading label={q ? "正在查找…" : "正在读取试点机场…"} />;
  if (state.status === "failed") return <Unavailable onRetry={retry} />;
  const outcome = state.value;
  if (outcome.kind === "too-long") return <NoMatch title="关键词太长，请缩短到 100 个字符以内" />;
  if (outcome.kind !== "list") return null;

  const { list, text } = outcome;
  if (list.airports.length === 0) {
    return (
      <NoMatch title={text ? `目录里没有匹配“${text}”的机场` : "目录里暂时没有机场"}>
        {text ? (
          <button type="button" className="mt-3 text-sm text-primary underline underline-offset-4" onClick={onClear}>
            清除搜索，看看试点机场
          </button>
        ) : null}
      </NoMatch>
    );
  }
  return (
    <section aria-label="搜索结果">
      <h2 className="text-sm font-medium text-muted-foreground" data-testid="result-heading">
        {text ? `匹配“${text}”的机场：${list.totalMatches} 个` : `目录收录的试点机场：${list.totalMatches} 个`}
      </h2>
      {list.truncated ? (
        <p className="mt-2 rounded-md bg-muted px-3 py-2 text-sm" data-testid="truncated">
          共 {list.totalMatches} 个匹配，这里只显示前 {list.airports.length} 个。输入更具体的名称或城市可以缩小范围。
        </p>
      ) : null}
      <ul className="mt-3 grid gap-3">
        {list.airports.map((airport) => (
          <li key={airport.iataCode}>
            <AirportCard airport={airport} open={open} />
          </li>
        ))}
      </ul>
    </section>
  );
}

function AirportCard({ airport, open }: { airport: Airport; open: (iata: string, replace: boolean) => void }) {
  const href = routeUrl({ airport: airport.iataCode });
  return (
    <a
      href={href}
      onClick={(event) => {
        // Keep the browser's own behaviour for new-tab clicks.
        if (event.defaultPrevented || event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
        event.preventDefault();
        open(airport.iataCode, false);
      }}
      data-testid="airport-card"
      data-iata={airport.iataCode}
      className="flex items-center gap-3 rounded-lg border border-border bg-card p-4 no-underline transition-colors hover:bg-accent focus-visible:ring-[3px] focus-visible:ring-ring/50 focus-visible:outline-none"
    >
      <div className="min-w-0 flex-1">
        <div className="flex flex-wrap items-center gap-2">
          <Chip label="IATA 代码">{airport.iataCode}</Chip>
          <Chip label="ICAO 代码">{airport.icaoCode}</Chip>
        </div>
        <div className="mt-2 font-medium break-words">{airport.name}</div>
        <div className="text-sm text-muted-foreground">
          {airport.serviceCity || "服务城市未提供"} · {countryName(airport.countryCode)}
        </div>
      </div>
      <CaretRight className="size-5 shrink-0 text-muted-foreground" aria-hidden />
    </a>
  );
}
