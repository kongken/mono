import { useState, type FormEvent } from "react";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import type { Order } from "@kongken/api-client/bff/mail/v1/admin_pb";
import { FORM_CLASS, TextField, useRunner } from "@kongken/account/ui";
import { Button } from "@kongken/ui/button";
import { DialogDescription, DialogHeader, DialogTitle } from "@kongken/ui/dialog";
import { endOfDay, type ActionText } from "@/lib/mail-text.ts";
import { mailAdmin, write } from "@/lib/rpc";
import { ChangeProblem, when } from "./mail";

/** Asks before a change of a mailbox or domain; `typed` also wants its name typed in. `onClose` hears whether to look again. */
export function Confirm({ name, nameLabel, text, typed, call, onClose }: { name: string; nameLabel: string; text: ActionText; typed: boolean; call: () => Promise<unknown>; onClose: (changed: boolean) => void }) {
  const [entered, setEntered] = useState("");
  const [error, setError] = useState<unknown>();
  const { pending, run } = useRunner();
  const submit = (e: FormEvent) => {
    e.preventDefault();
    void run(async () => {
      setError(undefined);
      try {
        await write(call);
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
        <DialogDescription className="break-words">{`${name}：${text.body}`}</DialogDescription>
      </DialogHeader>
      <form className={FORM_CLASS} onSubmit={submit}>
        {typed ? <TextField label={nameLabel} value={entered} onChange={(e) => setEntered(e.target.value)} autoComplete="off" autoCapitalize="none" spellCheck={false} /> : null}
        {error !== undefined ? <ChangeProblem error={error} /> : null}
        <div className="flex justify-end gap-2">
          <Button type="button" variant="outline" onClick={() => onClose(error !== undefined)}>返回</Button>
          <Button type="submit" variant={text.danger ? "destructive" : "default"} disabled={pending || (typed && entered.trim() !== name)}>
            {pending ? "正在提交…" : text.label}
          </Button>
        </div>
      </form>
    </>
  );
}

export function ExtendForm({ order, onClose }: { order: Order; onClose: (changed: boolean) => void }) {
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
        <DialogDescription>{`当前到 ${when(order.expiresAt)}。因到期停用的会自动恢复，管理员停用的不会。`}</DialogDescription>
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
