import type { ComponentProps, ReactNode } from "react";
import { ArrowClockwise, CircleNotch, MagnifyingGlass, WarningCircle } from "@phosphor-icons/react";
import { Button } from "@kongken/ui/button";

/** Solid slate with a white label: the one action a screen is for. 50pt tall, 14pt radius (DESIGN.md, Buttons). */
export function PrimaryButton({ className = "", ...props }: ComponentProps<typeof Button>) {
  return (
    <Button
      {...props}
      className={`pm-pressable h-(--pm-button-height) rounded-(--pm-radius-button) bg-pm-slate px-6 text-button font-semibold text-pm-on-slate hover:bg-pm-slate ${className}`}
    />
  );
}

/** Tonal fill, outline and a slate label: every other action. */
export function SecondaryButton({ className = "", ...props }: ComponentProps<typeof Button>) {
  return (
    <Button
      variant="outline"
      {...props}
      className={`pm-pressable h-(--pm-button-height) rounded-(--pm-radius-button) border-pm-outline bg-pm-tonal px-6 text-button font-semibold text-pm-slate shadow-none hover:bg-pm-tonal-deep hover:text-pm-slate-deep ${className}`}
    />
  );
}

/** A quiet text action, still a full-height tap target. */
export function QuietButton({ className = "", ...props }: ComponentProps<typeof Button>) {
  return (
    <Button
      variant="ghost"
      {...props}
      className={`pm-pressable h-(--pm-tap-height) rounded-(--pm-radius-button) px-3 text-body font-semibold text-pm-slate hover:bg-pm-tonal hover:text-pm-slate-deep ${className}`}
    />
  );
}

/** A 40pt disc that holds an icon: the tonal-deep disc of the tonal primary card. */
export function Disc({ children, className = "" }: { children: ReactNode; className?: string }) {
  return (
    <span className={`inline-flex size-10 shrink-0 items-center justify-center rounded-full bg-pm-tonal-deep text-pm-slate-deep ${className}`} aria-hidden>
      {children}
    </span>
  );
}

/**
 * The nine-step value scale as a swatch strip: contiguous paint chips (2pt gaps, 3pt outer radius, never a pill).
 * Decorative and the signature of the style, built only from the value tokens.
 */
export function ValueStrip() {
  return (
    <div className="flex h-(--pm-swatch-height) gap-(--pm-swatch-gap)" aria-hidden data-testid="value-strip">
      {[1, 2, 3, 4, 5, 6, 7, 8, 9].map((step) => (
        <span
          key={step}
          className={`flex-1 first:rounded-l-swatch last:rounded-r-swatch ${STEP_FILL[step - 1]} ${step >= 8 ? "border border-pm-outline" : ""}`}
        />
      ))}
    </div>
  );
}

// Written out so Tailwind sees each class name.
const STEP_FILL = ["bg-pm-value-1", "bg-pm-value-2", "bg-pm-value-3", "bg-pm-value-4", "bg-pm-value-5", "bg-pm-value-6", "bg-pm-value-7", "bg-pm-value-8", "bg-pm-value-9"];

export function Loading({ label }: { label: string }) {
  return (
    <div role="status" className="pm-paper flex items-center gap-3 text-body text-pm-secondary">
      <CircleNotch className="size-5 animate-spin text-pm-slate" aria-hidden />
      <span>{label}</span>
    </div>
  );
}

/** The service could not answer: told apart from "no match", and the reader can try again. */
export function Unavailable({ onRetry, subject = "机场", missing = "机场" }: { onRetry: () => void; subject?: string; missing?: string }) {
  return (
    <div role="alert" data-testid="unavailable" className="pm-paper border-pm-danger-border bg-pm-danger-surface">
      <div className="flex items-center gap-2 text-card-title font-semibold text-pm-danger">
        <WarningCircle className="size-5 shrink-0" weight="fill" aria-hidden />
        {subject}服务暂时不可用
      </div>
      <p className="mt-2 text-body text-pm-secondary">这不代表目录里没有这个{missing}，只是现在没能查到。请稍后重试。</p>
      <SecondaryButton className="mt-4" onClick={onRetry}>
        <ArrowClockwise aria-hidden /> 重试
      </SecondaryButton>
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
    <div data-testid="no-match" className="pm-paper">
      <div className="flex items-start gap-3">
        <Disc>
          <MagnifyingGlass className="size-5" aria-hidden />
        </Disc>
        <div className="min-w-0 flex-1 pt-1.5">
          <div className="text-card-title font-semibold break-words text-pm-ink">{title}</div>
          <p className="mt-1.5 text-body text-pm-secondary">{note}</p>
          {children}
        </div>
      </div>
    </div>
  );
}

/** An IATA or ICAO code: the only monospaced text (a "pigment code"). */
export function Chip({ children, label }: { children: ReactNode; label: string }) {
  return (
    <span
      className="inline-flex h-7 items-center rounded-chip bg-pm-tonal-deep px-2.5 font-mono text-code font-semibold text-pm-slate-deep"
      aria-label={label}
    >
      {children}
    </span>
  );
}

/** The facts of a record. Each row is laid out by the room this list has (a wide column or a narrow aside), not by the window. */
export function FactList({ children, className = "" }: { children: ReactNode; className?: string }) {
  return <dl className={`@container divide-y divide-pm-hairline ${className}`}>{children}</dl>;
}

/** The head of a detail page: what kind of record and which codes, then its name as the page's own title. */
export function DetailHeader({ name, nameTestId, children }: { name: string; nameTestId: string; children: ReactNode }) {
  return (
    <header>
      <div className="flex flex-wrap items-center gap-2">{children}</div>
      <h1 className="mt-3 text-display font-semibold break-words text-pm-slate" data-testid={nameTestId}>
        {name}
      </h1>
    </header>
  );
}

/** One labelled fact. An unknown value is written out as such (class `unknown`), never left blank. */
export function Fact({ label, children, unknown = false, testId }: { label: string; children: ReactNode; unknown?: boolean; testId?: string }) {
  return (
    <div className="grid gap-1 py-3 @md:grid-cols-[9rem_1fr] @md:gap-4" data-testid={testId}>
      <dt className="text-meta text-pm-secondary">{label}</dt>
      <dd className={unknown ? "text-body text-pm-secondary italic" : "text-body text-pm-ink"} data-unknown={unknown ? "true" : undefined}>
        {children}
      </dd>
    </div>
  );
}

/** A section label: Secondary, 15pt medium, sitting above its content. */
export function SectionLabel({ children, testId }: { children: ReactNode; testId?: string }) {
  return (
    <h2 className="text-section font-medium text-pm-secondary" data-testid={testId}>
      {children}
    </h2>
  );
}

/** The link style used inside prose and fact rows: slate, underlined. */
export const LINK_CLASS = "text-pm-slate underline underline-offset-4 hover:text-pm-slate-deep";
