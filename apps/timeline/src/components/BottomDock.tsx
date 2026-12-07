import type { ReactElement } from "react";
import { Plus } from "@phosphor-icons/react";
import { cn } from "@kongken/ui/utils";
import type { Tab } from "@/lib/entries.ts";
import { MeIcon, TimelineIcon, TodayIcon } from "@/components/icons.tsx";

const TABS: ReadonlyArray<{ id: Tab; label: string; icon: () => ReactElement }> = [
  { id: "today", label: "今日", icon: TodayIcon },
  { id: "timeline", label: "时间线", icon: TimelineIcon },
  { id: "me", label: "我的", icon: MeIcon },
];

type BottomDockProps = {
  tab: Tab;
  onTab: (tab: Tab) => void;
  /** 记一笔 floats above the bar on the pages that list records; null leaves it out. */
  onWrite: (() => void) | null;
};

/**
 * The bottom of every page: the three-tab bar (今日, 时间线, 我的) as a rounded dock, and 记一笔 as a pill above it.
 * It sticks to the bottom of the page column, so it stays under the content on a phone and under the column — not
 * the window — on a wide screen; a fade of the page colour keeps the cards behind it from showing through.
 */
export function BottomDock({ tab, onTab, onWrite }: BottomDockProps) {
  return (
    <div className="pointer-events-none sticky bottom-0 z-30 -mx-5 mt-auto flex justify-center bg-linear-to-t from-canvas from-60% to-transparent px-5 pt-10 pb-[max(14px,env(safe-area-inset-bottom))]">
      <div className="flex w-full max-w-[420px] flex-col items-end gap-3">
        {onWrite !== null && (
          <button
            type="button"
            onClick={onWrite}
            className="pointer-events-auto flex h-12 items-center gap-2 rounded-full bg-forest px-5 text-sm font-semibold text-white shadow-float transition-colors hover:bg-forest-deep"
          >
            <Plus size={18} weight="bold" aria-hidden="true" />
            记一笔
          </button>
        )}
        <nav aria-label="主导航" className="pointer-events-auto grid w-full grid-cols-3 gap-1 rounded-full border border-line bg-white p-1.5 shadow-float">
          {TABS.map(({ id, label, icon: Icon }) => {
            const active = tab === id;
            return (
              <button
                key={id}
                type="button"
                onClick={() => onTab(id)}
                aria-current={active ? "page" : undefined}
                className={cn(
                  "flex flex-col items-center gap-0.5 rounded-full px-3 py-2 text-[11px] leading-4 font-semibold transition-colors",
                  active ? "bg-forest-tint text-forest" : "text-soft hover:text-ink",
                )}
              >
                <Icon />
                <span>{label}</span>
              </button>
            );
          })}
        </nav>
      </div>
    </div>
  );
}
