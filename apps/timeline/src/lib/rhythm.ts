import type { Entry } from "@kongken/api-client/bff/timeline/v1/timeline_pb";
import { dayLabel, weekdayLabel } from "./entries.ts";

/**
 * The Today page's vocabulary, kept free of React and of the network like `entries.ts`: how the days of a range are
 * counted, how a count becomes a status and a greeting, and the geometry of the liquid wave band. Everything the
 * page draws comes from the records themselves (one slot per calendar day, the number of records on it), so each
 * rule here can be asserted by a plain Node test and nothing on the page is invented.
 */

/** The ranges the three-state pill offers, in days; every range ends today. */
export const RHYTHM_RANGES = [7, 14, 30] as const;
export type RhythmRange = (typeof RHYTHM_RANGES)[number];

/** The longest range: the page reads this many days once and the pill only slices them. */
export const RHYTHM_MAX_DAYS: number = Math.max(...RHYTHM_RANGES);

const DATE_RE = /^(\d{4})-(\d{2})-(\d{2})$/;
const DAY_MS = 86_400_000;

const pad = (value: number) => String(value).padStart(2, "0");

/**
 * `YYYY-MM-DD` moved by whole calendar days. The arithmetic runs in UTC so a daylight-saving change in the
 * browser's zone can never shift a day; anything that is not a date comes back unchanged.
 */
export function shiftDate(date: string, days: number): string {
  const match = DATE_RE.exec(date);
  if (match === null) return date;
  const moved = new Date(Date.UTC(Number(match[1]), Number(match[2]) - 1, Number(match[3])) + days * DAY_MS);
  return `${moved.getUTCFullYear()}-${pad(moved.getUTCMonth() + 1)}-${pad(moved.getUTCDate())}`;
}

/** `12/8`: the short axis label under the wave. */
export function shortDate(date: string): string {
  const match = DATE_RE.exec(date);
  return match === null ? date : `${Number(match[2])}/${Number(match[3])}`;
}

export type RhythmDay = {
  /** `YYYY-MM-DD`. */
  date: string;
  /** How many records sit on this day. */
  count: number;
  label: string;
  weekday: string;
  today: boolean;
};

/**
 * One slot per calendar day, oldest first and ending on `today`, each with the number of records dated that day. A
 * day without records is a zero, not a gap, so the wave has a value to rest on; records dated outside the range are
 * not counted.
 */
export function rhythmDays(entries: ReadonlyArray<Pick<Entry, "date">>, today: string, days: number): RhythmDay[] {
  const counts = new Map<string, number>();
  for (const entry of entries) counts.set(entry.date, (counts.get(entry.date) ?? 0) + 1);
  return Array.from({ length: days }, (_unused, index) => {
    const date = shiftDate(today, index - (days - 1));
    return { date, count: counts.get(date) ?? 0, label: dayLabel(date), weekday: weekdayLabel(date), today: date === today };
  });
}

export type RhythmSummary = {
  total: number;
  /** Days of the range with at least one record. */
  activeDays: number;
  /** Records per day over the whole range, one decimal. */
  perDay: number;
  /** The day with the most records (the latest one on a tie); null when the range is empty. */
  busiest: RhythmDay | null;
};

export function summarize(days: readonly RhythmDay[]): RhythmSummary {
  let total = 0;
  let activeDays = 0;
  let busiest: RhythmDay | null = null;
  for (const day of days) {
    total += day.count;
    if (day.count > 0) activeDays += 1;
    if (day.count > 0 && (busiest === null || day.count >= busiest.count)) busiest = day;
  }
  return { total, activeDays, perDay: days.length === 0 ? 0 : Math.round((total / days.length) * 10) / 10, busiest };
}

/** The sentence a day gets read out as: the slider's value text and the readout above the wave. */
export function describeDay(day: RhythmDay): string {
  const when = `${day.label} ${day.weekday}`;
  return day.count === 0 ? `${when}，没有记录` : `${when}，${day.count} 条记录`;
}

/** The greeting for an hour of the day (0–23): the page's one-word title. */
export function greeting(hour: number): string {
  if (hour >= 5 && hour < 11) return "早上好";
  if (hour >= 11 && hour < 13) return "中午好";
  if (hour >= 13 && hour < 18) return "下午好";
  if (hour >= 18 && hour < 23) return "晚上好";
  return "夜深了";
}

/** The greeting for the browser's clock (or the one given): what the page reads on a render. */
export function greetingAt(clock: Date = new Date()): string {
  return greeting(clock.getHours());
}

/** How full the breathing orb is: 0 records is a quiet pale ball, a few a calm green one, many a deeper one. */
export type OrbTone = "rest" | "calm" | "full";

/**
 * What today's count says, in words that never ask for anything: an empty day is not a missed one, so the copy
 * for it is an invitation and nothing like a streak or a reminder.
 */
export function todayStatus(count: number): { tone: OrbTone; headline: string; hint: string } {
  if (count <= 0) return { tone: "rest", headline: "今天还没有记录", hint: "想记的时候再来，不着急。" };
  if (count < 4) return { tone: "calm", headline: `今天记下了 ${count} 件事`, hint: "慢慢来，刚刚好。" };
  return { tone: "full", headline: `今天记下了 ${count} 件事`, hint: "充实的一天，值得留个纪念。" };
}

/** The drawing box of the wave: `width` × `height` user units, `padX` on both sides, the curve between `top` and `bottom`. */
export type WaveBox = { width: number; height: number; padX: number; top: number; bottom: number };

export type WavePoint = { x: number; y: number };

/** The value that touches the top of the box: never less than 3, so a day with one record is a ripple and not a wall. */
export function waveCeiling(...series: ReadonlyArray<readonly number[]>): number {
  return Math.max(3, ...series.flat());
}

/** One point per value, spread evenly from side to side; zero rests on the floor and `ceiling` touches `top`. */
export function wavePoints(values: readonly number[], box: WaveBox, ceiling: number): WavePoint[] {
  const floor = box.height - box.bottom;
  const rise = floor - box.top;
  const step = values.length > 1 ? (box.width - box.padX * 2) / (values.length - 1) : 0;
  return values.map((value, index) => ({
    x: box.padX + step * index,
    y: floor - (Math.min(Math.max(value, 0), ceiling) / ceiling) * rise,
  }));
}

/** Which value an x position (in the box's own units) is nearest to; the pointer and the marker agree through this. */
export function indexAt(x: number, box: WaveBox, count: number): number {
  if (count <= 1) return 0;
  const step = (box.width - box.padX * 2) / (count - 1);
  return Math.min(count - 1, Math.max(0, Math.round((x - box.padX) / step)));
}

/** A moving average, `radius` values to each side: the broad, slow swell behind the day-by-day wave. */
export function smoothed(values: readonly number[], radius = 2): number[] {
  return values.map((_value, index) => {
    const from = Math.max(0, index - radius);
    const to = Math.min(values.length - 1, index + radius);
    let sum = 0;
    for (let at = from; at <= to; at += 1) sum += values[at]!;
    return sum / (to - from + 1);
  });
}

const round = (value: number) => Math.round(value * 100) / 100;

/**
 * Slopes for a monotone cubic through the points (Fritsch–Butland): where the data turns, the curve is level, and
 * between two points it never goes beyond either of them. So the wave is round and soft but cannot dip below the
 * floor or climb past a day's own value the way a plain spline overshoots.
 */
function slopes(points: readonly WavePoint[]): number[] {
  const count = points.length;
  const widths: number[] = [];
  const secants: number[] = [];
  for (let at = 0; at < count - 1; at += 1) {
    widths.push(points[at + 1]!.x - points[at]!.x);
    secants.push((points[at + 1]!.y - points[at]!.y) / widths[at]!);
  }
  const out: number[] = new Array<number>(count);
  out[0] = secants[0]!;
  out[count - 1] = secants[count - 2]!;
  for (let at = 1; at < count - 1; at += 1) {
    const before = secants[at - 1]!;
    const after = secants[at]!;
    if (before * after <= 0) {
      out[at] = 0;
      continue;
    }
    const left = widths[at - 1]!;
    const right = widths[at]!;
    out[at] = (3 * (left + right)) / ((2 * right + left) / before + (right + 2 * left) / after);
  }
  return out;
}

/** The wave's outline as one SVG path of cubic Béziers; empty for no points and a lone point for one. */
export function curvePath(points: readonly WavePoint[]): string {
  const first = points[0];
  if (first === undefined) return "";
  let path = `M${round(first.x)} ${round(first.y)}`;
  if (points.length === 1) return path;
  const tangent = slopes(points);
  for (let at = 0; at < points.length - 1; at += 1) {
    const from = points[at]!;
    const to = points[at + 1]!;
    const third = (to.x - from.x) / 3;
    path += `C${round(from.x + third)} ${round(from.y + tangent[at]! * third)} ${round(to.x - third)} ${round(to.y - tangent[at + 1]! * third)} ${round(to.x)} ${round(to.y)}`;
  }
  return path;
}

/** The same outline closed down to the floor, for the translucent fill of a layer. */
export function areaPath(points: readonly WavePoint[], floor: number): string {
  const first = points[0];
  const last = points[points.length - 1];
  if (first === undefined || last === undefined) return "";
  return `${curvePath(points)}L${round(last.x)} ${round(floor)}L${round(first.x)} ${round(floor)}Z`;
}
