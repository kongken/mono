import { useEffect, useState } from "react";
import { OrderStatus, type AdminMailbox } from "@kongken/api-client/bff/mail/v1/admin_pb";
import { MailboxStatus } from "@kongken/api-client/bff/mail/v1/mailbox_pb";
import { Notice } from "@kongken/account/ui";
import { Button } from "@kongken/ui/button";
import { Dialog, DialogContent } from "@kongken/ui/dialog";
import { useLoad } from "@kongken/mail-core/load";
import { stateOf } from "@kongken/mail-core/status";
import { Spinner } from "@/components/Layout";
import { Item, StateBadge, when } from "@/components/mail";
import { Confirm, ExtendForm } from "@/components/mail-actions";
import { Problem } from "@/components/Problem";
import { isNotFound } from "@/lib/metro-errors";
import { ACTION_TEXT, boxActions, codeText, price, type BoxAction } from "@/lib/mail-text.ts";
import { Link } from "@/lib/router";
import { mailAdmin } from "@/lib/rpc";
import { mailDomainPathOf, mailPathOf } from "@/lib/routes.ts";
import { AuditTable } from "./AuditPage";

const CALLS: Record<Exclude<BoxAction, "extend">, (m: AdminMailbox) => Promise<unknown>> = {
  suspend: (m) => mailAdmin.suspendMailbox({ mailboxId: m.id, expectedRevision: m.revision }),
  resume: (m) => mailAdmin.resumeMailbox({ mailboxId: m.id, expectedRevision: m.revision }),
  cancel: (m) => mailAdmin.cancelMailbox({ mailboxId: m.id, expectedRevision: m.revision }),
  delete: (m) => mailAdmin.confirmDeleteMailbox({ mailboxId: m.id, expectedRevision: m.revision }),
  retry: (m) => mailAdmin.retryProvision({ mailboxId: m.id, expectedRevision: m.revision }),
};

export default function MailboxPage({ id }: { id: string }) {
  const { state, reload } = useLoad(async () => (await mailAdmin.getAdminMailbox({ mailboxId: id })).mailbox!, [id]);
  const [open, setOpen] = useState<BoxAction>();
  const box = state.kind === "ready" ? state.value : undefined;
  const waiting = box !== undefined && (box.pending || box.status === MailboxStatus.PROVISIONING);
  useEffect(() => {
    if (!waiting) return;
    const timer = window.setInterval(reload, 4000);
    return () => window.clearInterval(timer);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [waiting]);

  const back = (
    <Link to={mailPathOf("mailboxes")} className="justify-self-start text-sm text-primary underline-offset-4 hover:underline">返回邮箱列表</Link>
  );
  if (state.kind === "loading") return <Spinner />;
  if (state.kind === "failed")
    return (
      <div className="grid gap-4">
        {back}
        {isNotFound(state.error) ? <Notice kind="info">没有找到这个邮箱。</Notice> : <Problem error={state.error} retry={reload} />}
      </div>
    );
  const m = state.value;
  const order = m.order!;
  // Its own suspension has a time; without one the mailbox is only out of use because its domain is.
  const withDomain = m.status === MailboxStatus.SUSPENDED && !m.suspendedAt;
  const actions = boxActions({ status: stateOf(m.status), deletable: m.deletable, orderCancelled: order.status === OrderStatus.CANCELLED, withDomain })
    // The order of a domain is extended on the domain.
    .filter((a) => a !== "extend" || !m.domainId);
  const close = (changed: boolean) => {
    setOpen(undefined);
    if (changed) reload();
  };
  return (
    <div className="grid gap-5">
      {back}
      <div className="flex flex-wrap items-center gap-3">
        <h1 className="break-all text-xl font-semibold">{m.email}</h1>
        <StateBadge status={m.status} />
        {m.pending ? <span role="status" className="text-sm text-muted-foreground">正在同步到 Workspace…</span> : null}
      </div>
      {m.lastErrorCode ? <Notice kind={m.pending ? "info" : "error"}>{codeText(m.lastErrorCode)}</Notice> : null}
      {withDomain ? <Notice kind="info">这个邮箱随所属域名停用，恢复域名后会一起恢复。</Notice> : null}
      <dl className="grid gap-x-6 gap-y-3 rounded-lg border bg-card p-4 text-sm sm:grid-cols-2">
        <Item label="用户 ID">{m.userId ? <span className="font-mono text-xs">{m.userId}</span> : "（账号已注销）"}</Item>
        <Item label="套餐">{order.planName}</Item>
        <Item label="发放时价格">{price(order.priceMinor, order.currency)}</Item>
        <Item label="有效期">{`${when(order.startsAt)} 至 ${when(order.expiresAt)}`}</Item>
        {m.domainId ? (
          <Item label="所属域名">
            <Link to={mailDomainPathOf(m.domainId)} className="text-primary underline-offset-4 hover:underline">{m.email.split("@")[1]}</Link>
          </Item>
        ) : null}
        <Item label="停用时间">{when(m.suspendedAt)}</Item>
        <Item label="最早删除时间">{when(m.deleteAfter)}{m.autoDelete && m.status !== MailboxStatus.DELETED ? "（到时自动删除）" : ""}</Item>
      </dl>
      {actions.length > 0 ? (
        <div className="flex flex-wrap gap-2">
          {actions.map((a) => (
            <Button key={a} type="button" variant={a === "delete" ? "destructive" : "outline"} onClick={() => setOpen(a)}>
              {a === "extend" ? "延期" : ACTION_TEXT[a].label}
            </Button>
          ))}
        </div>
      ) : null}
      <section aria-labelledby="box-audit" className="grid gap-3">
        <h2 id="box-audit" className="font-semibold">操作记录</h2>
        <AuditTable key={String(m.revision)} target={`mailbox:${m.id}`} action="" />
      </section>
      <Dialog open={open !== undefined} onOpenChange={(o) => !o && setOpen(undefined)}>
        <DialogContent>
          {open === "extend" ? (
            <ExtendForm order={order} onClose={close} />
          ) : open ? (
            <Confirm name={m.email} nameLabel="输入邮箱地址以确认" text={ACTION_TEXT[open]} typed={open === "delete"} call={() => CALLS[open](m)} onClose={close} />
          ) : null}
        </DialogContent>
      </Dialog>
    </div>
  );
}
