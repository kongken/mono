import { useEffect, useState } from "react";
import { OrderStatus, type AdminDomain } from "@kongken/api-client/bff/mail/v1/admin_pb";
import { DomainStatus } from "@kongken/api-client/bff/mail/v1/domain_pb";
import { Notice } from "@kongken/account/ui";
import { Button } from "@kongken/ui/button";
import { Dialog, DialogContent } from "@kongken/ui/dialog";
import { useLoad } from "@kongken/mail-core/load";
import { domainStateOf } from "@kongken/mail-core/status";
import { Spinner } from "@/components/Layout";
import { DomainBadge, Empty, Item, StateBadge, Table, when } from "@/components/mail";
import { Confirm, ExtendForm } from "@/components/mail-actions";
import { Problem } from "@/components/Problem";
import { isNotFound } from "@/lib/metro-errors";
import { codeText, DOMAIN_ACTION_TEXT, domainActions, price, type BoxAction } from "@/lib/mail-text.ts";
import { Link } from "@/lib/router";
import { mailAdmin } from "@/lib/rpc";
import { mailboxPathOf, mailPathOf } from "@/lib/routes.ts";
import { AuditTable } from "./AuditPage";

const CALLS: Record<Exclude<BoxAction, "extend">, (d: AdminDomain) => Promise<unknown>> = {
  suspend: (d) => mailAdmin.suspendDomain({ domainId: d.id, expectedRevision: d.revision }),
  resume: (d) => mailAdmin.resumeDomain({ domainId: d.id, expectedRevision: d.revision }),
  cancel: (d) => mailAdmin.cancelDomain({ domainId: d.id, expectedRevision: d.revision }),
  delete: (d) => mailAdmin.confirmDeleteDomain({ domainId: d.id, expectedRevision: d.revision }),
  retry: (d) => mailAdmin.retryDomain({ domainId: d.id, expectedRevision: d.revision }),
};

/** One custom domain: its state, its order, what an administrator can do with it, and its mailboxes. */
export default function DomainPage({ id }: { id: string }) {
  const { state, reload } = useLoad(async () => (await mailAdmin.getAdminDomain({ domainId: id })).domain!, [id]);
  const [open, setOpen] = useState<BoxAction>();
  const waiting = state.kind === "ready" && (state.value.pending || state.value.status === DomainStatus.PROVISIONING);
  useEffect(() => {
    if (!waiting) return;
    const timer = window.setInterval(reload, 4000);
    return () => window.clearInterval(timer);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [waiting]);
  const back = <Link to={mailPathOf("domains")} className="justify-self-start text-sm text-primary underline-offset-4 hover:underline">返回自有域名列表</Link>;
  if (state.kind === "loading") return <Spinner />;
  if (state.kind === "failed")
    return (
      <div className="grid gap-4">
        {back}
        {isNotFound(state.error) ? <Notice kind="info">没有找到这个域名。</Notice> : <Problem error={state.error} retry={reload} />}
      </div>
    );
  const d = state.value;
  const order = d.order!;
  const actions = domainActions({ status: domainStateOf(d.status), deletable: d.deletable, orderCancelled: order.status === OrderStatus.CANCELLED });
  const close = (changed: boolean) => {
    setOpen(undefined);
    if (changed) reload();
  };
  return (
    <div className="grid gap-5">
      {back}
      <div className="flex flex-wrap items-center gap-3">
        <h1 className="break-all text-xl font-semibold">{d.name}</h1>
        <DomainBadge status={d.status} />
        {d.pending ? <span role="status" className="text-sm text-muted-foreground">正在同步到 Workspace…</span> : null}
      </div>
      {d.lastErrorCode ? <Notice kind={d.pending ? "info" : "error"}>{codeText(d.lastErrorCode)}</Notice> : null}
      {d.verifiedAt && (d.status === DomainStatus.SUSPENDED || d.status === DomainStatus.EXPIRED) ? (
        <Notice kind="info">域名里的群组没有停用，发给群组的邮件仍会转给成员。取消域名会立即删除群组。</Notice>
      ) : null}
      <dl className="grid gap-x-6 gap-y-3 rounded-lg border bg-card p-4 text-sm sm:grid-cols-2">
        <Item label="用户 ID">{d.userId ? <span className="font-mono text-xs">{d.userId}</span> : "（账号已注销）"}</Item>
        <Item label="套餐">{order.planName}</Item>
        <Item label="邮箱数">{`${d.mailboxesUsed} / ${d.mailboxesMax}`}</Item>
        <Item label="所在的 Workspace">{d.hostDomain}</Item>
        <Item label="发放时价格">{price(order.priceMinor, order.currency)}</Item>
        <Item label="有效期">{`${when(order.startsAt)} 至 ${when(order.expiresAt)}`}</Item>
        <Item label="通过验证的时间">{when(d.verifiedAt)}</Item>
        <Item label="停用时间">{when(d.suspendedAt)}</Item>
        <Item label="最早删除时间">{when(d.deleteAfter)}{d.autoDelete && d.status !== DomainStatus.DELETED ? "（到时自动删除）" : ""}</Item>
      </dl>
      {actions.length > 0 ? (
        <div className="flex flex-wrap gap-2">
          {actions.map((a) => (
            <Button key={a} type="button" variant={a === "delete" ? "destructive" : "outline"} onClick={() => setOpen(a)}>
              {a === "extend" ? "延期" : DOMAIN_ACTION_TEXT[a].label}
            </Button>
          ))}
        </div>
      ) : null}
      <Mailboxes key={`boxes-${d.revision}`} name={d.name} />
      <section aria-labelledby="domain-audit" className="grid gap-3">
        <h2 id="domain-audit" className="font-semibold">操作记录</h2>
        <AuditTable key={String(d.revision)} target={`domain:${d.id}`} action="" />
      </section>
      <Dialog open={open !== undefined} onOpenChange={(o) => !o && setOpen(undefined)}>
        <DialogContent>
          {open === "extend" ? (
            <ExtendForm order={order} onClose={close} />
          ) : open ? (
            <Confirm name={d.name} nameLabel="输入域名以确认" text={DOMAIN_ACTION_TEXT[open]} typed={open === "delete"} call={() => CALLS[open](d)} onClose={close} />
          ) : null}
        </DialogContent>
      </Dialog>
    </div>
  );
}

function Mailboxes({ name }: { name: string }) {
  const { state, reload } = useLoad(() => mailAdmin.listAdminMailboxes({ domain: name, pageSize: 100 }), [name]);
  return (
    <section aria-labelledby="domain-boxes" className="grid gap-3">
      <h2 id="domain-boxes" className="font-semibold">域名下的邮箱</h2>
      {state.kind === "loading" ? <Spinner /> : null}
      {state.kind === "failed" ? <Problem error={state.error} retry={reload} /> : null}
      {state.kind === "ready" ? (
        <>
          <Table label="域名下的邮箱" head={["地址", "状态"]}>
            {state.value.mailboxes.length === 0 ? <Empty span={2}>还没有邮箱。</Empty> : null}
            {state.value.mailboxes.map((m) => (
              <tr key={m.id} className="border-b last:border-0">
                <th scope="row" className="px-3 py-2 font-medium">
                  <Link to={mailboxPathOf(m.id)} className="text-primary underline-offset-4 hover:underline">{m.email}</Link>
                </th>
                <td className="px-3 py-2"><StateBadge status={m.status} /></td>
              </tr>
            ))}
          </Table>
          {state.value.nextPageToken ? <p className="text-sm text-muted-foreground">只显示最近的 100 个，其余请在“邮箱”里按地址查找。</p> : null}
        </>
      ) : null}
    </section>
  );
}
