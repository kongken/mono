import { ArrowLeft, ArrowSquareOut } from "@phosphor-icons/react";
import { useEffect } from "react";
import { countryName, dateOrUnknown, formatLatitude, formatLongitude } from "@/lib/format";
import { isUsableZone } from "@/lib/local-time";
import { officialDeparturesFor } from "@/lib/official-links";
import { failureOf, type AirportQuery } from "@/lib/query";
import { classifyCode, normalizeQuery } from "@/lib/search";
import { useAsync } from "@/lib/useAsync";
import type { AirportAnswer, CatalogInfo } from "@/lib/airport";
import { Chip, DetailHeader, Fact, FactList, LINK_CLASS, Loading, NoMatch, PrimaryButton, QuietButton, Unavailable } from "./parts";
import { LocalClock } from "./LocalClock";
import { AirportMapSlot } from "./map/AirportMapSlot";
import { PeerAirports } from "./PeerAirports";

/**
 * One airport. The code in the address may be IATA or ICAO: HKG and VHHH reach the same record, and the address
 * is then rewritten to the IATA code so both spellings end on the same page.
 */
export function AirportPage({
  query,
  code,
  back,
  canonical,
  open,
}: {
  query: AirportQuery;
  code: string;
  back: () => void;
  canonical: (iata: string) => void;
  open: (iata: string) => void;
}) {
  const typed = classifyCode(normalizeQuery(code));
  const { state, retry } = useAsync<AirportAnswer | "invalid">(`airport:${code}`, async (signal) => {
    if (!typed) return "invalid";
    return query.getAirport(typed, signal);
  });

  const iata = state.status === "done" && state.value !== "invalid" ? state.value.airport.iataCode : null;
  useEffect(() => {
    if (iata && iata !== code) canonical(iata);
  }, [iata, code, canonical]);

  return (
    <div>
      <QuietButton className="-ml-3 mb-3" onClick={back}>
        <ArrowLeft aria-hidden /> 返回搜索
      </QuietButton>
      {Body()}
    </div>
  );

  // Called, not rendered as <Body />: a component declared inside another is a new type on every render, so rendering
  // it would remount the whole detail (and its follow-up lookups) whenever the app re-renders for an unrelated reason.
  function Body() {
    if (state.status === "loading") return <Loading label="正在读取机场资料…" />;
    if (state.status === "failed") {
      if (failureOf(state.error) === "not_found") return <NoMatch title={`目录里没有代码“${normalizeQuery(code).toUpperCase()}”的机场`} />;
      if (failureOf(state.error) === "invalid") return <NoMatch title="这个代码的格式不对" />;
      return <Unavailable onRetry={retry} />;
    }
    if (state.value === "invalid") return <NoMatch title={`“${code}”不是机场代码（IATA 是 3 个字母，ICAO 是 3 到 4 位字母或数字）`} />;
    return <Detail answer={state.value} query={query} open={open} />;
  }
}

function Detail({ answer, query, open }: { answer: AirportAnswer; query: AirportQuery; open: (iata: string) => void }) {
  const { airport, catalog } = answer;
  const zoneKnown = isUsableZone(airport.timezone);
  const link = officialDeparturesFor(airport.iataCode);
  return (
    <article data-testid="airport-detail" data-iata={airport.iataCode}>
      <DetailHeader name={airport.name} nameTestId="airport-name">
        <Chip label="IATA 代码">{airport.iataCode}</Chip>
        <Chip label="ICAO 代码">{airport.icaoCode}</Chip>
      </DetailHeader>

      {/* Wide: what is known about this airport and where it comes from on the left, where to go next on the right.
          Narrow: one column in the order written here, which is also the reading order. */}
      <div className="mt-6 grid gap-4 lg:grid-cols-[minmax(0,1fr)_var(--pm-aside-width)] lg:grid-rows-[auto_1fr] lg:items-start lg:gap-x-6">
        <div className="grid min-w-0 gap-4">
          <div className="pm-paper py-2">
            <FactList>
              <Fact label="服务城市" unknown={!airport.serviceCity} testId="fact-city">
                {airport.serviceCity || "未提供"}
              </Fact>
              <Fact label="国家或地区" testId="fact-country">
                {countryName(airport.countryCode)}
              </Fact>
              <Fact label="位置" testId="fact-position">
                <span className="num">
                  {formatLatitude(airport.latitudeDeg)}，{formatLongitude(airport.longitudeDeg)}
                </span>
              </Fact>
              <Fact label="时区" unknown={!zoneKnown} testId="fact-timezone">
                {zoneKnown ? (
                  <>
                    <span className="font-mono text-code">{airport.timezone}</span>
                    <span className="block text-meta text-pm-secondary">{timezoneSource(catalog)}</span>
                  </>
                ) : (
                  "未知。目录没有核对到这个机场的时区，不按国家或坐标推断。"
                )}
              </Fact>
              <Fact label="当地时间" unknown={!zoneKnown} testId="fact-local-time">
                {zoneKnown ? <LocalClock zone={airport.timezone} /> : "未知"}
              </Fact>
            </FactList>
          </div>

          <AirportMapSlot key={airport.iataCode} airport={airport} />
        </div>

        <div className="grid min-w-0 gap-4 lg:col-start-2 lg:row-span-2">
          <section className={link ? "pm-tonal" : "pm-paper"} aria-label="官方出港板">
            <h2 className="text-section font-medium text-pm-secondary">官方出港板</h2>
            {link ? (
              <div data-testid="official-link">
                <PrimaryButton asChild className="mt-3 h-auto min-h-(--pm-button-height) w-full px-4 py-2 text-center leading-snug whitespace-normal no-underline">
                  <a href={link.url} target="_blank" rel="noopener noreferrer">
                    {link.label}
                    <ArrowSquareOut className="size-4" aria-hidden />
                  </a>
                </PrimaryButton>
                <p className="mt-3 text-meta text-pm-secondary">
                  打开 {link.operator} 的官方网站（新窗口）。本站只提供入口，不抓取、不嵌入官网，也不显示实时航班；链接最近一次人工核对于 {link.checkedOn}。
                </p>
              </div>
            ) : (
              <p className="mt-2 text-body text-pm-secondary" data-testid="no-official-link">
                这个机场还没有人工核对过的官方出港板链接，所以不显示。
              </p>
            )}
          </section>

          <PeerAirports query={query} airport={airport} open={open} />
        </div>

        <Source catalog={catalog} />
      </div>
    </article>
  );
}

function timezoneSource(catalog: CatalogInfo): string {
  const name = catalog.timezoneSourceName;
  if (!name) return "时区来源未提供";
  return `时区来源：${name}${catalog.timezoneSourceVersion ? ` ${catalog.timezoneSourceVersion}` : ""}`;
}

/** Where the record comes from and which dates go with it. A missing source or date says so. */
function Source({ catalog }: { catalog: CatalogInfo }) {
  const hasSource = catalog.sourceName !== "";
  const safeUrl = /^https:\/\//.test(catalog.sourceUrl) ? catalog.sourceUrl : "";
  return (
    <section className="pm-paper min-w-0 lg:col-start-1" aria-label="资料来源" data-testid="source">
      <h2 className="text-section font-medium text-pm-secondary">资料来源</h2>
      <FactList className="mt-1">
        <Fact label="来源" unknown={!hasSource} testId="source-name">
          {hasSource ? (
            <>
              {safeUrl ? (
                <a href={safeUrl} target="_blank" rel="noopener noreferrer" className={LINK_CLASS}>
                  {catalog.sourceName}
                </a>
              ) : (
                catalog.sourceName
              )}
              {catalog.license ? <span className="block text-meta text-pm-secondary">许可：{catalog.license}</span> : null}
            </>
          ) : (
            "未提供。这条资料没有可核对的来源，请不要当作已核对的数据。"
          )}
        </Fact>
        <Fact label="资料日期" unknown={!catalog.snapshotDate} testId="source-snapshot">
          <span className="num">{dateOrUnknown(catalog.snapshotDate)}</span>
          {catalog.snapshotDate ? <span className="block text-meta text-pm-secondary">上游资料对应的日期</span> : null}
        </Fact>
        <Fact label="版本" unknown={!catalog.sourceVersion} testId="source-version">
          {catalog.sourceVersion ?? "未提供"}
        </Fact>
        <Fact label="下载日期" unknown={!catalog.retrievedAt} testId="source-retrieved">
          <span className="num">{dateOrUnknown(catalog.retrievedAt)}</span>
          {catalog.retrievedAt ? <span className="block text-meta text-pm-secondary">文件下载的日期，不是机场资料的生效日期</span> : null}
        </Fact>
      </FactList>
    </section>
  );
}
