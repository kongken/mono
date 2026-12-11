import { Airplane, Flask } from "@phosphor-icons/react";
import { useCallback } from "react";
import { AirportPage } from "@/components/AirportPage";
import { SearchPage } from "@/components/SearchPage";
import { searchEntryBefore, useRoute } from "@/lib/route";
import { usesSyntheticData } from "@/lib/source";
import { useAirportQuery } from "@/lib/useAirportQuery";

export default function App() {
  const setup = useAirportQuery();
  const { route, go } = useRoute();
  const openAirport = useCallback((iata: string, replace: boolean) => go({ airport: iata }, replace ? "replace" : "push"), [go]);
  const search = useCallback((q: string) => go({ q }), [go]);
  const canonical = useCallback((iata: string) => go({ airport: iata }, "replace"), [go]);
  const back = useCallback(() => {
    // Back to the search the reader came from when this very history entry was pushed from one; otherwise (opened
    // directly, or reached some other way) open the app's own browse page rather than trust the browser history.
    if (searchEntryBefore()) window.history.back();
    else go({});
  }, [go]);

  return (
    <div className="min-h-dvh bg-background text-foreground">
      <header className="border-b border-border bg-card">
        <div className="mx-auto flex max-w-3xl items-center gap-3 px-4 py-3">
          <a href={window.location.pathname} onClick={(e) => { e.preventDefault(); go({}); }} className="flex items-center gap-2 font-semibold no-underline">
            <Airplane className="size-6 text-primary" weight="fill" aria-hidden />
            机场查询
          </a>
          <span className="text-xs text-muted-foreground">只读目录 · 无需登录</span>
        </div>
        {usesSyntheticData ? (
          <div role="note" data-testid="test-mode-banner" className="border-t border-amber-300 bg-amber-50 px-4 py-2 text-xs text-amber-900">
            <div className="mx-auto flex max-w-3xl items-start gap-2">
              <Flask className="mt-0.5 size-4 shrink-0" aria-hidden />
              <span>测试模式：下面的机场是合成数据，尚未接入真实机场服务，不是已核对的机场资料。</span>
            </div>
          </div>
        ) : null}
      </header>
      <main className="mx-auto max-w-3xl px-4 py-6">
        {setup.status === "loading" ? null : setup.status === "not-configured" ? (
          <div role="alert" data-testid="not-configured" className="rounded-lg border border-destructive/40 bg-card p-6">
            <div className="font-medium text-destructive">这个版本没有配置机场服务</div>
            <p className="mt-2 text-sm text-muted-foreground">页面不会用其他数据代替。请使用接入了真实机场服务的构建。</p>
          </div>
        ) : route.airport ? (
          <AirportPage key={route.airport} query={setup.query} code={route.airport} back={back} canonical={canonical} />
        ) : (
          <SearchPage query={setup.query} q={route.q} search={search} open={openAirport} />
        )}
      </main>
    </div>
  );
}
