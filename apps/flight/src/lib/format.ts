/** `22.3080° 北纬` style degrees; the sign picks the hemisphere, never a default. */
export function formatLatitude(deg: number): string {
  return `${Math.abs(deg).toFixed(4)}° ${deg < 0 ? "南纬" : "北纬"}`;
}

export function formatLongitude(deg: number): string {
  return `${Math.abs(deg).toFixed(4)}° ${deg < 0 ? "西经" : "东经"}`;
}

/** A readable country or region name for a two letter code; the code itself when the runtime has no name. */
export function countryName(code: string): string {
  if (!code) return "未提供";
  try {
    const name = new Intl.DisplayNames(["zh-CN"], { type: "region" }).of(code);
    return name && name !== code ? `${name}（${code}）` : code;
  } catch {
    return code;
  }
}

/** A `YYYY-MM-DD` date shown as is, or "not provided". Dates are never derived from another field. */
export function dateOrUnknown(value: string | undefined): string {
  return value ? value : "未提供";
}
