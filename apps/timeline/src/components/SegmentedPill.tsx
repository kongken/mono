import type { KeyboardEvent } from "react";
import { cn } from "@kongken/ui/utils";

type SegmentedPillProps<T extends string | number> = {
  /** What the group chooses, read out by assistive technology (a radio group has no visible caption). */
  label: string;
  options: ReadonlyArray<{ value: T; label: string }>;
  value: T;
  onChange: (value: T) => void;
};

/**
 * The three-state capsule: a 999px-round container holding a few equal segments, the chosen one filled forest green
 * with white text and the others transparent with the quiet text colour. It is a radio group, so the arrow keys move
 * the choice and the Tab key passes over it in one stop.
 */
export function SegmentedPill<T extends string | number>({ label, options, value, onChange }: SegmentedPillProps<T>) {
  const choose = (event: KeyboardEvent<HTMLButtonElement>, index: number) => {
    const step = event.key === "ArrowRight" || event.key === "ArrowDown" ? 1 : event.key === "ArrowLeft" || event.key === "ArrowUp" ? -1 : 0;
    if (step === 0) return;
    event.preventDefault();
    const next = (index + step + options.length) % options.length;
    onChange(options[next]!.value);
    // The choice moves with the keys, so the focus does too: the group stays a single Tab stop.
    event.currentTarget.parentElement?.querySelectorAll<HTMLButtonElement>('[role="radio"]')[next]?.focus();
  };

  return (
    <div
      role="radiogroup"
      aria-label={label}
      className="grid rounded-full border border-line bg-white p-1"
      style={{ gridTemplateColumns: `repeat(${options.length}, minmax(0, 1fr))` }}
    >
      {options.map((option, index) => {
        const active = option.value === value;
        return (
          <button
            key={option.value}
            type="button"
            role="radio"
            aria-checked={active}
            tabIndex={active ? 0 : -1}
            onClick={() => onChange(option.value)}
            onKeyDown={(event) => choose(event, index)}
            className={cn(
              "tabular rounded-full px-4 py-2 text-[13px] leading-5 font-semibold transition-colors",
              active ? "bg-forest text-white" : "bg-transparent text-soft hover:text-ink",
            )}
          >
            {option.label}
          </button>
        );
      })}
    </div>
  );
}
