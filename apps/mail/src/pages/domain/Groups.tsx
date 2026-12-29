import { useState, type FormEvent } from "react";
import type { Domain, Group } from "@kongken/api-client/bff/mail/v1/domain_pb";
import { FORM_CLASS, Notice, TextField } from "@kongken/account/ui";
import { Button } from "@kongken/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@kongken/ui/dialog";
import { useLoad } from "@kongken/mail-core/load";
import { Card, CardState, useChange } from "@/components/Card";
import { Problem } from "@/components/mail";
import { domains, write } from "@/lib/rpc";

type Open = { kind: "new" } | { kind: "members" | "remove"; group: Group };

/** Mail groups of a domain: an address that delivers to its members. */
export default function Groups({ domain: d }: { domain: Domain }) {
  const { state, reload } = useLoad(() => domains.listGroups({ domainId: d.id }), [d.id]);
  const [open, setOpen] = useState<Open>();
  const changed = () => {
    setOpen(undefined);
    reload();
  };
  return (
    <Card title="群组" hint="发到群组地址的邮件会送到每个成员，成员可以是任何邮箱地址。每个域名最多 50 个群组。">
      <CardState state={state} retry={reload}>
        {({ groups }) =>
          groups.length === 0 ? (
            <p className="text-sm text-muted-foreground">还没有群组。</p>
          ) : (
            <ul aria-label="群组" className="divide-y rounded-md border">
              {groups.map((g) => (
                <li key={g.id} className="flex flex-wrap items-center gap-x-3 gap-y-1 px-3 py-2">
                  <span className="grid min-w-0 flex-1 basis-48">
                    <span className="break-all text-sm">{g.email}</span>
                    <span className="truncate text-xs text-muted-foreground">{`${g.name}，${g.memberCount} 个成员`}</span>
                  </span>
                  <span className="flex gap-1">
                    <Button type="button" size="sm" variant="ghost" aria-label={`管理 ${g.email} 的成员`} onClick={() => setOpen({ kind: "members", group: g })}>成员</Button>
                    <Button type="button" size="sm" variant="ghost" aria-label={`删除群组 ${g.email}`} onClick={() => setOpen({ kind: "remove", group: g })}>删除</Button>
                  </span>
                </li>
              ))}
            </ul>
          )
        }
      </CardState>
      <div>
        <Button type="button" variant="outline" onClick={() => setOpen({ kind: "new" })}>新建群组</Button>
      </div>
      <Dialog open={open !== undefined} onOpenChange={(o) => !o && changed()}>
        <DialogContent>
          {open?.kind === "new" ? <NewGroup domain={d} onDone={changed} /> : null}
          {open?.kind === "members" ? <Members domain={d} group={open.group} /> : null}
          {open?.kind === "remove" ? <RemoveGroup domain={d} group={open.group} onDone={changed} /> : null}
        </DialogContent>
      </Dialog>
    </Card>
  );
}

function NewGroup({ domain: d, onDone }: { domain: Domain; onDone: () => void }) {
  const [mutationId, setMutationId] = useState(() => crypto.randomUUID());
  const [f, setF] = useState({ local: "", name: "" });
  const { pending, error, change } = useChange();
  const set = (k: keyof typeof f, v: string) => {
    setF((cur) => ({ ...cur, [k]: v }));
    setMutationId(crypto.randomUUID());
  };
  const submit = (e: FormEvent) => {
    e.preventDefault();
    change("", async () => {
      await write(() => domains.createGroup({ mutationId, domainId: d.id, localPart: f.local, name: f.name }));
      onDone();
    });
  };
  return (
    <>
      <DialogHeader>
        <DialogTitle>新建群组</DialogTitle>
        <DialogDescription>建好之后再添加成员。</DialogDescription>
      </DialogHeader>
      <form className={FORM_CLASS} onSubmit={submit}>
        <TextField label="地址名" hint={`地址是“地址名@${d.name}”。`} value={f.local} maxLength={64} autoComplete="off" autoCapitalize="none" spellCheck={false} onChange={(e) => set("local", e.target.value)} required />
        <TextField label="名称" value={f.name} maxLength={60} autoComplete="off" onChange={(e) => set("name", e.target.value)} required />
        {error !== undefined ? <Problem error={error} /> : null}
        <Button type="submit" disabled={pending}>{pending ? "正在提交…" : "新建"}</Button>
      </form>
    </>
  );
}

function RemoveGroup({ domain: d, group: g, onDone }: { domain: Domain; group: Group; onDone: () => void }) {
  const { pending, error, change } = useChange();
  return (
    <>
      <DialogHeader>
        <DialogTitle>删除这个群组？</DialogTitle>
        <DialogDescription className="break-words">{`发到 ${g.email} 的邮件不会再送达。成员自己的邮箱不受影响。`}</DialogDescription>
      </DialogHeader>
      {error !== undefined ? <Problem error={error} texts={{ not_found: "没有找到这个群组，它可能已被删除。" }} /> : null}
      <Button
        type="button"
        variant="destructive"
        disabled={pending}
        onClick={() =>
          change("", async () => {
            await write(() => domains.deleteGroup({ domainId: d.id, groupId: g.id }));
            onDone();
          })
        }
      >
        {pending ? "正在提交…" : "删除群组"}
      </Button>
    </>
  );
}

function Members({ domain: d, group: g }: { domain: Domain; group: Group }) {
  const ids = { domainId: d.id, groupId: g.id };
  const { state, reload } = useLoad(async () => (await domains.listGroupMembers(ids)).members, [d.id, g.id]);
  const [mutationId, setMutationId] = useState(() => crypto.randomUUID());
  const [email, setEmail] = useState("");
  const { pending, error, done, change } = useChange();
  const submit = (e: FormEvent) => {
    e.preventDefault();
    change("成员已添加。", async () => {
      await write(() => domains.addGroupMember({ ...ids, mutationId, email }));
      setEmail("");
      setMutationId(crypto.randomUUID());
      reload();
    });
  };
  return (
    <>
      <DialogHeader>
        <DialogTitle>群组成员</DialogTitle>
        <DialogDescription className="break-words">{g.email}</DialogDescription>
      </DialogHeader>
      <CardState state={state} retry={reload}>
        {(list) =>
          list.length === 0 ? (
            <p className="text-sm text-muted-foreground">还没有成员，发到这个地址的邮件没有人收到。</p>
          ) : (
            <ul aria-label="成员" className="max-h-60 divide-y overflow-y-auto rounded-md border">
              {list.map((m) => (
                <li key={m.id} className="flex items-center gap-3 px-3 py-2">
                  <span className="min-w-0 flex-1 break-all text-sm">{m.email}</span>
                  <Button
                    type="button"
                    size="sm"
                    variant="ghost"
                    disabled={pending}
                    aria-label={`移除成员 ${m.email}`}
                    onClick={() =>
                      change("成员已移除。", async () => {
                        await write(() => domains.removeGroupMember({ ...ids, memberId: m.id }));
                        reload();
                      })
                    }
                  >
                    移除
                  </Button>
                </li>
              ))}
            </ul>
          )
        }
      </CardState>
      <form className={FORM_CLASS} onSubmit={submit}>
        <TextField
          label="添加成员"
          type="email"
          value={email}
          maxLength={320}
          autoComplete="off"
          autoCapitalize="none"
          spellCheck={false}
          onChange={(e) => {
            setEmail(e.target.value);
            setMutationId(crypto.randomUUID());
          }}
          required
        />
        {done ? <Notice kind="success">{done}</Notice> : null}
        {error !== undefined ? <Problem error={error} texts={{ not_found: "没有找到这个群组或成员，请刷新后再看。" }} /> : null}
        <Button type="submit" variant="outline" disabled={pending}>{pending ? "正在提交…" : "添加"}</Button>
      </form>
    </>
  );
}
