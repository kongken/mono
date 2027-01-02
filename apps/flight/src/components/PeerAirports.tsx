import { ArrowClockwise, CaretRight } from "@phosphor-icons/react";
import type { ReactNode } from "react";
import { countryName } from "@/lib/format";
import { formatKm, peerCodesFor, peerGroupFor, rankPeers, type Peer } from "@/lib/peer-airports";
import { failureOf, type AirportQuery } from "@/lib/query";
import { routeUrl } from "@/lib/route";
import { useAsync } from "@/lib/useAsync";
import type { Airport } from "@/lib/airport";
import { Chip, SecondaryButton } from "./parts";

/**
 * Same-city / regional alternative airports on an airport page: a hand-kept group (`lib/peer-airports.ts`), filtered
 * to the airports the catalogue actually holds, with the straight-line distance from this airport. It is plain
 * text and links; it needs no map, and nothing here is drawn from a guess: a member the catalogue lacks is not shown,
 * a position that cannot be used gives "distance unknown", and a service failure is said as such (the airport's own
 * details above stay as they are).
 */
export function PeerAirports({ query, airport, open }: { query: AirportQuery; airport: Airport; open: (iata: string) => void }) {
  const group = peerGroupFor(airport.iataCode);
  if (!group) {
    return (
      <Shell>
        <p className="mt-2 text-body text-pm-secondary" data-testid="peer-none">
          本站没有为这个机场维护同城 / 区域机场的分组，所以不显示对照。这不代表附近没有其他机场。
        </p>
      </Shell>
    );
  }
  return <GroupPeers query={query} airport={airport} open={open} groupName={group.name} reviewedAt={group.reviewedAt} groupId={group.id} />;
}

function GroupPeers({
  query,
  airport,
  open,
  groupName,
  groupId,
  reviewedAt,
}: {
  query: AirportQuery;
  airport: Airport;
  open: (iata: string) => void;
  groupName: string;
  groupId: string;
  reviewedAt: string;
}) {
  const codes = peerCodesFor(airport.iataCode);
  // One exact lookup per member, so the catalogue's own answer (and not a list cap) decides who is "in the catalogue".
  const { state, retry } = useAsync<Airport[]>(`peers:${airport.iataCode}`, async (signal) => {
    const answers = await Promise.all(
      codes.map(async (code) => {
        try {
          return (await query.getAirport({ type: "iata", value: code }, signal)).airport;
        } catch (error) {
          if (failureOf(error) === "not_found") return null;
          throw error;
        }
      }),
    );
    return answers.filter((a): a is Airport => a !== null);
  });

  if (state.status === "loading") {
    return (
      <Shell groupId={groupId}>
        <p role="status" className="mt-2 text-body text-pm-secondary" data-testid="peer-loading">
          正在读取{groupName}的同组机场…
        </p>
      </Shell>
    );
  }
  if (state.status === "failed") {
    return (
      <Shell groupId={groupId}>
        <div role="alert" className="mt-2 rounded-tile border border-pm-danger-border bg-pm-danger-surface px-4 py-3" data-testid="peer-unavailable">
          <p className="text-body text-pm-danger">同城 / 区域机场暂时读不到。这不代表同组没有其他机场；上面的机场资料不受影响。</p>
          <SecondaryButton className="mt-3" onClick={retry}>
            <ArrowClockwise aria-hidden /> 重试
          </SecondaryButton>
        </div>
      </Shell>
    );
  }

  const peers = rankPeers(airport, state.value);
  const absent = codes.length - peers.length;
  return (
    <Shell groupId={groupId}>
      <p className="mt-1 text-meta text-pm-secondary" data-testid="peer-group-name">
        {groupName}
      </p>
      {peers.length === 0 ? (
        <p className="mt-2 text-body text-pm-secondary" data-testid="peer-empty">
          同组的其他机场目前都不在这个目录里，所以没有可显示的对照。这不代表它们不存在。
        </p>
      ) : (
        <ul className="mt-3 grid gap-3 @xl:grid-cols-2" data-testid="peer-list">
          {peers.map((peer) => (
            <li key={peer.airport.iataCode}>
              <PeerCard peer={peer} open={open} />
            </li>
          ))}
        </ul>
      )}
      <p className="mt-3 text-meta text-pm-secondary" data-testid="peer-note">
        距离是两个机场目录坐标之间的<strong className="font-semibold text-pm-ink">直线距离（非路程或行程时间）</strong>
        。同城 / 区域参考不代表存在直飞航线、可免费改签，也不代表地面交通实时可用。分组由人工维护，最近核对于 {reviewedAt}，
        只显示目录里收录的机场{absent > 0 ? `（同组另有 ${absent} 个机场不在当前目录，不显示）` : ""}。
      </p>
    </Shell>
  );
}

function Shell({ children, groupId }: { children: ReactNode; groupId?: string }) {
  return (
    <section className="pm-paper @container" aria-label="同城 / 区域机场" data-testid="peer-airports" data-group={groupId}>
      <h2 className="text-section font-medium text-pm-secondary">同城 / 区域机场</h2>
      {children}
    </section>
  );
}

function PeerCard({ peer, open }: { peer: Peer; open: (iata: string) => void }) {
  const { airport, km } = peer;
  return (
    <a
      href={routeUrl({ airport: airport.iataCode })}
      onClick={(event) => {
        // Keep the browser's own behaviour for new-tab clicks.
        if (event.defaultPrevented || event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
        event.preventDefault();
        open(airport.iataCode);
      }}
      data-testid="peer-card"
      data-peer-iata={airport.iataCode}
      className="pm-pressable flex h-full items-center gap-3 rounded-tile border border-pm-hairline bg-pm-canvas px-4 py-3 no-underline transition-colors hover:bg-pm-tonal"
    >
      <div className="min-w-0 flex-1">
        <div className="flex flex-wrap items-center gap-2">
          <Chip label={`${airport.iataCode} 的 IATA`}>{airport.iataCode}</Chip>
          <Chip label={`${airport.iataCode} 的 ICAO`}>{airport.icaoCode}</Chip>
        </div>
        <div className="mt-2 text-card-title font-semibold break-words text-pm-ink">{airport.name}</div>
        <div className="mt-0.5 text-meta text-pm-secondary">
          {airport.serviceCity || "服务城市未提供"} · {countryName(airport.countryCode)}
        </div>
        <div className="mt-1.5 text-body text-pm-ink" data-testid="peer-distance" data-km={km === null ? "unknown" : km.toFixed(1)}>
          {km === null ? (
            <span className="text-pm-secondary italic">直线距离未知（目录里的坐标不可用）</span>
          ) : (
            <>
              直线距离 <span className="num font-semibold">{formatKm(km)}</span>
            </>
          )}
        </div>
      </div>
      <CaretRight className="size-4 shrink-0 text-pm-slate" aria-hidden />
    </a>
  );
}
