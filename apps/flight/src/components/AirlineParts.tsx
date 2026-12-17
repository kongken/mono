import type { ReactNode } from "react";
import { ArrowSquareOut, Info, PlugsConnected } from "@phosphor-icons/react";
import { type AirlineCatalogInfo, type Claim, type Evidence, evidenceKindLabel, safeHttpsUrl, wikidataUrl } from "@/lib/airline";
import { dateOrUnknown } from "@/lib/format";
import { Disc, LINK_CLASS } from "./parts";

/** The airline notes never read as a full list, a current timetable or who flies a given flight. */
export const AIRLINE_SAMPLE_NOTICE = "样本目录，不代表完整名单或逐班实际承运";

/** Shown on every airline page, above the content. Not dismissible: it is part of what the data is. */
export function SampleNotice({ catalog }: { catalog?: AirlineCatalogInfo }) {
  return (
    <div role="note" data-testid="airline-sample-notice" className="flex items-start gap-3 rounded-card border border-pm-caution-border bg-pm-caution-surface px-4 py-3 text-pm-caution-ink">
      <Info className="mt-0.5 size-5 shrink-0" weight="fill" aria-hidden />
      <div>
        <div className="text-card-head font-semibold">{AIRLINE_SAMPLE_NOTICE}</div>
        <p className="mt-1 text-meta">
          这里只是一份少量航司的查询样本：没有收录不代表这家航司不存在，收录了也不说明它现在飞哪条航线、哪个航班由谁承运。不含实时航班、票价或评分。
          {catalog?.scopeBasis ? <span className="mt-1.5 block" data-testid="airline-scope-basis">目录说明：{catalog.scopeBasis}</span> : null}
        </p>
      </div>
    </div>
  );
}

/** The service has no airline catalogue (or this build has no airline service): said plainly, nothing is substituted. */
export function AirlinesNotConfigured() {
  return (
    <div role="status" data-testid="airlines-not-configured" className="pm-paper">
      <div className="flex items-start gap-3">
        <Disc>
          <PlugsConnected className="size-5" aria-hidden />
        </Disc>
        <div className="min-w-0 flex-1 pt-1.5">
          <div className="text-card-title font-semibold text-pm-ink">航司查询样本暂未开放</div>
          <p className="mt-1.5 text-body text-pm-secondary">这个环境的服务没有配置航司目录，所以没有航司可查。页面不会用其他数据代替。机场查询不受影响。</p>
        </div>
      </div>
    </div>
  );
}

/** A link to an https address only; anything else is shown as text so it is never a clickable unknown scheme. */
export function SourceLink({ url, children }: { url: string; children?: ReactNode }) {
  const safe = safeHttpsUrl(url);
  if (!safe) return <span className="break-all">{children ?? url}</span>;
  return (
    <a href={safe} target="_blank" rel="noopener noreferrer" className={`inline-flex items-center gap-1 break-all ${LINK_CLASS}`}>
      {children ?? safe}
      <ArrowSquareOut className="size-3.5 shrink-0" aria-hidden />
    </a>
  );
}

/** One evidence citation: its kind, the source page, the date it applies to (only when the source states one) and when it was checked. */
export function EvidenceLine({ evidence }: { evidence: Evidence }) {
  return (
    <span className="mt-1 block text-meta text-pm-secondary" data-testid="evidence">
      {evidenceKindLabel(evidence.kind)}：<SourceLink url={evidence.sourceUrl} />
      <span className="block">
        {evidence.asOf ? <>适用日期 <span className="num">{evidence.asOf}</span> · </> : "来源没有给出适用日期 · "}核对于 <span className="num">{evidence.reviewedAt}</span>
      </span>
    </span>
  );
}

/** A value and the evidence under it. A claim without evidence is `Unknown`, and is written as "未知" and nothing else. */
export function ClaimValue({ claim, label }: { claim: Claim; label?: string }) {
  if (claim.value === "Unknown" || !claim.evidence) return <span data-testid="claim-unknown">未知{label ? `（目录没有可核对的${label}）` : ""}</span>;
  return (
    <span data-testid="claim">
      {claim.value}
      <EvidenceLine evidence={claim.evidence} />
    </span>
  );
}

/** Where the airline codes come from: Wikidata, its licence and the date the values were checked. */
export function WikidataSource({ id, reviewedAt, catalog }: { id: string; reviewedAt: string; catalog: AirlineCatalogInfo }) {
  const entity = wikidataUrl(id);
  return (
    <>
      <span className="block">
        {entity ? (
          <SourceLink url={entity}>
            {catalog.sourceName || "Wikidata"} {id}
          </SourceLink>
        ) : (
          <span>
            {catalog.sourceName || "Wikidata"} {id}
          </span>
        )}
      </span>
      <span className="block text-meta text-pm-secondary">
        IATA 代码 {catalog.iataProperty || "P229"}、ICAO 代码 {catalog.icaoProperty || "P230"}
        {catalog.license ? ` · 许可：${catalog.license}` : ""}
        <span className="block">核对于 <span className="num">{dateOrUnknown(reviewedAt)}</span></span>
      </span>
    </>
  );
}
