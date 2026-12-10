/** Whether the runtime knows this IANA zone; `unknown` and anything it cannot load count as no zone. */
export function isUsableZone(zone: string): boolean {
  if (!zone || zone === "unknown") return false;
  try {
    new Intl.DateTimeFormat("en-US", { timeZone: zone });
    return true;
  } catch {
    return false;
  }
}

export interface LocalTime {
  /** `2026-12-10` */
  date: string;
  /** `16:00` */
  time: string;
  /** `UTC+8`, `UTC+5:30`, `UTC` */
  offset: string;
}

/** The wall clock of `zone` at `at`, or `null` when the zone is unknown (it is never guessed). */
export function localTimeIn(zone: string, at: Date): LocalTime | null {
  if (!isUsableZone(zone)) return null;
  const parts = new Intl.DateTimeFormat("en-CA", {
    timeZone: zone,
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
    hourCycle: "h23",
  }).formatToParts(at);
  const get = (type: string) => parts.find((p) => p.type === type)?.value ?? "";
  return {
    date: `${get("year")}-${get("month")}-${get("day")}`,
    time: `${get("hour")}:${get("minute")}`,
    offset: offsetLabel(zone, at),
  };
}

function offsetLabel(zone: string, at: Date): string {
  const name = new Intl.DateTimeFormat("en-US", { timeZone: zone, timeZoneName: "longOffset" })
    .formatToParts(at)
    .find((p) => p.type === "timeZoneName")?.value;
  // `GMT+08:00`, `GMT-03:30`, `GMT`
  const match = name ? /^GMT(?:([+-])(\d{2}):(\d{2}))?$/.exec(name) : null;
  if (!match) return "UTC";
  if (!match[1] || (match[2] === "00" && match[3] === "00")) return "UTC";
  const hours = String(Number(match[2]));
  return `UTC${match[1]}${hours}${match[3] === "00" ? "" : `:${match[3]}`}`;
}
