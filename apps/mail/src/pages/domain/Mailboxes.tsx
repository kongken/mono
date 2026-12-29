import { useState, type FormEvent } from "react";
import type { Domain } from "@kongken/api-client/bff/mail/v1/domain_pb";
import { MailboxStatus, type Mailbox } from "@kongken/api-client/bff/mail/v1/mailbox_pb";
import { FORM_CLASS, Notice, TextField } from "@kongken/account/ui";
import { Button } from "@kongken/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@kongken/ui/dialog";
import { useLoad } from "@kongken/mail-core/load";
import { stateOf } from "@kongken/mail-core/status";
import { Card, CardState, useChange } from "@/components/Card";
import { Problem, StateBadge, usePolling } from "@/components/mail";
import { Link } from "@/lib/router";
import { domains, write } from "@/lib/rpc";
import { mailboxPath } from "@/lib/routes.ts";

type Open = { kind: "new" } | { kind: "aliases" | "remove"; box: Mailbox };

/** The mailboxes of a domain: add, remove, aliases. The settings of each are on its own page. */
export default function Mailboxes({ domain: d, onChanged }: { domain: Domain; onChanged: () => void }) {
  const { state, reload } = useLoad(async () => (await domains.listDomainMailboxes({ domainId: d.id })).mailboxes, [d.id]);
  usePolling(state.kind === "ready" && state.value.some((m) => m.status === MailboxStatus.PROVISIONING), reload);
  const [open, setOpen] = useState<Open>();
  const changed = () => {
    setOpen(undefined);
    reload();
    onChanged();
  };
  return (
    <Card title={`邮箱（${d.mailboxesUsed} / ${d.mailboxesMax}）`} hint="移除的邮箱会立即停用，保留 30 天后由管理员确认删除，在那之前仍占用名额。">
      <CardState state={state} retry={reload}>
        {(list) =>
          list.length === 0 ? (
            <p className="text-sm text-muted-foreground">还没有邮箱。</p>
          ) : (
            <ul aria-label="域名下的邮箱" className="divide-y rounded-md border">
              {list.map((m) => (
                <li key={m.id} className="flex flex-wrap items-center gap-x-3 gap-y-1 px-3 py-2">
                  <Link to={mailboxPath(m.id)} className="min-w-0 flex-1 basis-48 break-all rounded-sm text-sm text-primary underline-offset-4 outline-none hover:underline focus-visible:ring-[3px] focus-visible:ring-ring/50">{m.email}</Link>
                  <StateBadge status={m.status} />
                  <span className="flex gap-1">
                    {m.status === MailboxStatus.ACTIVE ? <Button type="button" size="sm" variant="ghost" aria-label={`管理 ${m.email} 的别名`} onClick={() => setOpen({ kind: "aliases", box: m })}>别名</Button> : null}
                    {["failed", "active", "suspended", "expired"].includes(stateOf(m.status)) ? <Button type="button" size="sm" variant="ghost" aria-label={`移除 ${m.email}`} onClick={() => setOpen({ kind: "remove", box: m })}>移除</Button> : null}
                  </span>
                </li>
              ))}
            </ul>
          )
        }
      </CardState>
      <div>
        <Button type="button" variant="outline" disabled={d.mailboxesUsed >= d.mailboxesMax} onClick={() => setOpen({ kind: "new" })}>新建邮箱</Button>
      </div>
      <Dialog open={open !== undefined} onOpenChange={(o) => !o && setOpen(undefined)}>
        <DialogContent>
          {open?.kind === "new" ? <NewMailbox domain={d} onDone={changed} /> : null}
          {open?.kind === "aliases" ? <Aliases domain={d} box={open.box} /> : null}
          {open?.kind === "remove" ? <Remove domain={d} box={open.box} onDone={changed} /> : null}
        </DialogContent>
      </Dialog>
    </Card>
  );
}

function NewMailbox({ domain: d, onDone }: { domain: Domain; onDone: () => void }) {
  // A changed form is a new request; pressing the button again repeats the same one.
  const [mutationId, setMutationId] = useState(() => crypto.randomUUID());
  const [f, setF] = useState({ local: "", family: "", given: "" });
  const { pending, error, change } = useChange();
  const set = (k: keyof typeof f, v: string) => {
    setF((cur) => ({ ...cur, [k]: v }));
    setMutationId(crypto.randomUUID());
  };
  const submit = (e: FormEvent) => {
    e.preventDefault();
    change("", async () => {
      await write(() => domains.createDomainMailbox({ mutationId, domainId: d.id, localPart: f.local, givenName: f.given, familyName: f.family }));
      onDone();
    });
  };
  return (
    <>
      <DialogHeader>
        <DialogTitle>新建邮箱</DialogTitle>
        <DialogDescription>开通后在邮箱页面设置密码。</DialogDescription>
      </DialogHeader>
      <form className={FORM_CLASS} onSubmit={submit}>
        <TextField label="地址名" hint={`地址是“地址名@${d.name}”。`} value={f.local} maxLength={64} autoComplete="off" autoCapitalize="none" spellCheck={false} onChange={(e) => set("local", e.target.value)} required />
        <div className="grid grid-cols-2 gap-3">
          <TextField label="姓" value={f.family} maxLength={60} autoComplete="off" onChange={(e) => set("family", e.target.value)} required />
          <TextField label="名" value={f.given} maxLength={60} autoComplete="off" onChange={(e) => set("given", e.target.value)} required />
        </div>
        {error !== undefined ? <Problem error={error} /> : null}
        <Button type="submit" disabled={pending}>{pending ? "正在提交…" : "新建"}</Button>
      </form>
    </>
  );
}

function Remove({ domain: d, box, onDone }: { domain: Domain; box: Mailbox; onDone: () => void }) {
  const { pending, error, change } = useChange();
  return (
    <>
      <DialogHeader>
        <DialogTitle>移除这个邮箱？</DialogTitle>
        <DialogDescription className="break-words">{`${box.email} 会立即停用，不能再恢复。邮件保留 30 天，之后由管理员确认删除。需要的邮件请先保存。`}</DialogDescription>
      </DialogHeader>
      {error !== undefined ? <Problem error={error} /> : null}
      <Button
        type="button"
        variant="destructive"
        disabled={pending}
        onClick={() =>
          change("", async () => {
            await write(() => domains.deleteDomainMailbox({ domainId: d.id, mailboxId: box.id }));
            onDone();
          })
        }
      >
        {pending ? "正在提交…" : "移除邮箱"}
      </Button>
    </>
  );
}

function Aliases({ domain: d, box }: { domain: Domain; box: Mailbox }) {
  const { state, reload } = useLoad(async () => (await domains.listMailboxAliases({ domainId: d.id, mailboxId: box.id })).aliases, [d.id, box.id]);
  const [mutationId, setMutationId] = useState(() => crypto.randomUUID());
  const [local, setLocal] = useState("");
  const { pending, error, done, change } = useChange();
  const submit = (e: FormEvent) => {
    e.preventDefault();
    change("别名已添加，Google 可能需要一段时间才会生效。", async () => {
      await write(() => domains.createMailboxAlias({ mutationId, domainId: d.id, mailboxId: box.id, localPart: local }));
      setLocal("");
      setMutationId(crypto.randomUUID());
      reload();
    });
  };
  return (
    <>
      <DialogHeader>
        <DialogTitle>别名</DialogTitle>
        <DialogDescription className="break-words">{`发到别名的邮件都会进入 ${box.email}。`}</DialogDescription>
      </DialogHeader>
      <CardState state={state} retry={reload}>
        {(list) =>
          list.length === 0 ? (
            <p className="text-sm text-muted-foreground">还没有别名。</p>
          ) : (
            <ul aria-label="别名" className="max-h-60 divide-y overflow-y-auto rounded-md border">
              {list.map((a) => (
                <li key={a} className="flex items-center gap-3 px-3 py-2">
                  <span className="min-w-0 flex-1 break-all text-sm">{a}</span>
                  <Button
                    type="button"
                    size="sm"
                    variant="ghost"
                    disabled={pending}
                    aria-label={`删除别名 ${a}`}
                    onClick={() =>
                      change("别名已删除。", async () => {
                        await write(() => domains.deleteMailboxAlias({ domainId: d.id, mailboxId: box.id, alias: a }));
                        reload();
                      })
                    }
                  >
                    删除
                  </Button>
                </li>
              ))}
            </ul>
          )
        }
      </CardState>
      <form className={FORM_CLASS} onSubmit={submit}>
        <TextField
          label="新别名"
          hint={`只填 @${d.name} 前面的部分。`}
          value={local}
          maxLength={64}
          autoComplete="off"
          autoCapitalize="none"
          spellCheck={false}
          onChange={(e) => {
            setLocal(e.target.value);
            setMutationId(crypto.randomUUID());
          }}
          required
        />
        {done ? <Notice kind="success">{done}</Notice> : null}
        {error !== undefined ? <Problem error={error} /> : null}
        <Button type="submit" variant="outline" disabled={pending}>{pending ? "正在提交…" : "添加别名"}</Button>
      </form>
    </>
  );
}
