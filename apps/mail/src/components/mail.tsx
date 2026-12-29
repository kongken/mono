import { useCallback, useEffect, useRef, useState } from "react";
import { Code, ConnectError } from "@connectrpc/connect";
import { timestampDate, type Timestamp } from "@bufbuild/protobuf/wkt";
import { classifyAccountError } from "@kongken/account/errors";
import { createEpoch } from "@kongken/account/latest";
import { Notice } from "@kongken/account/ui";
import { DomainStatus } from "@kongken/api-client/bff/mail/v1/domain_pb";
import { ErrorDetailSchema } from "@kongken/api-client/bff/mail/v1/error_pb";
import { MailboxStatus } from "@kongken/api-client/bff/mail/v1/mailbox_pb";
import { Button } from "@kongken/ui/button";
import { cn } from "@kongken/ui/utils";
import { goToOzid } from "@/lib/ozid";
import { DownloadError } from "@/lib/rpc";
import { useSession } from "@/lib/session";
import { DOMAIN_LABEL, reasonText, STATE_LABEL, type BoxState, type DomainState } from "@/lib/text.ts";

const STATES: Record<MailboxStatus, BoxState> = {
  [MailboxStatus.UNSPECIFIED]: "provisioning",
  [MailboxStatus.PROVISIONING]: "provisioning",
  [MailboxStatus.FAILED]: "failed",
  [MailboxStatus.ACTIVE]: "active",
  [MailboxStatus.SUSPENDED]: "suspended",
  [MailboxStatus.EXPIRED]: "expired",
  [MailboxStatus.CANCELLED]: "cancelled",
  [MailboxStatus.DELETED]: "deleted",
};

export const stateOf = (s: MailboxStatus): BoxState => STATES[s] ?? "provisioning";

export function StateBadge({ status }: { status: MailboxStatus }) {
  const s = stateOf(status);
  const tone = s === "active" ? "bg-secondary text-secondary-foreground" : s === "failed" ? "bg-destructive/10 text-destructive" : "bg-muted text-muted-foreground";
  return <span className={cn("inline-flex shrink-0 items-center whitespace-nowrap rounded-full px-2 py-0.5 text-xs font-medium", tone)}>{STATE_LABEL[s]}</span>;
}

const DOMAIN_STATES: Record<DomainStatus, DomainState> = {
  [DomainStatus.UNSPECIFIED]: "provisioning",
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

export function DomainBadge({ status }: { status: DomainStatus }) {
  const s = domainStateOf(status);
  const tone = s === "active" ? "bg-secondary text-secondary-foreground" : s === "failed" ? "bg-destructive/10 text-destructive" : "bg-muted text-muted-foreground";
  return <span className={cn("inline-flex shrink-0 items-center whitespace-nowrap rounded-full px-2 py-0.5 text-xs font-medium", tone)}>{DOMAIN_LABEL[s]}</span>;
}

const dayFmt = new Intl.DateTimeFormat("zh-CN", { dateStyle: "long" });
export const day = (t: Timestamp | undefined) => (t ? dayFmt.format(timestampDate(t)) : "—");

/** The machine-readable reason of a refusal, or "". */
export const reasonOf = (e: unknown) => (e instanceof DownloadError ? e.reason : (ConnectError.from(e).findDetails(ErrorDetailSchema)[0]?.reason ?? ""));

const isLost = (e: unknown) => (e instanceof DownloadError ? e.status === 401 : ConnectError.from(e).code === Code.Unauthenticated);

/**
 * What a failed call looks like. A lost session makes the page look again (which leads to OzID);
 * a password check that is too old offers the confirmation at OzID, as a choice.
 */
export function Problem({ error, retry, texts = {} }: { error: unknown; retry?: () => void; texts?: Record<string, string> }) {
  const { refresh } = useSession();
  const lost = isLost(error);
  useEffect(() => {
    if (lost) void refresh(true);
  }, [lost, refresh]);
  if (lost) return <Notice kind="info">登录已失效，正在重新确认登录状态…</Notice>;
  if (reasonOf(error) === "reauth_required")
    return (
      <div className="grid gap-3" data-testid="problem-reauth">
        <Notice kind="info">为了安全，请先到 OzID 重新验证登录密码。验证后会回到这个页面，刚才填写的内容不会保留，需要重新填写。</Notice>
        <div>
          <Button type="button" onClick={() => goToOzid("security")}>前往 OzID 验证密码</Button>
        </div>
      </div>
    );
  return (
    <div className="grid gap-3" data-testid="problem">
      <Notice kind="error">{texts[reasonOf(error)] || reasonText(reasonOf(error)) || classifyAccountError(error).message}</Notice>
      {retry ? (
        <div>
          <Button type="button" variant="outline" onClick={retry}>重试</Button>
        </div>
      ) : null}
    </div>
  );
}

export type Loaded<T> = { kind: "loading" } | { kind: "ready"; value: T } | { kind: "failed"; error: unknown };

/** Loads something for a page; only the newest answer counts, and a reload keeps what is shown. */
export function useLoad<T>(read: () => Promise<T>, deps: unknown[]): { state: Loaded<T>; reload: () => void; put: (value: T) => void } {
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
  }, [load, reads, ...deps]);
  const reload = useCallback(() => load(false), [load]);
  const put = useCallback(
    (value: T) => {
      reads.invalidate();
      setState({ kind: "ready", value });
    },
    [reads],
  );
  return { state, reload, put };
}

/** Looks again every few seconds while `active`: a mailbox that is being set up becomes usable on its own. */
export function usePolling(active: boolean, reload: () => void, everyMs = 5000) {
  useEffect(() => {
    if (!active) return;
    const timer = window.setInterval(reload, everyMs);
    return () => window.clearInterval(timer);
  }, [active, reload, everyMs]);
}
