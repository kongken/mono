import type { ReactElement } from "react";

/**
 * The bottom bar's three icons: 24px line drawings with a 1.5px round stroke in the text colour, no fill and no emoji.
 * They are drawn here rather than taken from an icon set so the stroke width is exactly the one the design asks for.
 */
const base = {
  width: 24,
  height: 24,
  viewBox: "0 0 24 24",
  fill: "none",
  stroke: "currentColor",
  strokeWidth: 1.5,
  strokeLinecap: "round",
  strokeLinejoin: "round",
  "aria-hidden": true,
  focusable: false,
} as const;

/** 今日: a round sun, the day's own light. */
export function TodayIcon(): ReactElement {
  return (
    <svg {...base}>
      <circle cx="12" cy="12" r="4" />
      <path d="M12 3v2M12 19v2M3 12h2M19 12h2M5.6 5.6 7 7M17 17l1.4 1.4M5.6 18.4 7 17M17 7l1.4-1.4" />
    </svg>
  );
}

/** 时间线: three nodes on one thin axis, each with its line of text. */
export function TimelineIcon(): ReactElement {
  return (
    <svg {...base}>
      <circle cx="6" cy="6.5" r="1.5" />
      <circle cx="6" cy="12" r="1.5" />
      <circle cx="6" cy="17.5" r="1.5" />
      <path d="M11 6.5h9M11 12h9M11 17.5h6" />
    </svg>
  );
}

/** 我的: a head and shoulders. */
export function MeIcon(): ReactElement {
  return (
    <svg {...base}>
      <circle cx="12" cy="8.5" r="3.5" />
      <path d="M5 20c.6-3.6 3.4-5.5 7-5.5s6.4 1.9 7 5.5" />
    </svg>
  );
}
