import { useEffect, useState } from "react";
import { localTimeIn, type LocalTime } from "@/lib/local-time";

/** The wall clock of a verified IANA zone, kept current. An unknown zone shows no time at all. */
export function LocalClock({ zone }: { zone: string }) {
  const [now, setNow] = useState(() => localTimeIn(zone, new Date()));
  useEffect(() => {
    const tick = () => setNow((prev) => keepIfSame(prev, localTimeIn(zone, new Date())));
    tick();
    const timer = setInterval(tick, 1000);
    return () => clearInterval(timer);
  }, [zone]);

  if (!now) return <span>未知</span>;
  return (
    <span>
      <span className="text-figure font-semibold text-pm-ink num" data-testid="local-time">
        {now.time}
      </span>
      <span className="ml-2 text-meta text-pm-secondary num" data-testid="local-date">
        {now.date} · {now.offset}
      </span>
    </span>
  );
}

// Same minute: keep the object so React does not render again every second.
function keepIfSame(prev: LocalTime | null, next: LocalTime | null): LocalTime | null {
  if (prev && next && prev.date === next.date && prev.time === next.time && prev.offset === next.offset) return prev;
  return next;
}
