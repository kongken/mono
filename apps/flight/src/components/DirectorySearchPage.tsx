import { MagnifyingGlass } from "@phosphor-icons/react";
import { useState, type FormEvent, type ReactNode } from "react";
import { Input } from "@kongken/ui/input";
import {
  ALL_SCOPE_TYPES,
  DEFAULT_SCOPE_TYPES,
  MAX_DIRECTORY_QUERY,
  filterProblem,
  filtersKey,
  normalizeFilters,
  typeLabel,
  type DirectoryCodeField,
  type DirectoryFilters,
  type DirectoryInfo,
} from "@/lib/directory";
import type { Airport } from "@/lib/airport";
import { directoryFiltersFromText } from "@/lib/directory-search";
import type { DirectoryQuery } from "@/lib/query";
import { DirectoryResults } from "./DirectoryResults";
import { Disc, PrimaryButton } from "./parts";

const FIELD_CLASS =
  "h-(--pm-button-height) w-full rounded-(--pm-radius-button) border border-pm-outline bg-pm-surface px-4 text-body text-pm-ink shadow-none placeholder:text-pm-secondary focus-visible:border-pm-slate focus-visible:ring-pm-slate/30 focus-visible:outline-none focus-visible:ring-3";

/**
 * The directory's search card and its answer, in the one airport entry: the keyword box is the entry's own (App.tsx
 * owns the draft, so a re-check that changes the source never clears it), and this card adds the conditions only the
 * directory understands. All of them apply together; a condition that cannot be valid is refused here and never sent.
 */
export function DirectorySearchPage({
  query,
  info,
  filters,
  text,
  setText,
  pilotBySourceId,
  search,
  open,
}: {
  query: DirectoryQuery;
  info: DirectoryInfo;
  filters: DirectoryFilters;
  text: string;
  setText: (text: string) => void;
  /** The pilot airports by source id: the pilot page entry on matching cards (see lib/pilot-link.ts). */
  pilotBySourceId: ReadonlyMap<string, Airport>;
  search: (next: DirectoryFilters) => void;
  open: (sourceId: string) => void;
}) {
  const key = filtersKey(filters);
  const [draft, setDraft] = useState<DirectoryFilters>(filters);
  const [lastKey, setLastKey] = useState(key);
  // Back and Forward change the address; the form follows it.
  if (key !== lastKey) {
    setLastKey(key);
    setDraft(filters);
  }
  const typed = directoryFiltersFromText(text, draft);
  const problem = filterProblem(typed);
  const [touched, setTouched] = useState(false);
  const set = <K extends keyof DirectoryFilters>(name: K, value: DirectoryFilters[K]) => setDraft((d) => ({ ...d, [name]: value }));
  const submit = (event: FormEvent) => {
    event.preventDefault();
    setTouched(true);
    if (filterProblem(typed)) return;
    setTouched(false);
    search(normalizeFilters(typed));
  };
  const types = draft.scope === "all" ? ALL_SCOPE_TYPES : DEFAULT_SCOPE_TYPES;
  const total = info.airportCount.toLocaleString("zh-CN");
  const passenger = info.defaultScopeAirportCount.toLocaleString("zh-CN");

  return (
    <div>
      <div className="pm-tonal">
        <div className="flex items-center gap-3">
          <Disc className="size-12">
            <MagnifyingGlass className="size-6" aria-hidden />
          </Disc>
          <div className="min-w-0">
            <div className="text-card-title font-semibold text-pm-slate">查找全部机场</div>
            <div className="text-meta text-pm-secondary">
              全球开放数据快照，共 {total} 条记录，默认民航范围 {passenger} 个
            </div>
          </div>
        </div>
        <form onSubmit={submit} role="search" aria-label="全部机场查询" className="mt-4 grid gap-3" noValidate>
          <Labelled label="名称或城市">
            <Input
              value={text}
              onChange={(e) => setText(e.target.value)}
              maxLength={MAX_DIRECTORY_QUERY}
              className={FIELD_CLASS}
              placeholder="机场名称或服务城市，例如 Tokyo"
              aria-label="搜索机场"
              enterKeyHint="search"
              autoCapitalize="none"
              autoCorrect="off"
              spellCheck={false}
            />
          </Labelled>
          <div className="grid gap-3 sm:grid-cols-[1fr_9rem]">
            <Labelled label="机场代码">
              <Input value={draft.code} onChange={(e) => set("code", e.target.value)} maxLength={20} className={FIELD_CLASS} placeholder="例如 HND、RJTT" aria-label="机场代码" autoCapitalize="characters" autoCorrect="off" spellCheck={false} />
            </Labelled>
            <Labelled label="代码类型">
              <select value={draft.field} onChange={(e) => set("field", e.target.value as DirectoryCodeField)} className={FIELD_CLASS} aria-label="代码类型">
                <option value="any">IATA 或 ICAO</option>
                <option value="iata">仅 IATA</option>
                <option value="icao">仅 ICAO</option>
              </select>
            </Labelled>
          </div>
          <div className="grid gap-3 sm:grid-cols-2">
            <Labelled label="国家或地区代码">
              <Input value={draft.country} onChange={(e) => set("country", e.target.value)} maxLength={2} className={FIELD_CLASS} placeholder="两个字母，例如 JP" aria-label="国家或地区代码" autoCapitalize="characters" autoCorrect="off" spellCheck={false} />
            </Labelled>
            <Labelled label="行政区代码">
              <Input value={draft.region} onChange={(e) => set("region", e.target.value)} maxLength={20} className={FIELD_CLASS} placeholder="例如 JP-13、US-CA" aria-label="行政区代码" autoCapitalize="characters" autoCorrect="off" spellCheck={false} />
            </Labelled>
          </div>
          <div className="grid gap-3 sm:grid-cols-2">
            <Labelled label="机场类型">
              <select value={draft.type} onChange={(e) => set("type", e.target.value)} className={FIELD_CLASS} aria-label="机场类型">
                <option value="">不限类型</option>
                {types.map((t) => (
                  <option key={t} value={t}>
                    {typeLabel(t)}
                  </option>
                ))}
              </select>
            </Labelled>
            <fieldset className="grid gap-1.5">
              <legend className="text-meta text-pm-secondary">范围</legend>
              <div className="flex h-(--pm-button-height) rounded-segment border border-pm-hairline bg-pm-surface p-1" role="radiogroup" aria-label="查询范围">
                <ScopeOption checked={draft.scope === "passenger"} value="passenger" label="默认民航" onChange={() => setDraft((d) => ({ ...d, scope: "passenger", type: DEFAULT_SCOPE_TYPES.includes(d.type) ? d.type : "" }))} />
                <ScopeOption checked={draft.scope === "all"} value="all" label="全部类型" onChange={() => set("scope", "all")} />
              </div>
            </fieldset>
          </div>
          {touched && problem ? (
            <p role="alert" data-testid="directory-problem" className="text-body text-pm-danger">
              {problem}
            </p>
          ) : null}
          <PrimaryButton type="submit" className="sm:w-32">
            查找
          </PrimaryButton>
        </form>
        <p className="mt-3 text-meta text-pm-secondary">
          所有条件同时生效。默认只查数据源标注有定期航班的大、中、小型机场；“全部类型”才会包含关闭机场、直升机场、水上机场和没有代码的记录。这是开放数据，不代表有航线或班次。
        </p>
      </div>
      <div className="mt-6">
        <DirectoryResults
          key={key}
          query={query}
          filters={filters}
          open={open}
          pilotBySourceId={pilotBySourceId}
          onShowAll={() => search({ ...filters, scope: "all" })}
          onSearchAsText={() => search({ ...filters, q: text, code: "", field: "any" })}
        />
      </div>
    </div>
  );
}

function Labelled({ label, children }: { label: string; children: ReactNode }) {
  return (
    <label className="grid gap-1.5">
      <span className="text-meta text-pm-secondary">{label}</span>
      {children}
    </label>
  );
}

function ScopeOption({ checked, value, label, onChange }: { checked: boolean; value: string; label: string; onChange: () => void }) {
  return (
    <label
      className={`flex min-h-11 flex-1 cursor-pointer items-center justify-center rounded-segment-item px-3 text-tab font-medium ${checked ? "bg-pm-tonal-deep text-pm-slate-deep" : "text-pm-secondary hover:bg-pm-tonal"} has-[:focus-visible]:ring-3 has-[:focus-visible]:ring-pm-slate/30`}
    >
      <input type="radio" name="directory-scope" value={value} checked={checked} onChange={onChange} className="sr-only" />
      {label}
    </label>
  );
}
