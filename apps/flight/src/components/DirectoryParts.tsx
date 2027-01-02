import { CaretRight } from "@phosphor-icons/react";
import type { MouseEvent } from "react";
import { EMPTY_FILTERS, isClosed, hasCodes, typeLabel, type DirectoryAirport } from "@/lib/directory";
import { routeUrl } from "@/lib/route";
import { Chip } from "./parts";

/** The record's type. A closed airport is never mistaken for an operating one: its badge is the danger tone. */
export function TypeBadge({ airport }: { airport: DirectoryAirport }) {
  const closed = isClosed(airport);
  return (
    <span
      data-testid="type-badge"
      data-type={airport.type}
      className={`inline-flex h-7 items-center rounded-chip border px-2.5 text-meta font-semibold ${
        closed ? "border-pm-danger-border bg-pm-danger-surface text-pm-danger" : "border-pm-hairline bg-pm-surface text-pm-secondary"
      }`}
    >
      {typeLabel(airport.type)}
    </span>
  );
}

/** IATA and ICAO codes when the record has them. A record without either says so instead of showing blanks. */
export function CodeChips({ airport }: { airport: DirectoryAirport }) {
  if (!hasCodes(airport)) {
    return (
      <span data-testid="no-codes" className="inline-flex h-7 items-center rounded-chip border border-dashed border-pm-outline px-2.5 text-meta text-pm-secondary">
        无 IATA / ICAO 代码
      </span>
    );
  }
  return (
    <>
      {airport.iataCode ? <Chip label="IATA 代码">{airport.iataCode}</Chip> : null}
      {airport.icaoCode ? <Chip label="ICAO 代码">{airport.icaoCode}</Chip> : null}
    </>
  );
}

/** What the pilot page holds beyond the directory's own facts, worded for the build that will show it. */
export function pilotEntryWords(): string {
  // The map is a build-time switch (VITE_FLIGHT_MAP_STYLE_URL): a build without it must not promise a map.
  return __FLIGHT_MAP_STYLE_URL__ === ""
    ? "已核对的时区与当地时间、同城 / 区域机场、官方出港板"
    : "已核对的时区与当地时间、地图、同城 / 区域机场、官方出港板";
}

/** Opens inside the app on a plain click; a modified click keeps the browser's own behaviour (a new tab). */
function openInApp(event: MouseEvent, open: () => void) {
  if (event.defaultPrevented || event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
  event.preventDefault();
  open();
}

/**
 * The pilot page's own entry (`/?airport=<IATA>`) for a directory record the 20-station pilot also holds, matched by
 * source id (see lib/pilot-link.ts) — never by name or a shared code. It is a real link that a plain click opens
 * inside the app, so that page's "返回搜索" leads back to these results, and it is always a *sibling* of the card's own
 * link, never an `<a>` inside an `<a>`.
 */
export function PilotDetailLink({ iataCode, open }: { iataCode: string; open: (iata: string) => void }) {
  return (
    <a
      href={routeUrl({ airport: iataCode })}
      onClick={(event) => openInApp(event, () => open(iataCode))}
      data-testid="pilot-detail-link"
      className="inline-flex min-h-11 items-center rounded-(--pm-radius-button) text-body font-semibold text-pm-slate underline underline-offset-4 hover:text-pm-slate-deep"
    >
      试点详细页（{iataCode}）
    </a>
  );
}

/**
 * One record in a result list: a plain container with two sibling links — the directory record itself, and, when the
 * pilot holds the same airport, its pilot page. The card is never one `<a>` wrapping the other, so both keep the
 * browser's own new-tab behaviour and neither loses its accessible name.
 */
export function DirectoryCard({
  airport,
  open,
  openPilot,
  pilotIata,
}: {
  airport: DirectoryAirport;
  open: (sourceId: string) => void;
  openPilot: (iata: string) => void;
  pilotIata?: string;
}) {
  const closed = isClosed(airport);
  const place = [airport.municipality || "服务城市未提供", airport.countryName ? `${airport.countryName}（${airport.isoCountry}）` : airport.isoCountry || "国家未提供"].join(" · ");
  const href = routeUrl({ directory: { dir: airport.sourceId, filters: EMPTY_FILTERS } });
  return (
    <div
      data-testid="directory-card"
      data-source-id={airport.sourceId}
      data-closed={closed ? "true" : undefined}
      className={`pm-paper h-full transition-colors hover:bg-pm-tonal ${closed ? "border-pm-danger-border" : ""}`}
    >
      <a
        href={href}
        onClick={(event) => openInApp(event, () => open(airport.sourceId))}
        className="pm-pressable flex items-center gap-3 no-underline"
      >
        <div className="min-w-0 flex-1">
          <div className="flex flex-wrap items-center gap-2">
            <TypeBadge airport={airport} />
            <CodeChips airport={airport} />
          </div>
          <div className="mt-2.5 text-card-title font-semibold break-words text-pm-ink">{airport.name}</div>
          <div className="mt-0.5 text-meta break-words text-pm-secondary">{place}</div>
          {!airport.inDefaultScope ? (
            <div className="mt-1 text-meta text-pm-secondary" data-testid="outside-default">
              不在默认民航范围内
            </div>
          ) : null}
        </div>
        <CaretRight className="size-4 shrink-0 text-pm-slate" aria-hidden />
      </a>
      {pilotIata ? (
        <div className="mt-2 flex flex-wrap items-center gap-x-2 gap-y-1 border-t border-pm-hairline pt-2" data-testid="pilot-detail-entry">
          <PilotDetailLink iataCode={pilotIata} open={openPilot} />
          <span className="text-meta text-pm-secondary">：{pilotEntryWords()}</span>
        </div>
      ) : null}
    </div>
  );
}
