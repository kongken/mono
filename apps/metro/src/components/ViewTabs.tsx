import { useRef, type KeyboardEvent } from "react";

/**
 * A few views of the same thing, one shown at a time. The arrow keys, Home and End select; the caller renders the
 * selected view in an element with {@link viewPanel}'s props.
 */
export function ViewTabs<K extends string>({ id, views, value, onChange, ...name }: {
  /** Prefix of the ids that tie the tabs to their panel. */
  id: string;
  views: readonly (readonly [K, string])[];
  value: K;
  onChange: (view: K) => void;
} & ({ "aria-label": string } | { "aria-labelledby": string })) {
  const tabs = useRef<Partial<Record<K, HTMLButtonElement | null>>>({});
  const onKeyDown = (e: KeyboardEvent) => {
    const at = views.findIndex(([key]) => key === value);
    const to = e.key === "ArrowLeft" ? at - 1 : e.key === "ArrowRight" ? at + 1 : e.key === "Home" ? 0 : e.key === "End" ? views.length - 1 : undefined;
    if (to === undefined) return;
    e.preventDefault();
    const [next] = views[(to + views.length) % views.length]!;
    onChange(next);
    tabs.current[next]?.focus();
  };
  return (
    <div role="tablist" {...name} className="flex gap-1 rounded-full bg-surface-high p-1" onKeyDown={onKeyDown}>
      {views.map(([key, label]) => (
        <button
          key={key}
          ref={(el) => { tabs.current[key] = el; }}
          type="button"
          role="tab"
          id={`${id}-tab-${key}`}
          aria-selected={value === key}
          tabIndex={value === key ? 0 : -1}
          onClick={() => onChange(key)}
          // The fill is a background, which forced colours remove; the line under the label is a border, which stays.
          className="relative min-h-11 rounded-full px-3.5 py-2 text-sm font-semibold text-on-variant transition-colors hover:text-ink aria-selected:bg-deep aria-selected:text-white aria-selected:after:absolute aria-selected:after:inset-x-3.5 aria-selected:after:bottom-1.5 aria-selected:after:border-b-2 aria-selected:after:border-current"
        >
          {label}
        </button>
      ))}
    </div>
  );
}

/** The attributes of the element that holds the selected view. */
export const viewPanel = (id: string, value: string) => ({ role: "tabpanel", "aria-labelledby": `${id}-tab-${value}` }) as const;
