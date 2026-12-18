import type { Entry } from "@kongken/api-client/bff/timeline/v1/timeline_pb";
import type { MediaInfo } from "@kongken/api-client/bff/timeline/v1/media_pb";
import { ClockCounterClockwise } from "@phosphor-icons/react";
import { EntryCard } from "@/components/EntryCard.tsx";
import { clockLabel, type MonthGroup } from "@/lib/entries.ts";

type TimelineProps = {
  months: MonthGroup[];
  empty: boolean;
  emptyTitle?: string;
  emptyHint?: string;
  loadingMore?: boolean;
  canLoadMore?: boolean;
  onLoadMore?: () => void;
  onDelete?: (entry: Entry) => void;
  onEdit?: (entry: Entry) => void;
  onRestore?: (entry: Entry) => void;
  media?: Record<string, MediaInfo[]>;
  onMediaDeleted?: (entryRef: string, mediaRef: string) => void;
  onMediaError?: (message: string) => void;
};

/**
 * The stream itself, hung on one fine vertical axis: a month pill with its rule, a day heading (with 今天 on today),
 * then that day's records as time · node · card rows. Groups follow the order the server returned, so nothing is
 * re-sorted here. From 640px up the clock time sits in its own column left of the axis; below that the time moves into
 * the card and the axis hangs on the left edge.
 */
export function Timeline({
  months,
  empty,
  emptyTitle = "时间线还是空的",
  emptyHint = "写下第一件已经发生的小事，它就会在这里落位。",
  loadingMore = false,
  canLoadMore = false,
  onLoadMore,
  onDelete,
  onEdit,
  onRestore,
  media = {},
  onMediaDeleted,
  onMediaError,
}: TimelineProps) {
  if (empty) {
    return (
      <div className="surface px-8 py-14 text-center">
        <span className="mx-auto grid size-12 place-items-center rounded-full bg-forest-tint text-forest">
          <ClockCounterClockwise size={22} />
        </span>
        <p className="mt-3.5 text-base font-semibold text-ink">{emptyTitle}</p>
        <p className="mt-1 text-sm text-soft">{emptyHint}</p>
      </div>
    );
  }

  return (
    <div className="relative flex flex-col gap-6 pb-4">
      {/* The continuous axis. Behind the headings, which carry their own background. */}
      <div aria-hidden="true" className="absolute top-6 bottom-14 left-[13.25px] z-0 w-[1.5px] bg-line sm:left-[101.25px]" />

      {months.map((month) => (
        <section key={`${month.key}-${month.days[0]?.date ?? ""}`} aria-label={month.label} className="relative z-10 flex flex-col gap-3.5">
          <div className="flex items-center gap-3">
            <h2 className="rounded-full bg-forest-tint px-3.5 py-1 text-base leading-6 font-bold text-forest">{month.label}</h2>
            <span className="h-px flex-1 bg-line" />
          </div>

          {month.days.map((day) => (
            <div key={day.date} className="flex flex-col gap-3.5">
              <div className="flex items-center gap-2 pl-1">
                <h3 className="tabular rounded-full bg-canvas py-0.5 pr-2 text-sm leading-5 font-semibold text-ink">
                  {day.label} {day.weekday}
                </h3>
                {day.today && <span className="rounded-full bg-forest px-2 text-[11px] leading-5 font-semibold text-white">今天</span>}
              </div>
              {day.entries.map((entry) => (
                <AxisRow
                  key={entry.entryRef}
                  entry={entry}
                  onDelete={onDelete}
                  onEdit={onEdit}
                  onRestore={onRestore}
                  media={media[entry.entryRef]}
                  onMediaDeleted={(mediaRef) => onMediaDeleted?.(entry.entryRef, mediaRef)}
                  onMediaError={onMediaError}
                />
              ))}
            </div>
          ))}
        </section>
      ))}

      {canLoadMore && onLoadMore !== undefined && (
        <div className="relative z-10 flex justify-center">
          <button
            type="button"
            onClick={onLoadMore}
            disabled={loadingMore}
            className="flex items-center gap-1.5 rounded-full border border-line bg-white px-5 py-2.5 text-[13px] leading-5 font-semibold text-ink transition-colors hover:bg-forest-tint disabled:opacity-60"
          >
            <ClockCounterClockwise size={18} />
            {loadingMore ? "正在加载…" : "加载更多记录"}
          </button>
        </div>
      )}
    </div>
  );
}

type AxisRowProps = {
  entry: Entry;
  onDelete?: (entry: Entry) => void;
  onEdit?: (entry: Entry) => void;
  onRestore?: (entry: Entry) => void;
  media?: MediaInfo[];
  onMediaDeleted?: (mediaRef: string) => void;
  onMediaError?: (message: string) => void;
};

/**
 * One row of the stream: the clock time (or 未指定) right-aligned left of the axis, the node on the axis — a hollow
 * green ring when the record has a time, a small muted dot when it does not — and the record's card.
 */
function AxisRow({ entry, ...card }: AxisRowProps) {
  const timed = entry.time !== "";
  return (
    <div className="flex items-start gap-4">
      <div className="tabular hidden w-[72px] shrink-0 pt-[18px] text-right text-[13px] leading-5 font-medium text-soft sm:block">
        {timed ? clockLabel(entry.time) : <span className="text-xs font-normal text-faint italic">未指定</span>}
      </div>

      <div aria-hidden="true" className="flex w-7 shrink-0 justify-center pt-[23px]">
        {timed ? <span className="size-2.5 rounded-full bg-canvas ring-2 ring-forest" /> : <span className="mt-px size-2 rounded-full bg-line" />}
      </div>

      <EntryCard entry={entry} {...card} />
    </div>
  );
}
