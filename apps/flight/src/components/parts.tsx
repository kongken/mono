import type { ReactNode } from "react";
import { ArrowClockwise, CircleNotch, MagnifyingGlass, WarningCircle } from "@phosphor-icons/react";
import { Button } from "@kongken/ui/button";

export function Loading({ label }: { label: string }) {
  return (
    <div role="status" className="flex items-center gap-2 rounded-lg border border-border bg-card p-6 text-sm text-muted-foreground">
      <CircleNotch className="size-4 animate-spin" aria-hidden />
      <span>{label}</span>
    </div>
  );
}

/** The service could not answer: told apart from "no match", and the reader can try again. */
export function Unavailable({ onRetry, subject = "机场", missing = "机场" }: { onRetry: () => void; subject?: string; missing?: string }) {
  return (
    <div role="alert" data-testid="unavailable" className="rounded-lg border border-destructive/40 bg-card p-6">
      <div className="flex items-center gap-2 font-medium text-destructive">
        <WarningCircle className="size-5" weight="fill" aria-hidden />
        {subject}服务暂时不可用
      </div>
      <p className="mt-2 text-sm text-muted-foreground">这不代表目录里没有这个{missing}，只是现在没能查到。请稍后重试。</p>
      <Button className="mt-4" variant="outline" onClick={onRetry}>
        <ArrowClockwise aria-hidden /> 重试
      </Button>
    </div>
  );
}

/** The catalogue was asked and holds nothing for this: not an outage. */
export function NoMatch({
  title,
  children,
  note = "目录只收录少量试点机场，没有收录不代表这个机场不存在，也不能说明有没有航线。",
}: {
  title: string;
  children?: ReactNode;
  note?: string;
}) {
  return (
    <div data-testid="no-match" className="rounded-lg border border-dashed border-border bg-card p-6">
      <div className="flex items-center gap-2 font-medium">
        <MagnifyingGlass className="size-5 text-muted-foreground" aria-hidden />
        {title}
      </div>
      <p className="mt-2 text-sm text-muted-foreground">{note}</p>
      {children}
    </div>
  );
}

export function Chip({ children, label }: { children: ReactNode; label: string }) {
  return (
    <span className="inline-flex items-center gap-1 rounded-md bg-secondary px-2 py-0.5 font-mono text-xs font-semibold text-secondary-foreground" aria-label={label}>
      {children}
    </span>
  );
}

/** One labelled fact. An unknown value is written out as such (class `unknown`), never left blank. */
export function Fact({ label, children, unknown = false, testId }: { label: string; children: ReactNode; unknown?: boolean; testId?: string }) {
  return (
    <div className="grid gap-1 py-3 sm:grid-cols-[9rem_1fr] sm:gap-4" data-testid={testId}>
      <dt className="text-sm text-muted-foreground">{label}</dt>
      <dd className={unknown ? "text-sm text-muted-foreground italic" : "text-sm"} data-unknown={unknown ? "true" : undefined}>
        {children}
      </dd>
    </div>
  );
}
