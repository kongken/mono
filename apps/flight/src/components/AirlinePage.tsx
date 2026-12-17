import { ArrowLeft, Airplane } from "@phosphor-icons/react";
import { useEffect } from "react";
import { classifyAirlineCode, normalizeQuery } from "@/lib/airline-search";
import type { AirlineAnswer } from "@/lib/airline";
import { failureOf, type AirlineQuery } from "@/lib/query";
import { useAsync } from "@/lib/useAsync";
import { AirlinesNotConfigured, ClaimValue, SampleNotice, WikidataSource } from "./AirlineParts";
import { addressOf } from "./AirlineResults";
import { Chip, Disc, Fact, Loading, NoMatch, QuietButton, Unavailable } from "./parts";

const NO_AIRLINE_NOTE = "这只是一份样本目录，没有收录不代表这家航司不存在，也不能说明有没有这家航司的航班。";

/**
 * One airline. The designator in the address may be IATA or ICAO; the address is then rewritten to the IATA
 * designator (or the ICAO one when the airline has no IATA) so both spellings end on the same page.
 */
export function AirlinePage({ query, code, back, canonical }: { query: AirlineQuery; code: string; back: () => void; canonical: (code: string) => void }) {
  const typed = classifyAirlineCode(normalizeQuery(code));
  const { state, retry } = useAsync<AirlineAnswer | "invalid">(`airline:${code}`, async (signal) => {
    if (!typed) return "invalid";
    return query.getAirline(typed, signal);
  });

  const address = state.status === "done" && state.value !== "invalid" ? addressOf(state.value.airline) : null;
  useEffect(() => {
    if (address && address !== code) canonical(address);
  }, [address, code, canonical]);

  return (
    <div className="grid gap-4">
      <div>
        <QuietButton className="-ml-3" onClick={back}>
          <ArrowLeft aria-hidden /> 返回搜索
        </QuietButton>
      </div>
      {Body()}
    </div>
  );

  // Called, not rendered as <Body />: a component declared inside another is a new type on every render, so rendering
  // it would remount the whole detail (and its follow-up lookups) whenever the app re-renders for an unrelated reason.
  function Body() {
    if (state.status === "loading") return <Loading label="正在读取航司资料…" />;
    if (state.status === "failed") {
      const failure = failureOf(state.error);
      if (failure === "not_configured") return <AirlinesNotConfigured />;
      if (failure === "not_found") return <NoMatch title={`样本目录里没有代码“${normalizeQuery(code).toUpperCase()}”的航司`} note={NO_AIRLINE_NOTE} />;
      if (failure === "invalid") return <NoMatch title="这个代码的格式不对" note={NO_AIRLINE_NOTE} />;
      return <Unavailable onRetry={retry} subject="航司" missing="航司" />;
    }
    if (state.value === "invalid") return <NoMatch title={`“${code}”不是航司代码（IATA 是 2 位字母或数字，ICAO 是 3 位字母）`} note={NO_AIRLINE_NOTE} />;
    return <Detail answer={state.value} />;
  }
}

function Detail({ answer }: { answer: AirlineAnswer }) {
  const { airline, catalog } = answer;
  return (
    <>
      <SampleNotice catalog={catalog} />
      <article className="pm-paper p-5 sm:p-6" data-testid="airline-detail" data-wikidata={airline.wikidataId}>
        <header>
          <div className="flex flex-wrap items-center gap-2">
            <Disc>
              <Airplane className="size-5" weight="fill" aria-hidden />
            </Disc>
            <Chip label="IATA 代码">{airline.iataCode ?? "无 IATA"}</Chip>
            <Chip label="ICAO 代码">{airline.icaoCode ?? "无 ICAO"}</Chip>
          </div>
          <h1 className="mt-4 text-title font-semibold break-words text-pm-slate" data-testid="airline-name">
            {airline.name}
          </h1>
        </header>

        <dl className="mt-4 divide-y divide-pm-hairline">
          <Fact label="IATA 代码" unknown={!airline.iataCode} testId="fact-iata">
            {airline.iataCode ?? "未提供。Wikidata 没有这家航司的 IATA 代码，不推测。"}
          </Fact>
          <Fact label="ICAO 代码" unknown={!airline.icaoCode} testId="fact-icao">
            {airline.icaoCode ?? "未提供。Wikidata 没有这家航司的 ICAO 代码，不推测。"}
          </Fact>
          <Fact label="运营模式" unknown={isUnknown(airline.operatingModel)} testId="fact-model">
            <ClaimValue claim={airline.operatingModel} label="运营模式资料" />
          </Fact>
          <Fact label="所属集团" unknown={!airline.group || isUnknown(airline.group)} testId="fact-group">
            {airline.group ? <ClaimValue claim={airline.group} label="集团资料" /> : "未提供"}
          </Fact>
          <Fact label="枢纽机场" unknown={airline.hubs.length === 0} testId="fact-hubs">
            {airline.hubs.length === 0 ? (
              "未提供"
            ) : (
              <ul className="grid gap-2.5">
                {airline.hubs.map((hub) => (
                  <li key={hub.value}>
                    <ClaimValue claim={hub} />
                  </li>
                ))}
              </ul>
            )}
          </Fact>
          <Fact label="收录依据" testId="fact-basis">
            <ClaimValue claim={airline.pilotBasis} />
          </Fact>
        </dl>

        <section className="pm-inset mt-6" aria-label="资料来源" data-testid="airline-source">
          <h2 className="text-section font-medium text-pm-secondary">资料来源</h2>
          <dl className="mt-1 divide-y divide-pm-hairline">
            <Fact label="代码来源" testId="source-wikidata">
              <WikidataSource id={airline.wikidataId} reviewedAt={airline.wikidataReviewedAt} catalog={catalog} />
            </Fact>
            <Fact label="目录" testId="source-scope">
              收录 {catalog.airlineCount} 家 · {catalog.scopeStatus === "explicit" ? "范围已明确" : "范围未确定"} · 范围核对于 <span className="num">{catalog.scopeReviewedAt}</span>
            </Fact>
          </dl>
        </section>
      </article>
    </>
  );
}

function isUnknown(claim: { value: string; evidence?: unknown }): boolean {
  return claim.value === "Unknown" || !claim.evidence;
}
