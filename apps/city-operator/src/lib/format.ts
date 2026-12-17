/** Money and numbers for the screen. Yen with thousands separators; a sign where the sign matters. */

export function yen(value: number): string {
  const rounded = Math.round(value);
  return `${rounded < 0 ? "-" : ""}¥${Math.abs(rounded).toLocaleString("en-US")}`;
}

export function signedYen(value: number): string {
  const rounded = Math.round(value);
  return `${rounded > 0 ? "+" : ""}${yen(rounded)}`;
}

/** 12400 -> "1.24 万" for tight places. */
export function compactYen(value: number): string {
  const abs = Math.abs(value);
  const sign = value < 0 ? "-" : "";
  if (abs >= 10_000) return `${sign}¥${(abs / 10_000).toFixed(abs >= 100_000 ? 1 : 2)}万`;
  return `${sign}¥${Math.round(abs).toLocaleString("en-US")}`;
}

export function percent(value: number): string {
  return `${Math.round(value * 100)}%`;
}
