import assert from "node:assert/strict";
import test from "node:test";
import {
  RHYTHM_MAX_DAYS,
  RHYTHM_RANGES,
  areaPath,
  curvePath,
  describeDay,
  greeting,
  greetingAt,
  indexAt,
  rhythmDays,
  shiftDate,
  shortDate,
  smoothed,
  summarize,
  todayStatus,
  waveCeiling,
  wavePoints,
  type WaveBox,
} from "./rhythm.ts";

const on = (date: string) => ({ date });
const box: WaveBox = { width: 320, height: 140, padX: 10, top: 20, bottom: 16 };

test("the pill offers 7, 14 and 30 days and the page reads the longest once", () => {
  assert.deepEqual([...RHYTHM_RANGES], [7, 14, 30]);
  assert.equal(RHYTHM_MAX_DAYS, 30);
});

test("a date moves by calendar days across month, year and leap boundaries", () => {
  assert.equal(shiftDate("2026-12-08", -7), "2026-12-01");
  assert.equal(shiftDate("2026-12-08", -8), "2026-11-30");
  assert.equal(shiftDate("2026-01-01", -1), "2025-12-31");
  assert.equal(shiftDate("2028-03-01", -1), "2028-02-29");
  assert.equal(shiftDate("2026-12-31", 1), "2027-01-01");
  assert.equal(shiftDate("2026-03-08", 0), "2026-03-08");
  // Around a daylight-saving switch the day count is still whole days.
  assert.equal(shiftDate("2026-03-09", -1), "2026-03-08");
  assert.equal(shiftDate("not a date", 3), "not a date");
});

test("the axis label is month/day without padding", () => {
  assert.equal(shortDate("2026-12-08"), "12/8");
  assert.equal(shortDate("2026-01-30"), "1/30");
  assert.equal(shortDate("oops"), "oops");
});

test("a range has one slot per day, oldest first, ending today, with zeros for quiet days", () => {
  const days = rhythmDays([on("2026-12-08"), on("2026-12-08"), on("2026-12-06"), on("2026-11-01"), on("2026-12-09")], "2026-12-08", 7);
  assert.equal(days.length, 7);
  assert.deepEqual(
    days.map((day) => day.date),
    ["2026-12-02", "2026-12-03", "2026-12-04", "2026-12-05", "2026-12-06", "2026-12-07", "2026-12-08"],
  );
  assert.deepEqual(
    days.map((day) => day.count),
    [0, 0, 0, 0, 1, 0, 2],
  );
  assert.deepEqual(
    days.map((day) => day.today),
    [false, false, false, false, false, false, true],
  );
  assert.equal(days[6]?.label, "12 月 8 日");
  assert.equal(days[6]?.weekday, "星期二");
  // Records outside the range, before or after it, are not counted.
  assert.equal(
    days.reduce((sum, day) => sum + day.count, 0),
    3,
  );
});

test("a longer range keeps the same last days", () => {
  const entries = [on("2026-12-08"), on("2026-11-20")];
  const week = rhythmDays(entries, "2026-12-08", 7);
  const month = rhythmDays(entries, "2026-12-08", 30);
  assert.equal(month.length, 30);
  assert.deepEqual(month.slice(-7), week);
  assert.equal(month.find((day) => day.date === "2026-11-20")?.count, 1);
  assert.equal(month[0]?.date, "2026-11-09");
});

test("the summary counts records, active days and the average, and names the busiest day", () => {
  const days = rhythmDays([on("2026-12-08"), on("2026-12-08"), on("2026-12-08"), on("2026-12-05"), on("2026-12-04"), on("2026-12-04"), on("2026-12-04")], "2026-12-08", 7);
  const summary = summarize(days);
  assert.equal(summary.total, 7);
  assert.equal(summary.activeDays, 3);
  assert.equal(summary.perDay, 1);
  // Two days tie at 3; the later one is reported.
  assert.equal(summary.busiest?.date, "2026-12-08");

  const quiet = summarize(rhythmDays([], "2026-12-08", 14));
  assert.deepEqual({ total: quiet.total, activeDays: quiet.activeDays, perDay: quiet.perDay, busiest: quiet.busiest }, { total: 0, activeDays: 0, perDay: 0, busiest: null });
  assert.equal(summarize(rhythmDays([on("2026-12-08")], "2026-12-08", 14)).perDay, 0.1);
  assert.deepEqual(summarize([]), { total: 0, activeDays: 0, perDay: 0, busiest: null });
});

test("a day is read out with its date, weekday and count", () => {
  const [day] = rhythmDays([on("2026-12-08"), on("2026-12-08")], "2026-12-08", 1);
  assert.equal(day && describeDay(day), "12 月 8 日 星期二，2 条记录");
  const [quiet] = rhythmDays([], "2026-12-08", 1);
  assert.equal(quiet && describeDay(quiet), "12 月 8 日 星期二，没有记录");
});

test("the greeting follows the hour", () => {
  assert.equal(greeting(5), "早上好");
  assert.equal(greeting(10), "早上好");
  assert.equal(greeting(11), "中午好");
  assert.equal(greeting(12), "中午好");
  assert.equal(greeting(13), "下午好");
  assert.equal(greeting(17), "下午好");
  assert.equal(greeting(18), "晚上好");
  assert.equal(greeting(22), "晚上好");
  assert.equal(greeting(23), "夜深了");
  assert.equal(greeting(0), "夜深了");
  assert.equal(greeting(4), "夜深了");
});

test("the page greets by the browser's own clock", () => {
  assert.equal(greetingAt(new Date(2026, 11, 8, 9, 30)), "早上好");
  assert.equal(greetingAt(new Date(2026, 11, 8, 20, 5)), "晚上好");
  assert.equal(greetingAt(new Date(2026, 11, 8, 2, 0)), "夜深了");
});

test("today's status is an invitation when empty and never a reminder", () => {
  assert.deepEqual(todayStatus(0), { tone: "rest", headline: "今天还没有记录", hint: "想记的时候再来，不着急。" });
  assert.equal(todayStatus(1).tone, "calm");
  assert.equal(todayStatus(1).headline, "今天记下了 1 件事");
  assert.equal(todayStatus(3).tone, "calm");
  assert.equal(todayStatus(4).tone, "full");
  assert.equal(todayStatus(9).headline, "今天记下了 9 件事");
  for (const count of [0, 1, 4]) {
    const { headline, hint } = todayStatus(count);
    assert.doesNotMatch(`${headline}${hint}`, /打卡|连续|别忘|提醒|漏/);
  }
});

test("the wave rests on the floor at zero and the ceiling is never below three", () => {
  assert.equal(waveCeiling([0, 1, 2]), 3);
  assert.equal(waveCeiling([0, 5], [2, 1]), 5);
  assert.equal(waveCeiling([]), 3);

  const points = wavePoints([0, 3, 1.5], box, 3);
  assert.deepEqual(
    points.map((point) => point.x),
    [10, 160, 310],
  );
  assert.deepEqual(
    points.map((point) => point.y),
    [124, 20, 72],
  );
  // A value beyond the ceiling is held at the top; a negative one at the floor.
  assert.deepEqual(
    wavePoints([9, -2], box, 3).map((point) => point.y),
    [20, 124],
  );
});

test("a position maps to the nearest day", () => {
  assert.equal(indexAt(0, box, 14), 0);
  assert.equal(indexAt(10, box, 14), 0);
  assert.equal(indexAt(310, box, 14), 13);
  assert.equal(indexAt(999, box, 14), 13);
  assert.equal(indexAt(160, box, 15), 7);
  // 14 days: the step is 300 / 13 and the half-step rounds to the nearer day.
  assert.equal(indexAt(10 + (300 / 13) * 4.4, box, 14), 4);
  assert.equal(indexAt(10 + (300 / 13) * 4.6, box, 14), 5);
  assert.equal(indexAt(50, box, 1), 0);
});

test("the moving average keeps the total shape and flattens the peaks", () => {
  assert.deepEqual(smoothed([0, 0, 5, 0, 0], 1), [0, 5 / 3, 5 / 3, 5 / 3, 0]);
  assert.deepEqual(smoothed([2, 2, 2], 2), [2, 2, 2]);
  assert.deepEqual(smoothed([], 2), []);
  assert.ok(Math.max(...smoothed([0, 0, 6, 0, 0, 0, 0])) < 6);
});

const numbers = (path: string) => (path.match(/-?\d+(\.\d+)?/g) ?? []).map(Number);

test("the wave outline is one soft Bézier path that starts and ends on its first and last points", () => {
  const points = wavePoints([0, 1, 3, 0, 2, 2], box, 3);
  const path = curvePath(points);
  assert.match(path, /^M10 124C/);
  assert.equal((path.match(/C/g) ?? []).length, points.length - 1);
  assert.equal(path.includes("NaN"), false);
  // The path is written to two decimals.
  assert.deepEqual(numbers(path).slice(-2), [310, Math.round((points[5]?.y ?? 0) * 100) / 100]);
  assert.equal(curvePath([]), "");
  assert.equal(curvePath([{ x: 4, y: 5 }]), "M4 5");
});

test("the outline never leaves the box: no dip under the floor and no climb over the highest day", () => {
  const values = [0, 0, 3, 0, 0, 1, 1, 2, 0, 3, 3, 0];
  const points = wavePoints(values, box, 3);
  const path = curvePath(points);
  // Every control point of a monotone segment lies between its two end points' heights.
  const flat = numbers(path);
  const ys = flat.filter((_value, index) => index % 2 === 1);
  assert.ok(Math.min(...ys) >= 20 - 1e-9, `top ${Math.min(...ys)}`);
  assert.ok(Math.max(...ys) <= 124 + 1e-9, `floor ${Math.max(...ys)}`);
});

test("a flat range is a straight line on the floor", () => {
  const points = wavePoints(new Array<number>(7).fill(0), box, 3);
  const ys = numbers(curvePath(points)).filter((_value, index) => index % 2 === 1);
  assert.deepEqual([...new Set(ys)], [124]);
});

test("an area is the outline closed down to the floor", () => {
  const points = wavePoints([0, 3, 0], box, 3);
  const area = areaPath(points, 124);
  assert.ok(area.startsWith(curvePath(points)));
  assert.ok(area.endsWith("L310 124L10 124Z"));
  assert.equal(areaPath([], 124), "");
});
