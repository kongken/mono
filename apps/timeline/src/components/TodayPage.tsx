import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { Notebook, WarningCircle } from "@phosphor-icons/react";
import type { Entry } from "@kongken/api-client/bff/timeline/v1/timeline_pb";
import type { MediaInfo } from "@kongken/api-client/bff/timeline/v1/media_pb";
import { EntryCard } from "@/components/EntryCard.tsx";
import { Orb } from "@/components/Orb.tsx";
import { SegmentedPill } from "@/components/SegmentedPill.tsx";
import { WaveCard } from "@/components/WaveCard.tsx";
import { dayLabel, EMPTY_FILTERS, listRequest, weekdayLabel } from "@/lib/entries.ts";
import { describeError } from "@/lib/errors.ts";
import { greetingAt, RHYTHM_MAX_DAYS, RHYTHM_RANGES, rhythmDays, shiftDate, todayStatus, type RhythmRange } from "@/lib/rhythm.ts";
import { attachmentsOf, timeline } from "@/lib/rpc.ts";

const PAGE_SIZE = 100;
/** The most pages one read follows: 1000 records in 30 days is far beyond a journal, so beyond it the page says so. */
const MAX_PAGES = 10;

/**
 * Every record of the longest range, newest first: one list call per page of 100 over `[today - 29 days, today]`, the
 * same call the timeline makes. `partial` is true when the page limit was hit with more still waiting, which can only
 * leave the oldest days under-counted.
 */
async function readWindow(today: string): Promise<{ entries: Entry[]; partial: boolean }> {
  const request = listRequest({ ...EMPTY_FILTERS, fromDate: shiftDate(today, 1 - RHYTHM_MAX_DAYS), toDate: today }, false);
  const entries: Entry[] = [];
  let pageToken = "";
  for (let page = 0; page < MAX_PAGES; page += 1) {
    const response = await timeline.listEntries({ ...request, pageToken, pageSize: PAGE_SIZE });
    entries.push(...response.entries.filter((entry) => entry.deletedAt === undefined));
    pageToken = response.nextPageToken;
    if (pageToken === "") return { entries, partial: false };
  }
  return { entries, partial: true };
}

type TodayPageProps = {
  /** `YYYY-MM-DD` in the browser's calendar. */
  today: string;
  /** The app bumps this after every write, so the page reads its window again. */
  version: number;
  onEdit: (entry: Entry) => void;
  onDelete: (entry: Entry) => void;
  onNotice: (message: string) => void;
  onError: (message: string) => void;
};

/**
 * 今日: a greeting, the breathing orb with today's count, the 7 / 14 / 30 day pill, the 记录节律 wave, and the records
 * of the day the wave's marker is on (today to begin with). Everything is read from the records themselves: the one
 * window of the last 30 days feeds the orb, the wave and the list, and the pill only chooses how much of it the wave
 * shows. No demonstration controls, no numbers that are not somebody's record.
 */
export function TodayPage({ today, version, onEdit, onDelete, onNotice, onError }: TodayPageProps) {
  const [range, setRange] = useState<RhythmRange>(7);
  // The day under the marker, by date, so a change of range or a refresh keeps it when that day is still in view. Null
  // is today, whichever day that is by then: past midnight the marker moves on with it.
  const [picked, setPicked] = useState<string | null>(null);
  const [recent, setRecent] = useState<Entry[]>([]);
  const [partial, setPartial] = useState(false);
  // True while what was read is current. Until the first read has come back nothing is known, which is not the same as
  // an empty day; and a later read follows a write or a new day, so when it fails what was read before is out of date.
  const [loaded, setLoaded] = useState(false);
  const [failure, setFailure] = useState<{ message: string; reread: boolean } | null>(null);
  const [media, setMedia] = useState<Record<string, MediaInfo[]>>({});

  // Only the newest answer may land: a write that lands while a read is on its way starts a newer one.
  const sequence = useRef(0);
  const everLoaded = useRef(false);

  const load = useCallback(async () => {
    const mine = ++sequence.current;
    setFailure(null);
    try {
      const window = await readWindow(today);
      if (mine !== sequence.current) return;
      setRecent(window.entries);
      setPartial(window.partial);
      setLoaded(true);
      everLoaded.current = true;
    } catch (error) {
      if (mine !== sequence.current) return;
      setLoaded(false);
      setFailure({ message: describeError(error, "读取记录失败"), reread: everLoaded.current });
    }
  }, [today]);

  useEffect(() => {
    // A new day or a write means a new read: the failure is cleared now, before the first await.
    // oxlint-disable-next-line react/set-state-in-effect
    void load();
  }, [load, version]);

  const days = useMemo(() => rhythmDays(recent, today, range), [recent, today, range]);
  const found = days.findIndex((day) => day.date === (picked ?? today));
  const selectedIndex = found === -1 ? days.length - 1 : found;
  const selected = days[selectedIndex]!;
  const todayCount = days[days.length - 1]!.count;
  const status = todayStatus(todayCount);

  const dayEntries = useMemo(() => recent.filter((entry) => entry.date === selected.date), [recent, selected.date]);

  // The attachments of the records on screen, asked for again whenever the day or the records change. What was known
  // stays until the answer replaces it, so a refresh never blinks the attachments away; a failed read counts as "no
  // attachments" (the record is the page, the attachments hang off it).
  useEffect(() => {
    if (dayEntries.length === 0) return;
    let cancelled = false;
    void Promise.all(dayEntries.map(async (entry) => [entry.entryRef, await attachmentsOf(entry.entryRef)] as const)).then((listed) => {
      if (!cancelled) setMedia((current) => ({ ...current, ...Object.fromEntries(listed) }));
    });
    return () => {
      cancelled = true;
    };
  }, [dayEntries]);

  return (
    <div className="flex flex-col gap-5">
      <header className="flex flex-col pt-2">
        <p className="tabular text-[13px] leading-5 text-soft">
          {dayLabel(today)} {weekdayLabel(today)}
        </p>
        <h1 className="text-[30px] leading-9 font-bold tracking-tight text-ink">{greetingAt()}</h1>
      </header>

      {failure !== null && (
        <div className="flex items-center gap-3 rounded-2xl bg-danger-tint px-3.5 py-2.5 text-xs text-danger" role="alert">
          <WarningCircle size={14} className="shrink-0" />
          <span className="flex-1">
            {failure.message}
            {failure.reread && <span className="block">没能重新读取记录，已经保存的内容不受影响。</span>}
          </span>
          <button type="button" onClick={() => void load()} className="rounded-full bg-white/80 px-3 py-1 font-semibold text-danger">
            重试
          </button>
        </div>
      )}

      {!loaded && failure === null && <p className="px-1 text-sm text-soft">正在读取记录…</p>}

      {loaded && (
        <>
          <section aria-label="今日状态" className="flex items-center gap-7 px-1 py-5">
            <Orb count={todayCount} tone={status.tone} />
            <div className="min-w-0">
              <h2 className="text-xl leading-7 font-bold text-ink">{status.headline}</h2>
              <p className="mt-1 text-sm leading-[22px] text-soft">{status.hint}</p>
            </div>
          </section>

          <WaveCard days={days} selectedIndex={selectedIndex} onSelect={(index) => setPicked(days[index]!.today ? null : days[index]!.date)} />

          <SegmentedPill
            label="节律范围"
            options={RHYTHM_RANGES.map((value) => ({ value, label: `${value} 天` }))}
            value={range}
            onChange={setRange}
          />

          {partial && (
            <p className="px-1 text-xs leading-5 text-faint">最近 {RHYTHM_MAX_DAYS} 天的记录很多，只统计了最新的 {MAX_PAGES * PAGE_SIZE} 条，较早的几天可能没有数完。</p>
          )}

          <section aria-label="当天的记录" className="flex flex-col gap-3.5">
            <div className="flex items-baseline justify-between gap-3 px-1">
              <h2 className="text-base leading-6 font-bold text-ink">{selected.today ? "今天的记录" : `${selected.label} ${selected.weekday}`}</h2>
              <span className="tabular text-xs text-soft">{selected.count} 条</span>
            </div>

            {dayEntries.length === 0 && (
              <div className="surface flex items-center gap-3.5 px-5 py-6">
                <span className="grid size-10 shrink-0 place-items-center rounded-full bg-forest-tint text-forest">
                  <Notebook size={20} />
                </span>
                <p className="text-sm leading-[22px] text-soft">{selected.today ? "今天还没有记录。想记的时候点「记一笔」就好。" : "这一天没有记录。"}</p>
              </div>
            )}

            {dayEntries.map((entry) => (
              <EntryCard
                key={entry.entryRef}
                entry={entry}
                inlineTime
                headingLevel="h3"
                onEdit={onEdit}
                onDelete={onDelete}
                media={media[entry.entryRef]}
                onMediaDeleted={(mediaRef) => {
                  setMedia((current) => ({ ...current, [entry.entryRef]: (current[entry.entryRef] ?? []).filter((item) => item.mediaRef !== mediaRef) }));
                  onNotice("附件已删除，存储空间会在后台回收。");
                }}
                onMediaError={onError}
              />
            ))}
          </section>
        </>
      )}
    </div>
  );
}
