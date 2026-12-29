import { useCallback, useEffect, useRef, useState, type ReactNode } from "react";
import { ConnectError } from "@connectrpc/connect";
import { timestampDate, type Timestamp } from "@bufbuild/protobuf/wkt";
import { DomainStatus } from "@kongken/api-client/bff/mail/v1/domain_pb";
import { ErrorDetailSchema } from "@kongken/api-client/bff/mail/v1/error_pb";
import { MailboxStatus } from "@kongken/api-client/bff/mail/v1/mailbox_pb";
import { classifyAccountError } from "@kongken/account/errors";
import { createEpoch } from "@kongken/account/latest";
import { Notice } from "@kongken/account/ui";
import { Badge } from "@/components/metro/ui";
import { isSessionLevel } from "@/lib/metro-errors";
import { BOX_LABEL, DOMAIN_LABEL, reasonText, type BoxState, type DomainState } from "@/lib/mail-text.ts";
import { Problem } from "./Problem";

const dateFmt = new Intl.DateTimeFormat("zh-CN", { dateStyle: "medium", timeStyle: "short" });

export const when = (t: Timestamp | undefined) => (t ? dateFmt.format(timestampDate(t)) : "—");

const STATES: Record<MailboxStatus, BoxState | undefined> = {
  [MailboxStatus.UNSPECIFIED]: undefined,
  [MailboxStatus.PROVISIONING]: "provisioning",
  [MailboxStatus.FAILED]: "failed",
  [MailboxStatus.ACTIVE]: "active",
  [MailboxStatus.SUSPENDED]: "suspended",
  [MailboxStatus.EXPIRED]: "expired",
  [MailboxStatus.CANCELLED]: "cancelled",
  [MailboxStatus.DELETED]: "deleted",
};

export const stateOf = (s: MailboxStatus): BoxState => STATES[s] ?? "provisioning";

/** The filter value of a state; "" is "any state". */
export const statusOf = (s: string): MailboxStatus =>
  Number(Object.entries(STATES).find(([, v]) => v === s)?.[0] ?? MailboxStatus.UNSPECIFIED) as MailboxStatus;

export function StateBadge({ status }: { status: MailboxStatus }) {
  const s = stateOf(status);
  return <Badge tone={s === "active" ? "ok" : s === "failed" ? "bad" : "muted"}>{BOX_LABEL[s]}</Badge>;
}

const DOMAIN_STATES: Record<DomainStatus, DomainState | undefined> = {
  [DomainStatus.UNSPECIFIED]: undefined,
  [DomainStatus.PROVISIONING]: "provisioning",
  [DomainStatus.FAILED]: "failed",
  [DomainStatus.PENDING_DNS]: "pending_dns",
  [DomainStatus.ACTIVE]: "active",
  [DomainStatus.SUSPENDED]: "suspended",
  [DomainStatus.EXPIRED]: "expired",
  [DomainStatus.CANCELLED]: "cancelled",
  [DomainStatus.DELETED]: "deleted",
};

export const domainStateOf = (s: DomainStatus): DomainState => DOMAIN_STATES[s] ?? "provisioning";
export const domainStatusOf = (s: string): DomainStatus =>
  Number(Object.entries(DOMAIN_STATES).find(([, v]) => v === s)?.[0] ?? DomainStatus.UNSPECIFIED) as DomainStatus;

export function DomainBadge({ status }: { status: DomainStatus }) {
  const s = domainStateOf(status);
  return <Badge tone={s === "active" ? "ok" : s === "failed" ? "bad" : "muted"}>{DOMAIN_LABEL[s]}</Badge>;
}

export function Item({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="grid gap-0.5">
      <dt className="text-xs text-muted-foreground">{label}</dt>
      <dd className="break-words">{children}</dd>
    </div>
  );
}

/** The machine-readable reason of a refusal, or "". */
export const reasonOf = (e: unknown) => ConnectError.from(e).findDetails(ErrorDetailSchema)[0]?.reason ?? "";

/** What a refused change says. Refusals about who is asking have the console's own screen. */
export function ChangeProblem({ error }: { error: unknown }) {
  if (isSessionLevel(error)) return <Problem error={error} />;
  return <Notice kind="error">{reasonText(reasonOf(error)) || classifyAccountError(error).message}</Notice>;
}

export type Loaded<T> = { kind: "loading" } | { kind: "ready"; value: T } | { kind: "failed"; error: unknown };

/** Loads something for a page; only the newest answer counts, and a reload keeps what is shown. */
export function useLoad<T>(read: () => Promise<T>, deps: unknown[]): { state: Loaded<T>; reload: () => void } {
  const [state, setState] = useState<Loaded<T>>({ kind: "loading" });
  const [reads] = useState(createEpoch);
  const latest = useRef(read);
  latest.current = read;
  const load = useCallback(
    (fresh: boolean) => {
      const current = reads.begin();
      if (fresh) setState({ kind: "loading" });
      latest.current().then(
        (value) => current() && setState({ kind: "ready", value }),
        (error: unknown) => current() && setState({ kind: "failed", error }),
      );
    },
    [reads],
  );
  useEffect(() => {
    load(true);
    return () => reads.invalidate();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [load, reads, ...deps]);
  return { state, reload: () => load(false) };
}

/** A table that scrolls inside its own, keyboard-reachable region on a narrow screen. */
export function Table({ label, head, children }: { label: string; head: string[]; children: ReactNode }) {
  return (
    <div role="region" aria-label={label} tabIndex={0} className="relative overflow-x-auto rounded-lg border bg-card outline-none focus-visible:ring-[3px] focus-visible:ring-ring/50">
      <table className="w-full min-w-[36rem] text-left text-sm">
        <caption className="sr-only">{label}</caption>
        <thead className="border-b bg-muted text-xs text-muted-foreground">
          <tr>
            {head.map((h) => (
              <th key={h} scope="col" className="whitespace-nowrap px-3 py-2 font-medium">{h || <span className="sr-only">操作</span>}</th>
            ))}
          </tr>
        </thead>
        <tbody>{children}</tbody>
      </table>
    </div>
  );
}

export function Empty({ span, children }: { span: number; children: ReactNode }) {
  return (
    <tr>
      <td colSpan={span} className="px-3 py-6 text-center text-muted-foreground">{children}</td>
    </tr>
  );
}
