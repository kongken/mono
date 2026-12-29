import { useState, type FormEvent } from "react";
import { timestampDate, timestampFromDate, type Timestamp } from "@bufbuild/protobuf/wkt";
import type { Vacation } from "@kongken/api-client/bff/mail/v1/mailbox_pb";
import { Field, FORM_CLASS, Notice, TextField } from "@kongken/account/ui";
import { Button } from "@kongken/ui/button";
import { useLoad } from "@kongken/mail-core/load";
import { Card, CardState, useChange } from "@/components/Card";
import { Problem } from "@/components/mail";
import { mailboxes, write } from "@/lib/rpc";
import { TEXTAREA_CLASS } from "@/lib/style.ts";
import { dayEnd, dayStart, inputDay } from "@/lib/text.ts";

export default function VacationCard({ mailboxId }: { mailboxId: string }) {
  const { state, reload, put } = useLoad(async () => (await mailboxes.getVacation({ mailboxId })).vacation!, [mailboxId]);
  return (
    <Card title="自动回复" hint="休假或暂时不看邮件时，自动回复来信的人。">
      <CardState state={state} retry={reload}>{(v) => <Form mailboxId={mailboxId} vacation={v} onChanged={put} />}</CardState>
    </Card>
  );
}

const day = (t: Timestamp | undefined, end = false) => (t ? inputDay(end ? new Date(timestampDate(t).getTime() - 1) : timestampDate(t)) : "");
const stamp = (d: Date | undefined) => (d ? timestampFromDate(d) : undefined);

function Form({ mailboxId, vacation: v, onChanged }: { mailboxId: string; vacation: Vacation; onChanged: (v: Vacation) => void }) {
  const [f, setF] = useState({ enabled: v.enabled, subject: v.subject, body: v.body, from: day(v.startsAt), to: day(v.endsAt, true), contacts: v.contactsOnly, domain: v.domainOnly });
  const { pending, error, done, change } = useChange();
  const submit = (e: FormEvent) => {
    e.preventDefault();
    change(f.enabled ? "自动回复已开启。" : "已保存，自动回复没有开启。", async () => {
      const res = await write(() =>
        mailboxes.updateVacation({
          mailboxId,
          vacation: { enabled: f.enabled, subject: f.subject, body: f.body, startsAt: stamp(dayStart(f.from)), endsAt: stamp(dayEnd(f.to)), contactsOnly: f.contacts, domainOnly: f.domain },
        }),
      );
      onChanged(res.vacation!);
    });
  };
  const check = (key: "enabled" | "contacts" | "domain", label: string) => (
    <label className="flex items-center gap-2 text-sm">
      <input type="checkbox" className="size-4 accent-primary" checked={f[key]} onChange={(e) => setF({ ...f, [key]: e.target.checked })} />
      {label}
    </label>
  );
  return (
    <form className={FORM_CLASS} onSubmit={submit}>
      {check("enabled", "开启自动回复")}
      <TextField label="主题" value={f.subject} maxLength={250} onChange={(e) => setF({ ...f, subject: e.target.value })} />
      <Field label="内容">{(a) => <textarea {...a} className={TEXTAREA_CLASS} value={f.body} maxLength={10000} onChange={(e) => setF({ ...f, body: e.target.value })} />}</Field>
      {v.formatted ? <Notice kind="info">现在的自动回复带有在 Gmail 里设置的格式，这里只能编辑纯文本，保存后会替换它。</Notice> : null}
      <div className="grid grid-cols-2 gap-3">
        <TextField label="开始日期" hint="不填则立即开始。" type="date" value={f.from} onChange={(e) => setF({ ...f, from: e.target.value })} />
        <TextField label="结束日期" hint="包含这一天。不填则一直有效。" type="date" value={f.to} onChange={(e) => setF({ ...f, to: e.target.value })} />
      </div>
      {check("contacts", "只回复通讯录里的人")}
      {check("domain", "只回复同一组织的人")}
      {done ? <Notice kind="success">{done}</Notice> : null}
      {error !== undefined ? <Problem error={error} /> : null}
      <div>
        <Button type="submit" variant="outline" disabled={pending}>{pending ? "正在保存…" : "保存自动回复"}</Button>
      </div>
    </form>
  );
}
