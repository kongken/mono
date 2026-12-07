import { useEffect, useRef, useState } from "react";
import { CalendarBlank, CaretDown, Funnel, MagnifyingGlass, SquaresFour, X } from "@phosphor-icons/react";
import { activeFilters, EMPTY_FILTERS, type ActiveFilter, type FilterState } from "@/lib/entries.ts";

type FilterBarProps = {
  filters: FilterState;
  onChange: (filters: FilterState) => void;
  /** Categories the loaded records already use, plus the user's own category list. */
  categories: string[];
};

const trigger =
  "flex h-10 items-center gap-1.5 rounded-full border border-line bg-white px-3.5 text-[13px] leading-5 font-semibold text-ink transition-colors hover:bg-forest-tint";

/**
 * The search and filter card under the page title: one pill-shaped search field, 分类筛选 and 日期范围 triggers, and
 * — only when something is in effect — a 生效中 row of removable chips with 清除筛选.
 */
export function FilterBar({ filters, onChange, categories }: FilterBarProps) {
  const chips = activeFilters(filters);
  const set = (patch: Partial<FilterState>) => onChange({ ...filters, ...patch });
  const remove = (chip: ActiveFilter) => {
    if (chip.key === "fromDate") set({ fromDate: "", toDate: "" });
    else set({ [chip.key]: "" });
  };

  return (
    <div className="surface relative flex flex-col gap-3 p-3.5">
      <div className="relative">
        <MagnifyingGlass size={18} className="pointer-events-none absolute top-1/2 left-3.5 -translate-y-1/2 text-soft" />
        <input
          id="timeline-search"
          type="search"
          value={filters.query}
          onChange={(event) => set({ query: event.target.value })}
          placeholder="搜索标题、地点或备注"
          aria-label="检索手账"
          className="field h-11 rounded-full bg-canvas pr-4 pl-10 text-sm"
        />
      </div>

      <div className="flex flex-wrap items-center gap-2">
        <div className="relative">
          <SquaresFour size={16} className="pointer-events-none absolute top-1/2 left-3.5 -translate-y-1/2 text-soft" />
          <select
            value={filters.category}
            onChange={(event) => set({ category: event.target.value })}
            aria-label="分类筛选"
            className={`${trigger} appearance-none pr-8 pl-9`}
          >
            <option value="">分类筛选</option>
            {categories.map((category) => (
              <option key={category} value={category}>
                {category}
              </option>
            ))}
          </select>
          <CaretDown size={14} className="pointer-events-none absolute top-1/2 right-3 -translate-y-1/2 text-soft" />
        </div>

        <DateRange filters={filters} onChange={set} />
      </div>

      {chips.length > 0 && (
        <div className="flex flex-wrap items-center gap-2">
          <span className="text-xs text-soft">生效中:</span>
          {chips.map((chip) => (
            <span key={chip.key} className="inline-flex items-center gap-1 rounded-full bg-forest-tint py-1 pr-1.5 pl-3 text-xs font-medium text-forest">
              <span>{chip.label}</span>
              <button
                type="button"
                onClick={() => remove(chip)}
                aria-label={`移除条件「${chip.label}」`}
                className="grid size-5 place-items-center rounded-full transition-colors hover:bg-forest hover:text-white"
              >
                <X size={12} />
              </button>
            </span>
          ))}
          <button
            type="button"
            onClick={() => onChange(EMPTY_FILTERS)}
            className="text-xs text-soft underline underline-offset-2 transition-colors hover:text-ink"
          >
            清除筛选
          </button>
        </div>
      )}
    </div>
  );
}

/** 日期范围: a trigger that opens a small floating panel with the two ends of the range. */
function DateRange({ filters, onChange }: { filters: FilterState; onChange: (patch: Partial<FilterState>) => void }) {
  const [open, setOpen] = useState(false);
  const root = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (!open) return;
    const away = (event: PointerEvent) => {
      if (root.current !== null && !root.current.contains(event.target as Node)) setOpen(false);
    };
    const escape = (event: KeyboardEvent) => {
      if (event.key === "Escape") setOpen(false);
    };
    document.addEventListener("pointerdown", away);
    document.addEventListener("keydown", escape);
    return () => {
      document.removeEventListener("pointerdown", away);
      document.removeEventListener("keydown", escape);
    };
  }, [open]);

  return (
    <div ref={root} className="sm:relative">
      <button type="button" onClick={() => setOpen((current) => !current)} aria-expanded={open} aria-haspopup="true" className={trigger}>
        <CalendarBlank size={16} className="text-soft" />
        <span>日期范围</span>
        <CaretDown size={14} className="text-soft" />
      </button>
      {open && (
        <div className="surface absolute inset-x-3.5 top-full z-20 mt-2 flex flex-col gap-3.5 p-3.5 shadow-float sm:inset-x-auto sm:right-0 sm:w-[260px]">
          <label className="flex flex-col gap-1 text-xs text-soft">
            <span className="inline-flex items-center gap-1">
              <Funnel size={12} />从
            </span>
            <input
              type="date"
              value={filters.fromDate}
              onChange={(event) => onChange({ fromDate: event.target.value })}
              aria-label="日期范围开始"
              className="field tabular h-10 px-3 text-sm"
            />
          </label>
          <label className="flex flex-col gap-1 text-xs text-soft">
            <span>到</span>
            <input
              type="date"
              value={filters.toDate}
              onChange={(event) => onChange({ toDate: event.target.value })}
              aria-label="日期范围结束"
              className="field tabular h-10 px-3 text-sm"
            />
          </label>
        </div>
      )}
    </div>
  );
}
