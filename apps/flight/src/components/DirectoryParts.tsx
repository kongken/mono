import { CaretRight } from "@phosphor-icons/react";
import { isClosed, hasCodes, typeLabel, type DirectoryAirport } from "@/lib/directory";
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

/** One record in a result list; a real link to its detail page, which keeps the browser's own new-tab behaviour. */
export function DirectoryCard({ airport, open }: { airport: DirectoryAirport; open: (sourceId: string) => void }) {
  const closed = isClosed(airport);
  const place = [airport.municipality || "服务城市未提供", airport.countryName ? `${airport.countryName}（${airport.isoCountry}）` : airport.isoCountry || "国家未提供"].join(" · ");
  return (
    <a
      href={routeUrl({ view: "directory", directory: { dir: airport.sourceId, filters: { scope: "passenger", q: "", country: "", region: "", type: "", code: "", field: "any" } } })}
      onClick={(event) => {
        if (event.defaultPrevented || event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
        event.preventDefault();
        open(airport.sourceId);
      }}
      data-testid="directory-card"
      data-source-id={airport.sourceId}
      data-closed={closed ? "true" : undefined}
      className={`pm-paper pm-pressable flex items-center gap-3 no-underline transition-colors hover:bg-pm-tonal ${closed ? "border-pm-danger-border" : ""}`}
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
  );
}
