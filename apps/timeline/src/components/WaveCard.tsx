import { useMemo, useRef, type KeyboardEvent, type PointerEvent } from "react";
import {
  areaPath,
  curvePath,
  describeDay,
  indexAt,
  shortDate,
  smoothed,
  summarize,
  waveCeiling,
  wavePoints,
  type RhythmDay,
  type WaveBox,
} from "@/lib/rhythm.ts";

/** The wave's drawing box: 320 × 140 user units that scale to the card's width. */
const BOX: WaveBox = { width: 320, height: 140, padX: 12, top: 22, bottom: 18 };
const FLOOR = BOX.height - BOX.bottom;
/** How far (in CSS pixels) a finger may wander and still be a tap; past it, the direction says what it is doing. */
const TAP_SLOP = 8;

type WaveCardProps = {
  /** One slot per day of the range, oldest first, ending today. */
  days: RhythmDay[];
  selectedIndex: number;
  onSelect: (index: number) => void;
};

/**
 * 记录节律: the liquid wave band. The number of records on each day of the range is drawn as a soft curve — a broad
 * moving-average swell behind (12% green), the day-by-day wave in front (25% green with a 1.5px line) — and the live
 * marker sits on the selected day, today to begin with. Press or drag along the band, or use the arrow keys, to
 * move the marker along the curve; the readout above and the day's records below follow it. The band is a slider,
 * so it is also reachable and readable without a pointer. A finger that lands on it may only be scrolling the page, so
 * for touch the marker waits for a tap or a sideways drag.
 */
export function WaveCard({ days, selectedIndex, onSelect }: WaveCardProps) {
  const band = useRef<HTMLDivElement>(null);
  const press = useRef<{ x: number; y: number; dragging: boolean } | null>(null);
  const selected = days[selectedIndex] ?? days[days.length - 1];
  const summary = useMemo(() => summarize(days), [days]);
  const wave = useMemo(() => {
    const counts = days.map((day) => day.count);
    const swell = smoothed(counts, 2);
    const ceiling = waveCeiling(counts);
    const front = wavePoints(counts, BOX, ceiling);
    const back = wavePoints(swell, BOX, ceiling);
    return { front, frontLine: curvePath(front), frontArea: areaPath(front, FLOOR), backArea: areaPath(back, FLOOR) };
  }, [days]);

  if (selected === undefined) return null;
  const marker = wave.front[selectedIndex] ?? wave.front[wave.front.length - 1];
  const middle = days[Math.floor((days.length - 1) / 2)];

  const pick = (clientX: number) => {
    const rect = band.current?.getBoundingClientRect();
    if (rect === undefined || rect.width === 0) return;
    onSelect(indexAt(((clientX - rect.left) / rect.width) * BOX.width, BOX, days.length));
  };

  const onPointerDown = (event: PointerEvent<HTMLDivElement>) => {
    event.currentTarget.setPointerCapture(event.pointerId);
    const dragging = event.pointerType === "mouse";
    press.current = { x: event.clientX, y: event.clientY, dragging };
    if (dragging) pick(event.clientX);
  };

  const onPointerMove = (event: PointerEvent<HTMLDivElement>) => {
    const from = press.current;
    if (from === null) return;
    if (!from.dragging) {
      const across = Math.abs(event.clientX - from.x);
      if (across <= TAP_SLOP || across <= Math.abs(event.clientY - from.y)) return;
      from.dragging = true;
    }
    pick(event.clientX);
  };

  const onPointerUp = (event: PointerEvent<HTMLDivElement>) => {
    const from = press.current;
    press.current = null;
    if (from === null || from.dragging) return;
    if (Math.hypot(event.clientX - from.x, event.clientY - from.y) <= TAP_SLOP) pick(event.clientX);
  };

  // The browser took the gesture over to scroll the page (`touch-pan-y`): the marker stays where it was.
  const onPointerCancel = () => {
    press.current = null;
  };

  const onKeyDown = (event: KeyboardEvent<HTMLDivElement>) => {
    const jump: Record<string, number> = { ArrowLeft: -1, ArrowDown: -1, ArrowRight: 1, ArrowUp: 1, PageDown: -7, PageUp: 7 };
    let next = selectedIndex + (jump[event.key] ?? 0);
    if (event.key === "Home") next = 0;
    else if (event.key === "End") next = days.length - 1;
    else if (jump[event.key] === undefined) return;
    event.preventDefault();
    onSelect(Math.min(days.length - 1, Math.max(0, next)));
  };

  return (
    <section aria-label="记录节律" className="surface flex flex-col gap-3.5 p-5">
      <div className="flex items-start justify-between gap-3">
        <div className="min-w-0">
          <h2 className="text-base leading-6 font-bold text-ink">记录节律</h2>
          <p className="text-xs leading-5 text-soft">近 {days.length} 天，每天记下的条数</p>
        </div>
        <div className="shrink-0 text-right">
          <p className="tabular text-[28px] leading-8 font-bold text-ink">
            {selected.count}
            <span className="ml-0.5 text-xs font-medium text-soft">条</span>
          </p>
          <p className="tabular text-xs leading-5 text-soft">{selected.today ? "今天" : `${selected.label} ${selected.weekday}`}</p>
        </div>
      </div>

      <div
        ref={band}
        role="slider"
        tabIndex={0}
        aria-label="记录节律：选择要查看的日期"
        aria-orientation="horizontal"
        aria-valuemin={0}
        aria-valuemax={days.length - 1}
        aria-valuenow={selectedIndex}
        aria-valuetext={describeDay(selected)}
        onKeyDown={onKeyDown}
        onPointerDown={onPointerDown}
        onPointerMove={onPointerMove}
        onPointerUp={onPointerUp}
        onPointerCancel={onPointerCancel}
        className="relative cursor-pointer touch-pan-y rounded-field select-none"
      >
        <svg viewBox={`0 0 ${BOX.width} ${BOX.height}`} className="block h-auto w-full overflow-visible" aria-hidden="true" focusable="false">
          <line x1={BOX.padX} x2={BOX.width - BOX.padX} y1={FLOOR} y2={FLOOR} stroke="#e5e0d6" strokeWidth="1" />
          <path d={wave.backArea} fill="#0e6b4e" fillOpacity="0.12" />
          <path d={wave.frontArea} fill="#0e6b4e" fillOpacity="0.25" />
          <path d={wave.frontLine} fill="none" stroke="#0e6b4e" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round" />
          {marker !== undefined && (
            <g className="wave-marker" style={{ transform: `translate(${marker.x}px, ${marker.y}px)` }}>
              <line x1="0" x2="0" y1="7" y2={Math.max(7, FLOOR - marker.y)} stroke="#e5e0d6" strokeWidth="1" strokeDasharray="3 3" />
              <circle className="wave-pulse" r="10" fill="#f97316" />
              <circle r="5.5" fill="#f97316" stroke="#ffffff" strokeWidth="3" />
            </g>
          )}
        </svg>
        {summary.total === 0 && <p className="pointer-events-none absolute inset-x-0 top-[34%] text-center text-xs text-soft">这段时间还没有记录</p>}
      </div>

      <div className="tabular flex justify-between px-[3%] text-[11px] leading-4 text-faint" aria-hidden="true">
        <span>{shortDate(days[0]!.date)}</span>
        <span>{middle === undefined ? "" : shortDate(middle.date)}</span>
        <span>今天</span>
      </div>

      <dl className="grid grid-cols-3 gap-2 border-t border-line pt-3.5 text-center">
        <Stat label="记录" value={String(summary.total)} unit="条" />
        <Stat label="有记录的天数" value={String(summary.activeDays)} unit="天" />
        <Stat label="平均每天" value={summary.perDay.toFixed(1)} unit="条" />
      </dl>
    </section>
  );
}

function Stat({ label, value, unit }: { label: string; value: string; unit: string }) {
  return (
    <div className="flex flex-col-reverse gap-0.5">
      <dt className="text-[11px] leading-4 text-soft">{label}</dt>
      <dd className="tabular text-lg leading-6 font-bold text-ink">
        {value}
        <span className="ml-0.5 text-[11px] font-medium text-soft">{unit}</span>
      </dd>
    </div>
  );
}
