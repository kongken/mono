import { useEffect } from "react";
import { CaretRight } from "@phosphor-icons/react";
import { planAirlineSearch } from "@/lib/airline-search";
import type { Airline, AirlineAnswer, AirlineList } from "@/lib/airline";
import { failureOf, type AirlineQuery } from "@/lib/query";
import { routeUrl } from "@/lib/route";
import { useAsync } from "@/lib/useAsync";
import { AirlinesNotConfigured, SampleNotice } from "./AirlineParts";
import { Chip, Loading, NoMatch, Unavailable } from "./parts";

type Outcome = { kind: "too-long" } | { kind: "found"; answer: AirlineAnswer } | { kind: "list"; list: AirlineList; text: string };

const NO_AIRLINE_NOTE = "这只是一份样本目录，没有收录不代表这家航司不存在，也不能说明有没有这家航司的航班。";

/**
 * The answer to the airline search box. A designator goes to `GetAirline` and, when the sample holds it, straight to
 * that airline's page. Anything else, or a designator the sample does not hold, is searched by name and designator
 * with `ListAirlines`. A service without an airline catalogue is "not configured", never an empty list.
 */
export function AirlineResults({ query, q, open, onClear }: { query: AirlineQuery; q: string; open: (code: string, replace: boolean) => void; onClear: () => void }) {
  const { state, retry } = useAsync<Outcome>(`airlines:${q}`, async (signal) => {
    const plan = planAirlineSearch(q);
    if (plan.kind === "too-long") return { kind: "too-long" };
    if (plan.kind === "code") {
      try {
        return { kind: "found", answer: await query.getAirline(plan.code, signal) };
      } catch (error) {
        // Not in the sample (or not a designator after all): it may still be a name. An outage or a missing catalogue is not.
        const failure = failureOf(error);
        if (failure !== "not_found" && failure !== "invalid") throw error;
      }
    }
    const text = plan.kind === "browse" ? "" : plan.text;
    return { kind: "list", list: await query.listAirlines({ query: text, limit: 50 }, signal), text };
  });

  const foundAirline = state.status === "done" && state.value.kind === "found" ? state.value.answer.airline : null;
  const found = foundAirline ? (foundAirline.iataCode ?? foundAirline.icaoCode ?? null) : null;
  useEffect(() => {
    // The search entry is replaced by the airline page, so Back leaves the search instead of looping into it.
    if (found) open(found, true);
  }, [found, open]);

  if (state.status === "loading" || found) return <Loading label={q ? "正在查找…" : "正在读取样本航司…"} />;
  if (state.status === "failed") {
    return failureOf(state.error) === "not_configured" ? <AirlinesNotConfigured /> : <Unavailable onRetry={retry} subject="航司" missing="航司" />;
  }
  const outcome = state.value;
  if (outcome.kind === "too-long") return <NoMatch title="关键词太长，请缩短到 100 个字符以内" note={NO_AIRLINE_NOTE} />;
  if (outcome.kind !== "list") return null;

  const { list, text } = outcome;
  return (
    <div className="grid gap-4">
      <SampleNotice catalog={list.catalog} />
      {list.airlines.length === 0 ? (
        <NoMatch title={text ? `样本目录里没有匹配“${text}”的航司` : "样本目录里暂时没有航司"} note={NO_AIRLINE_NOTE}>
          {text ? (
            <button type="button" className="mt-3 text-sm text-primary underline underline-offset-4" onClick={onClear}>
              清除搜索，看看样本航司
            </button>
          ) : null}
        </NoMatch>
      ) : (
        <section aria-label="搜索结果">
          <h2 className="text-sm font-medium text-muted-foreground" data-testid="result-heading">
            {text ? `匹配“${text}”的航司：${list.totalMatches} 家` : `样本目录收录的航司：${list.totalMatches} 家`}
          </h2>
          {list.truncated ? (
            <p className="mt-2 rounded-md bg-muted px-3 py-2 text-sm" data-testid="truncated">
              共 {list.totalMatches} 家匹配，这里只显示前 {list.airlines.length} 家。输入更具体的名称或代码可以缩小范围。
            </p>
          ) : null}
          <ul className="mt-3 grid gap-3">
            {list.airlines.map((airline) => (
              <li key={airline.wikidataId}>
                <AirlineCard airline={airline} open={open} />
              </li>
            ))}
          </ul>
        </section>
      )}
    </div>
  );
}

/** The designator an airline's page is addressed by: IATA when it has one, otherwise ICAO. Null when it has neither. */
export function addressOf(airline: Airline): string | null {
  return airline.iataCode ?? airline.icaoCode ?? null;
}

function AirlineCard({ airline, open }: { airline: Airline; open: (code: string, replace: boolean) => void }) {
  const address = addressOf(airline);
  const body = (
    <>
      <div className="min-w-0 flex-1">
        <div className="flex flex-wrap items-center gap-2">
          <Chip label="IATA 代码">{airline.iataCode ?? "无 IATA"}</Chip>
          <Chip label="ICAO 代码">{airline.icaoCode ?? "无 ICAO"}</Chip>
        </div>
        <div className="mt-2 font-medium break-words">{airline.name}</div>
        <div className="text-sm text-muted-foreground">
          {airline.operatingModel.value === "Unknown" ? "运营模式：未知" : `运营模式：${airline.operatingModel.value}`}
          {airline.group ? ` · 集团：${airline.group.value}` : ""}
        </div>
      </div>
      {address ? <CaretRight className="size-5 shrink-0 text-muted-foreground" aria-hidden /> : null}
    </>
  );
  const common = "flex items-center gap-3 rounded-lg border border-border bg-card p-4 no-underline";
  // An airline with neither designator has no address to open; it is listed as it is.
  if (!address) {
    return (
      <div data-testid="airline-card" data-wikidata={airline.wikidataId} className={common}>
        {body}
      </div>
    );
  }
  return (
    <a
      href={routeUrl({ airline: address })}
      onClick={(event) => {
        // Keep the browser's own behaviour for new-tab clicks.
        if (event.defaultPrevented || event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
        event.preventDefault();
        open(address, false);
      }}
      data-testid="airline-card"
      data-code={address}
      data-wikidata={airline.wikidataId}
      className={`${common} transition-colors hover:bg-accent focus-visible:ring-[3px] focus-visible:ring-ring/50 focus-visible:outline-none`}
    >
      {body}
    </a>
  );
}
