import { cn } from "@kongken/ui/utils";
import type { OrbTone } from "@/lib/rhythm.ts";

type OrbProps = {
  /** How many records today has. */
  count: number;
  tone: OrbTone;
};

/**
 * Today's status ball: the number of records dated today in a round, slowly breathing ball (the animation and the
 * tones live in `index.css`). The ball is a picture of the count, so it is announced as one sentence.
 */
export function Orb({ count, tone }: OrbProps) {
  return (
    <div className="orb" data-tone={tone} role="img" aria-label={`今天已记录 ${count} 条`}>
      <div className="orb-body">
        <span className="relative z-10 flex flex-col items-center leading-none">
          <span className={cn("tabular font-bold tracking-tight", count > 99 ? "text-[28px]" : "text-[38px]")}>{count}</span>
          <span className="mt-1.5 text-xs font-medium opacity-90">条记录</span>
        </span>
      </div>
    </div>
  );
}
