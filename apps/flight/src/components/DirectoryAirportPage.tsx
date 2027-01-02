import { ArrowLeft, Warning } from "@phosphor-icons/react";
import { coordinate, httpsLink, isClosed, isSourceId, typeLabel, type DirectoryAirport, type DirectoryInfo, type DirectoryRecord } from "@/lib/directory";
import { failureOf, type AirportQuery, type DirectoryQuery } from "@/lib/query";
import { useAsync } from "@/lib/useAsync";
import { usePilotLinkOnDetail, type PilotIndex } from "@/lib/usePilotIndex";
import { CodeChips, PilotDetailLink, TypeBadge, pilotEntryWords } from "./DirectoryParts";
import { DetailHeader, Fact, FactList, LINK_CLASS, Loading, NoMatch, QuietButton, Unavailable } from "./parts";

const DETAIL_NOTE = "目录里的记录不代表这个机场有航线或某天有直飞：定期航班标记是数据源的声明，没有核实。";

/** One directory record's page. The pilot entry is looked up for this one record only (see lib/usePilotIndex.ts). */
export function DirectoryAirportPage({
  query,
  sourceId,
  checking,
  pilot,
  pilotQuery,
  openPilot,
  back,
}: {
  query: DirectoryQuery;
  sourceId: string;
  checking: boolean;
  pilot: PilotIndex;
  pilotQuery: AirportQuery | null;
  openPilot: (iata: string) => void;
  back: () => void;
}) {
  const { state, retry } = useAsync<DirectoryRecord | "invalid">(`directory-airport:${sourceId}`, async (signal) => {
    if (!isSourceId(sourceId)) return "invalid";
    return query.getAirport(sourceId, signal);
  });
  return (
    <div>
      <QuietButton className="-ml-3 mb-3" onClick={back}>
        <ArrowLeft aria-hidden /> 返回列表
      </QuietButton>
      {state.status === "loading" ? (
        <Loading label="正在读取机场资料…" />
      ) : state.status === "failed" ? (
        failureOf(state.error) === "not_found" ? (
          <NoMatch title={`目录快照里没有编号“${sourceId}”的记录`} note={DETAIL_NOTE} />
        ) : failureOf(state.error) === "invalid" ? (
          <NoMatch title="这个编号的格式不对" note={DETAIL_NOTE} />
        ) : checking ? (
          <Loading label="正在重新检查全球机场目录…" />
        ) : (
          <Unavailable onRetry={retry} subject="全球机场目录" missing="机场" />
        )
      ) : state.value === "invalid" ? (
        <NoMatch title="这个编号的格式不对" note={DETAIL_NOTE} />
      ) : (
        <Detail record={state.value} pilot={pilot} pilotQuery={pilotQuery} openPilot={openPilot} />
      )}
    </div>
  );
}

function Detail({ record, pilot, pilotQuery, openPilot }: { record: DirectoryRecord; pilot: PilotIndex; pilotQuery: AirportQuery | null; openPilot: (iata: string) => void }) {
  const { airport: a, info } = record;
  const closed = isClosed(a);
  const lat = coordinate(a.latitudeDeg, "lat");
  const lon = coordinate(a.longitudeDeg, "lon");
  const link = usePilotLinkOnDetail(pilotQuery, pilot, a);
  return (
    <article data-testid="directory-detail" data-source-id={a.sourceId} data-closed={closed ? "true" : undefined}>
      <DetailHeader name={a.name} nameTestId="directory-name">
        <TypeBadge airport={a} />
        <CodeChips airport={a} />
      </DetailHeader>
      {closed ? (
        <div role="alert" data-testid="closed-banner" className="mt-4 flex items-start gap-2 rounded-tile border border-pm-danger-border bg-pm-danger-surface px-4 py-3 text-body text-pm-danger">
          <Warning className="mt-0.5 size-5 shrink-0" weight="fill" aria-hidden />
          <span>数据源把这个机场标为“已关闭”。它不提供旅客服务，请不要把它当作可用的机场。</span>
        </div>
      ) : null}
      {/* The pilot entry comes first in reading order (and on a phone); on a wide screen it heads the second column. */}
      <div className="mt-6 grid gap-4 lg:grid-cols-[minmax(0,1fr)_var(--pm-aside-width)] lg:grid-rows-[auto_1fr] lg:items-start lg:gap-x-6">
        {link ? (
          <div className="pm-tonal lg:col-start-2" data-testid="directory-pilot-entry" data-source-id={link.airport.sourceId}>
            <div className="text-card-title font-semibold text-pm-slate">这个机场也在 20 站试点目录里</div>
            <p className="mt-1.5 text-body text-pm-ink">
              按上游源编号（source id）与试点目录的记录精确匹配，不按名称或代码推断。试点详细页有{pilotEntryWords()}。
            </p>
            <div className="mt-2">
              <PilotDetailLink iataCode={link.iataCode} open={openPilot} />
            </div>
          </div>
        ) : null}
        <div className={`pm-paper min-w-0 py-2 lg:col-start-1 lg:row-span-2 lg:row-start-1 ${closed ? "border-pm-danger-border" : ""}`}>
          <FactList>
            <Fact label="类型" testId="fact-type">
              {typeLabel(a.type)}
              <span className="block text-meta text-pm-secondary">数据源的类型：{a.type || "未提供"}</span>
            </Fact>
            <Fact label="默认民航范围" testId="fact-scope">
              {a.inDefaultScope ? "在范围内（数据源标注有定期航班的大、中、小型机场）" : "不在默认范围内，只有选择“全部类型”才会出现在列表里"}
            </Fact>
            <Fact label="IATA 代码" unknown={!a.iataCode} testId="fact-iata">
              {a.iataCode || "未提供"}
            </Fact>
            <Fact label="ICAO 代码" unknown={!a.icaoCode} testId="fact-icao">
              {a.icaoCode || "未提供"}
            </Fact>
            <Fact label="其他代码" unknown={!a.ident && !a.gpsCode && !a.localCode} testId="fact-other-codes">
              {a.ident || a.gpsCode || a.localCode ? (
                <>
                  {a.ident ? <span className="block">数据源标识：<span className="font-mono text-code">{a.ident}</span></span> : null}
                  {a.gpsCode ? <span className="block">GPS 代码：<span className="font-mono text-code">{a.gpsCode}</span></span> : null}
                  {a.localCode ? <span className="block">本地代码：<span className="font-mono text-code">{a.localCode}</span></span> : null}
                  <span className="block text-meta text-pm-secondary">这些不是 ICAO 代码，不能当作 ICAO 代码使用。</span>
                </>
              ) : (
                "未提供"
              )}
            </Fact>
            <Fact label="服务城市" unknown={!a.municipality} testId="fact-city">
              {a.municipality || "未提供"}
            </Fact>
            <Fact label="国家或地区" unknown={!a.isoCountry} testId="fact-country">
              {a.isoCountry ? (a.countryName ? `${a.countryName}（${a.isoCountry}）` : a.isoCountry) : "未提供"}
            </Fact>
            <Fact label="行政区" unknown={!a.isoRegion} testId="fact-region">
              {a.isoRegion ? (a.regionName ? `${a.regionName}（${a.isoRegion}）` : a.isoRegion) : "未提供"}
            </Fact>
            <Fact label="位置" unknown={!lat || !lon} testId="fact-position">
              {lat && lon ? <span className="num">{lat}，{lon}</span> : "未提供或不可用"}
            </Fact>
            <Fact label="海拔" unknown={!a.elevationFt} testId="fact-elevation">
              {a.elevationFt ? <span className="num">{a.elevationFt} 英尺</span> : "未提供"}
            </Fact>
            <Fact label="时区" unknown testId="fact-timezone">
              目录没有核对时区，这里不显示当地时间，也不按国家或坐标推断。
            </Fact>
            <Fact label="定期航班标记" testId="fact-scheduled">
              {a.scheduledService === "yes" ? "数据源标注：有" : a.scheduledService === "no" ? "数据源标注：无" : "未提供"}
              <span className="block text-meta text-pm-secondary">这是数据源的声明，没有核实，不代表某天有直飞。</span>
            </Fact>
            <Links airport={a} />
          </FactList>
        </div>
        <div className="min-w-0 lg:col-start-2">
          <Source info={info} />
          <p className="mt-4 text-meta text-pm-secondary" data-testid="directory-detail-note">
            {DETAIL_NOTE}
          </p>
        </div>
      </div>
    </article>
  );
}

function Links({ airport }: { airport: DirectoryAirport }) {
  const rows: [string, string, string][] = [
    ["官方网站", airport.homeLink, "home"],
    ["维基百科", airport.wikipediaLink, "wikipedia"],
  ];
  return (
    <>
      {rows.map(([label, value, id]) => {
        const href = httpsLink(value);
        return (
          <Fact key={id} label={label} unknown={!value} testId={`fact-${id}`}>
            {!value ? (
              "未提供"
            ) : href ? (
              <>
                <a href={href} target="_blank" rel="noopener noreferrer" className={`${LINK_CLASS} break-all`}>
                  {value}
                </a>
                <span className="block text-meta text-pm-secondary">数据源提供的地址，没有核实，新窗口打开。</span>
              </>
            ) : (
              <>
                <span className="break-all">{value}</span>
                <span className="block text-meta text-pm-secondary">不是 https 地址，不作为链接。</span>
              </>
            )}
          </Fact>
        );
      })}
    </>
  );
}

/** The snapshot the record comes from: the three source tables with their license and download date. */
function Source({ info }: { info: DirectoryInfo }) {
  return (
    <section className="pm-paper" aria-label="资料来源" data-testid="directory-source">
      <h2 className="text-section font-medium text-pm-secondary">资料来源</h2>
      <FactList className="mt-1">
        <Fact label="快照" testId="source-snapshot">
          <span className="font-mono text-code break-all">{info.snapshotId.slice(0, 16)}…</span>
          <span className="block text-meta text-pm-secondary">共 {info.airportCount.toLocaleString("zh-CN")} 条记录</span>
        </Fact>
        {info.sources.map((s) => {
          const href = httpsLink(s.url);
          return (
            <Fact key={s.table} label={s.table} testId={`source-${s.table}`}>
              {href ? (
                <a href={href} target="_blank" rel="noopener noreferrer" className={`${LINK_CLASS} break-all`}>
                  {s.url}
                </a>
              ) : (
                s.url || "地址未提供"
              )}
              <span className="block text-meta text-pm-secondary">
                许可：{s.license || "未提供"} · 下载日期：<span className="num">{s.retrievedAt || "未提供"}</span>（文件下载的日期，不是资料的生效日期）
              </span>
            </Fact>
          );
        })}
      </FactList>
    </section>
  );
}
