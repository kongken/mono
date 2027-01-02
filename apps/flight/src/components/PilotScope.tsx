import { ArrowClockwise, CloudSlash, WarningCircle } from "@phosphor-icons/react";
import { hasAdvancedFilters, type DirectoryFilters } from "@/lib/directory";
import type { Go } from "@/lib/route";
import type { DirectoryAnswered } from "@/lib/useDirectory";
import { Disc, SecondaryButton } from "./parts";

/**
 * Why the directory does not answer, in the reader's words; null when it is open. The outcomes are told apart, because
 * "not configured", "an older BFF", "a damaged version", "could not ask (in time)" and "the directory's own page did
 * not load" are different facts and none of them is "no airports".
 */
export function scopeReason(setup: DirectoryAnswered): { key: string; text: string } | null {
  if (setup.status === "failed") {
    switch (setup.reason) {
      case "timeout":
        return { key: "probe_timeout", text: "检查全球机场目录超时，5 秒内没有答复" };
      case "error":
        return { key: "probe_failed", text: "没能检查全球机场目录：网络失败，或答复不符合约定" };
      case "view":
        return { key: "view_failed", text: "全球机场目录的页面没能加载，重新检查无效时请刷新页面" };
    }
  }
  switch (setup.availability.kind) {
    case "ready":
      return null;
    case "not_configured":
      return { key: "not_configured", text: "服务没有配置全球机场目录" };
    case "not_offered":
      return { key: "not_offered", text: "这个服务版本还没有提供全球机场目录" };
    case "unavailable":
      return { key: "unavailable", text: "全球机场目录暂时不可用：服务里的版本没有通过校验" };
  }
}

const CONDITION_LABEL: [keyof DirectoryFilters, string][] = [
  ["scope", "“全部类型”范围"],
  ["country", "国家或地区"],
  ["region", "行政区"],
  ["type", "机场类型"],
  ["code", "机场代码"],
];

/** The conditions of an address that only the global directory can honour, in the reader's words. */
export function unsupportedConditions(filters: DirectoryFilters): string[] {
  if (!hasAdvancedFilters(filters)) return [];
  return CONDITION_LABEL.filter(([key]) => (key === "scope" ? filters.scope === "all" : filters[key] !== "")).map(([, label]) => label);
}

/**
 * The one airport entry when the directory is not open: the 20-station pilot answers, and this notice says why the
 * range is the pilot's, which address conditions could not be used, and that the check can be repeated in place
 * (the list below it is never unmounted or emptied while that check runs).
 */
export function PilotScopeNotice({ setup, filters }: { setup: DirectoryAnswered; filters: DirectoryFilters }) {
  const reason = scopeReason(setup);
  if (!reason) return null;
  const skipped = unsupportedConditions(filters);
  return (
    <div
      role="status"
      data-testid="pilot-scope"
      data-reason={reason.key}
      className="mx-auto mt-4 flex max-w-(--pm-content-width) items-start gap-2 rounded-tile border border-pm-caution-border bg-pm-caution-surface px-4 py-3 text-body sm:items-center text-pm-caution-ink"
    >
      <WarningCircle className="mt-0.5 size-5 shrink-0 sm:mt-0" weight="fill" aria-hidden />
      <div className="flex min-w-0 flex-1 flex-col items-start gap-3 sm:flex-row sm:items-center sm:justify-between">
        <div className="min-w-0">
          <p>
            <span className="font-semibold">{reason.text}。</span>当前查询范围：20 站试点机场。
          </p>
          {skipped.length > 0 ? (
            <p className="mt-1 text-meta" data-testid="pilot-scope-skipped">
              地址里的{skipped.join("、")}只有全球目录支持，试点查询没有使用这些条件。
            </p>
          ) : null}
        </div>
        <SecondaryButton onClick={setup.recheck} disabled={setup.busy} data-testid="pilot-scope-recheck">
          <ArrowClockwise aria-hidden /> {setup.busy ? "正在检查…" : "重新检查"}
        </SecondaryButton>
      </div>
    </div>
  );
}

/**
 * A `?dir=<source id>` address while the directory is not open. The record lives in the global directory, which the
 * pilot catalogue cannot answer by source id, so the page says that plainly (never "no such airport" and never zero
 * results), keeps the check reachable, and offers the pilot's own entry.
 */
export function DirectoryRecordClosed({ setup, sourceId, go }: { setup: DirectoryAnswered; sourceId: string; go: Go }) {
  const reason = scopeReason(setup);
  if (!reason) return null;
  const unavailable = setup.status === "failed" || reason.key === "unavailable";
  return (
    <div data-testid="directory-record-closed" data-reason={reason.key} className="pm-paper">
      <div className="flex items-start gap-3">
        <Disc>
          <CloudSlash className="size-5" aria-hidden />
        </Disc>
        <div className="min-w-0 flex-1 pt-1.5">
          <div className="text-card-title font-semibold break-words text-pm-ink">
            {unavailable ? "全球机场目录暂时读不到" : "全球机场目录暂未开放"}
          </div>
          <p className="mt-1.5 text-body text-pm-secondary">
            {reason.text}。编号“{sourceId}”是全球目录里的记录，目录开放后才能在浏览器里查看它的资料；试点机场查询不受影响。
          </p>
          <div className="mt-3 flex flex-wrap gap-2">
            <SecondaryButton onClick={setup.recheck} disabled={setup.busy} data-testid="pilot-scope-recheck">
              <ArrowClockwise aria-hidden /> {setup.busy ? "正在检查…" : "重新检查"}
            </SecondaryButton>
            <SecondaryButton onClick={() => go({})}>前往 20 站试点机场查询</SecondaryButton>
          </div>
        </div>
      </div>
    </div>
  );
}
