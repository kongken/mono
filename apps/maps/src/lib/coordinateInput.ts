import { MAX_LATITUDE } from "./mapHash.ts";

/**
 * Coordinates a visitor types or pastes: two decimal-degree numbers, latitude first and longitude second
 * (the order the form says out loud), read as WGS 84 like the rest of the map.
 *
 * Reading is strict on purpose. Anything that is not exactly "latitude, longitude" is refused with a reason the
 * visitor can act on, and the caller leaves the map where it is: a guess that lands on the wrong place is worse
 * than no jump. Accepted forms, all of which name the same place:
 *
 *   26.35, 119.96     26.35 119.96     26.35,119.96     (26.35, 119.96)     26.35；119.96
 *   26.35°N 119.96°E  N26.35 E119.96   33.87 S, 151.21 E  (a letter replaces the minus sign)
 *
 * Not accepted: degrees-minutes-seconds, a longitude written first, a sign together with a hemisphere letter,
 * a decimal comma ("26,35 119,96" has four numbers), more or fewer than two numbers, or any other text.
 */
export type CoordinateProblem = "empty" | "format" | "ambiguous" | "latitude" | "longitude";

export type CoordinateResult = { ok: true; lat: number; lng: number } | { ok: false; problem: CoordinateProblem; message: string };

const EXAMPLE = "26.35, 119.96";
/** Far longer than any pair of coordinates, so nothing pathological is ever handed to the pattern below. */
const MAX_LENGTH = 100;

const NUMBER = String.raw`[+-]?(?:\d+(?:\.\d*)?|\.\d+)`;
/** One number with its hemisphere letter either before it or after it (never both), and an optional degree sign. */
const VALUE = String.raw`(?:([NSEW]) ?(${NUMBER}) ?°?|(${NUMBER}) ?°? ?([NSEW])?)`;
// Whitespace has been collapsed to single spaces by the time this runs.
const PAIR = new RegExp(String.raw`^${VALUE}(?: ?[,;] ?| )${VALUE}$`, "i");
const WRAPPED = /^\( ?(.*?) ?\)$|^\[ ?(.*?) ?\]$/;

function fail(problem: CoordinateProblem, message: string): CoordinateResult {
  return { ok: false, problem, message };
}

/** Full-width digits, commas and spaces from a Chinese input method become plain ones; a typographic minus becomes "-". */
function plain(input: string): string {
  return input
    .normalize("NFKC")
    .replace(/[\u2212\u2012-\u2015]/g, "-")
    .replace(/\s+/g, " ")
    .trim();
}

/** The text without one pair of surrounding brackets, which some tools put around a pair of coordinates. */
function unwrap(text: string): string {
  const match = WRAPPED.exec(text);
  return match ? (match[1] ?? match[2] ?? "") : text;
}

type Part = { amount: number; letter: string | null };

/** One number with its hemisphere letter applied; null when the letter and the number's own sign contradict. */
function part(letter: string | undefined, number: string): Part | null {
  const amount = Number(number);
  if (letter === undefined) return { amount, letter: null };
  // "-33.87 S" and "+26.35 N" say the same thing twice; one of them may be a mistake, so neither is guessed.
  if (/^[+-]/.test(number)) return null;
  const upper = letter.toUpperCase();
  return { amount: upper === "S" || upper === "W" ? -amount : amount, letter: upper };
}

/** Why text that is not a pair of coordinates is not one: the count of numbers in it says what is missing or extra. */
function unreadable(text: string): CoordinateResult {
  const count = text.match(/\d+(?:\.\d+)?|\.\d+/g)?.length ?? 0;
  if (count === 1) return fail("ambiguous", `只找到一个数。请同时写出纬度和经度，例如 ${EXAMPLE}。`);
  if (count > 2) {
    return fail("ambiguous", `找到了 ${count} 个数，无法确定哪两个是纬度和经度。请只写“纬度, 经度”两个十进制数（暂不支持度分秒），小数点用“.”而不是“,”。`);
  }
  return fail("format", `无法识别这个坐标。请写成“纬度, 经度”两个十进制数，例如 ${EXAMPLE}（暂不支持度分秒）。`);
}

/** Latitude and longitude of what was typed, or the reason it cannot be used. */
export function parseCoordinates(input: string): CoordinateResult {
  const text = plain(input);
  if (text === "") return fail("empty", `请输入坐标，例如 ${EXAMPLE}。`);
  if (text.length > MAX_LENGTH) return unreadable(text.slice(0, MAX_LENGTH));
  const inner = unwrap(text);
  const match = PAIR.exec(inner);
  if (!match) return unreadable(inner);

  // Groups that did not take part in the match are undefined; each value is either "letter number" or "number letter".
  const [, prefix1, number1a, number1b, suffix1, prefix2, number2a, number2b, suffix2]: (string | undefined)[] = match;
  const firstNumber = (number1a ?? number1b)!;
  const first = part(prefix1 ?? suffix1, firstNumber);
  const second = part(prefix2 ?? suffix2, (number2a ?? number2b)!);
  const wrongOrder = (first?.letter && !"NS".includes(first.letter)) || (second?.letter && !"EW".includes(second.letter));
  if (!first || !second || wrongOrder) {
    return fail("ambiguous", "方位字母的用法含糊：先写纬度（N 或 S），再写经度（E 或 W），每个数最多一个字母，有字母就不要再写正负号。");
  }

  const lat = first.amount;
  const lng = second.amount;
  if (!(Math.abs(lat) <= MAX_LATITUDE)) {
    // Past 90 the first number cannot be a latitude anywhere on Earth but can be a longitude, and the second can be a latitude.
    const looksSwapped = Math.abs(lat) > 90 && Math.abs(lat) <= 180 && Math.abs(lng) <= MAX_LATITUDE;
    const hint = looksSwapped ? `第一个数 ${firstNumber} 像是经度：请先写纬度、后写经度（高德、百度常把经度写在前面），调换后再试。` : "";
    return fail("latitude", `纬度必须在 -${MAX_LATITUDE} 到 ${MAX_LATITUDE} 之间（地图画不出两极附近）。${hint}`);
  }
  if (!(Math.abs(lng) <= 180)) return fail("longitude", "经度必须在 -180 到 180 之间。");
  return { ok: true, lat, lng };
}
