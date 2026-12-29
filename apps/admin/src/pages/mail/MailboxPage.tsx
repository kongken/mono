import { useEffect, useState, type FormEvent, type ReactNode } from "react";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { OrderStatus, type AdminMailbox } from "@kongken/api-client/bff/mail/v1/admin_pb";
import { MailboxStatus } from "@kongken/api-client/bff/mail/v1/mailbox_pb";
import { FORM_CLASS, Notice, TextField, useRunner } from "@kongken/account/ui";
import { Button } from "@kongken/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@kongken/ui/dialog";
import { Spinner } from "@/components/Layout";
import { ChangeProblem, StateBadge, stateOf, useLoad, when } from "@/components/mail";
import { Problem } from "@/components/Problem";
import { isNotFound } from "@/lib/metro-errors";
import { ACTION_TEXT, boxActions, codeText, endOfDay, price, type BoxAction } from "@/lib/mail-text.ts";
import { Link } from "@/lib/router";
import { mailAdmin, write } from "@/lib/rpc";
import { mailPathOf } from "@/lib/routes.ts";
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
  const actions = boxActions({ status: stateOf(m.status), deletable: m.deletable, orderCancelled: order.status === OrderStatus.CANCELLED });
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
      <dl className="grid gap-x-6 gap-y-3 rounded-lg border bg-card p-4 text-sm sm:grid-cols-2">
        <Item label="用户 ID">{m.userId ? <span className="font-mono text-xs">{m.userId}</span> : "（账号已注销）"}</Item>
        <Item label="套餐">{order.planName}</Item>
        <Item label="发放时价格">{price(order.priceMinor, order.currency)}</Item>
        <Item label="有效期">{`${when(order.startsAt)} 至 ${when(order.expiresAt)}`}</Item>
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
          {open === "extend" ? <ExtendForm m={m} onClose={close} /> : open ? <Confirm m={m} action={open} onClose={close} /> : null}
        </DialogContent>
      </Dialog>
    </div>
  );
}

function Item({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="grid gap-0.5">
      <dt className="text-xs text-muted-foreground">{label}</dt>
      <dd className="break-words">{children}</dd>
    </div>
  );
}

function Confirm({ m, action, onClose }: { m: AdminMailbox; action: Exclude<BoxAction, "extend">; onClose: (changed: boolean) => void }) {
  const text = ACTION_TEXT[action];
  const [typed, setTyped] = useState("");
  const [error, setError] = useState<unknown>();
  const { pending, run } = useRunner();
  const submit = (e: FormEvent) => {
    e.preventDefault();
    void run(async () => {
      setError(undefined);
      try {
        await write(() => CALLS[action](m));
        onClose(true);
      } catch (err) {
        setError(err);
      }
    });
  };
  return (
    <>
      <DialogHeader>
        <DialogTitle>{text.title}</DialogTitle>
        <DialogDescription className="break-words">{`${m.email}：${text.body}`}</DialogDescription>
      </DialogHeader>
      <form className={FORM_CLASS} onSubmit={submit}>
        {action === "delete" ? (
          <TextField label="输入邮箱地址以确认" value={typed} onChange={(e) => setTyped(e.target.value)} autoComplete="off" autoCapitalize="none" spellCheck={false} />
        ) : null}
        {error !== undefined ? <ChangeProblem error={error} /> : null}
        <div className="flex justify-end gap-2">
          <Button type="button" variant="outline" onClick={() => onClose(error !== undefined)}>返回</Button>
          <Button type="submit" variant={text.danger ? "destructive" : "default"} disabled={pending || (action === "delete" && typed.trim() !== m.email)}>
            {pending ? "正在提交…" : text.label}
          </Button>
        </div>
      </form>
    </>
  );
}

function ExtendForm({ m, onClose }: { m: AdminMailbox; onClose: (changed: boolean) => void }) {
  const order = m.order!;
  const [date, setDate] = useState("");
  const [error, setError] = useState<unknown>();
  const { pending, run } = useRunner();
  const submit = (e: FormEvent) => {
    e.preventDefault();
    const expires = endOfDay(date);
    if (!expires) return;
    void run(async () => {
      setError(undefined);
      try {
        await write(() => mailAdmin.extendOrder({ orderId: order.id, expectedRevision: order.revision, expiresAt: timestampFromDate(expires) }));
        onClose(true);
      } catch (err) {
        setError(err);
      }
    });
  };
  return (
    <>
      <DialogHeader>
        <DialogTitle>延期</DialogTitle>
        <DialogDescription>{`当前到 ${when(order.expiresAt)}。因到期停用的邮箱会自动恢复，管理员停用的不会。`}</DialogDescription>
      </DialogHeader>
      <form className={FORM_CLASS} onSubmit={submit}>
        <TextField label="新的到期日" type="date" value={date} onChange={(e) => setDate(e.target.value)} required />
        {error !== undefined ? <ChangeProblem error={error} /> : null}
        <div className="flex justify-end gap-2">
          <Button type="button" variant="outline" onClick={() => onClose(error !== undefined)}>返回</Button>
          <Button type="submit" disabled={pending || !date}>{pending ? "正在提交…" : "延期"}</Button>
        </div>
      </form>
    </>
  );
}
