import { Airplane, ArrowUp } from "@phosphor-icons/react";
import type { Go, View } from "@/lib/route";
import { AppLink } from "./AppLink";
import { VIEW_ACTION } from "./Band";
import { Disc, ValueStrip } from "./parts";

/** The top bar: the name (back to the start page) and the switch between the two lookups. */
export function SiteHeader({ view, go }: { view: View; go: Go }) {
  return (
    <header className="mx-auto flex w-full max-w-(--pm-shell-width) items-center justify-between gap-3 px-(--pm-margin) py-4">
      <AppLink to={{}} go={go} className="flex min-h-11 items-center gap-2.5 rounded-chip text-nav-title font-semibold text-pm-slate no-underline">
        <Mark />
        机场查询
      </AppLink>
      <nav aria-label="查询类型" className="flex gap-1 rounded-segment border border-pm-hairline bg-pm-surface p-1">
        <NavTab view="airports" current={view} label="机场" go={go} />
        <NavTab view="airlines" current={view} label="航司" go={go} />
      </nav>
    </header>
  );
}

function Mark() {
  return (
    <Disc>
      <Airplane className="size-5" weight="fill" aria-hidden />
    </Disc>
  );
}

function NavTab({ view, current, label, go }: { view: View; current: View; label: string; go: Go }) {
  const active = view === current;
  return (
    <AppLink
      // The tab you are on opens its own browse page; the other tab opens the other list.
      to={{ view }}
      go={go}
      aria-current={active ? "page" : undefined}
      data-testid={`nav-${view}`}
      className={`flex min-h-11 min-w-16 items-center justify-center rounded-segment-item px-4 text-tab font-medium no-underline sm:min-w-24 ${active ? "bg-pm-tonal-deep text-pm-slate-deep" : "text-pm-secondary hover:bg-pm-tonal hover:text-pm-slate-deep"}`}
    >
      {label}
    </AppLink>
  );
}

const LIMITS = ["没有收录，不代表不存在", "收录了，也不代表有航线", "不含实时航班、票价或评分"];

/** The foot of every page: what this is, where else to go, how to read it, and the name once more, very large. */
export function SiteFooter({ go }: { go: Go }) {
  return (
    <footer className="mx-auto w-full max-w-(--pm-shell-width) px-(--pm-margin) pt-12">
      <div className="grid grid-cols-[auto_1fr] gap-x-10 gap-y-8 md:grid-cols-[1fr_auto_auto] md:gap-x-20">
        <div className="col-span-2 md:col-span-1">
          <div className="flex items-center gap-2.5 text-nav-title font-semibold text-pm-slate">
            <Mark />
            机场查询
          </div>
          <p className="mt-3 max-w-xs text-body text-pm-secondary">按代码、名称或城市查机场和航司。资料的来源和日期写在各自的页面上，缺了也会写明。</p>
        </div>
        <nav aria-label="页脚">
          <h2 className="text-meta text-pm-secondary">查询</h2>
          <ul className="mt-1.5">
            {(["airports", "airlines"] as const).map((view) => (
              <li key={view}>
                <AppLink to={{ view }} go={go} className="inline-flex min-h-11 items-center text-body font-medium text-pm-ink no-underline hover:text-pm-slate hover:underline hover:underline-offset-4 md:min-h-8">
                  {VIEW_ACTION[view]}
                </AppLink>
              </li>
            ))}
          </ul>
        </nav>
        <div>
          <h2 className="text-meta text-pm-secondary">怎么读这份目录</h2>
          <ul className="mt-1.5">
            {LIMITS.map((line) => (
              <li key={line} className="flex min-h-11 items-center text-body text-pm-ink md:min-h-8">
                {line}
              </li>
            ))}
          </ul>
        </div>
      </div>
      <div className="mt-10">
        <ValueStrip />
      </div>
      <div className="flex items-center justify-between gap-3 py-2">
        <span className="text-meta text-pm-secondary">只读目录 · 无需登录</span>
        <button
          type="button"
          onClick={() => window.scrollTo({ top: 0, behavior: window.matchMedia("(prefers-reduced-motion: reduce)").matches ? "auto" : "smooth" })}
          className="pm-pressable inline-flex min-h-11 items-center gap-1.5 rounded-chip text-meta text-pm-secondary hover:text-pm-slate-deep"
        >
          回到顶部 <ArrowUp className="size-4" aria-hidden />
        </button>
      </div>
      <div className="pm-wordmark mt-6" aria-hidden>
        <span>机场查询</span>
      </div>
    </footer>
  );
}
