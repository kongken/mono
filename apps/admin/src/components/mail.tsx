import type { ReactNode } from "react";
import { timestampDate, type Timestamp } from "@bufbuild/protobuf/wkt";
import type { DomainStatus } from "@kongken/api-client/bff/mail/v1/domain_pb";
import type { MailboxStatus } from "@kongken/api-client/bff/mail/v1/mailbox_pb";
import { classifyAccountError } from "@kongken/account/errors";
import { Notice } from "@kongken/account/ui";
import { reasonOf } from "@kongken/mail-core/reason";
import { domainStateOf, stateOf } from "@kongken/mail-core/status";
import { Badge } from "@/components/metro/ui";
import { isSessionLevel } from "@/lib/metro-errors";
import { BOX_LABEL, DOMAIN_LABEL, reasonText } from "@/lib/mail-text.ts";
import { Problem } from "./Problem";

const dateFmt = new Intl.DateTimeFormat("zh-CN", { dateStyle: "medium", timeStyle: "short" });

export const when = (t: Timestamp | undefined) => (t ? dateFmt.format(timestampDate(t)) : "—");

export function StateBadge({ status }: { status: MailboxStatus }) {
  const s = stateOf(status);
  return <Badge tone={s === "active" ? "ok" : s === "failed" ? "bad" : "muted"}>{BOX_LABEL[s]}</Badge>;
}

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

/** What a refused change says. Refusals about who is asking have the console's own screen. */
export function ChangeProblem({ error }: { error: unknown }) {
  if (isSessionLevel(error)) return <Problem error={error} />;
  return <Notice kind="error">{reasonText(reasonOf(error)) || classifyAccountError(error).message}</Notice>;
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
