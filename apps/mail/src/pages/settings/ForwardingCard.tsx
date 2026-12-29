import { useState, type FormEvent } from "react";
import { ForwardingDisposition, type Forwarding } from "@kongken/api-client/bff/mail/v1/mailbox_pb";
import { Field, FORM_CLASS, Notice, TextField } from "@kongken/account/ui";
import { Button } from "@kongken/ui/button";
import { useLoad } from "@kongken/mail-core/load";
import { Card, CardState, useChange } from "@/components/Card";
import { Problem } from "@/components/mail";
import { SELECT_CLASS } from "@/lib/style.ts";
import { mailboxes, write } from "@/lib/rpc";

const COPY: [ForwardingDisposition, string][] = [
  [ForwardingDisposition.KEEP, "保留在收件箱"],
  [ForwardingDisposition.MARK_READ, "保留并标为已读"],
  [ForwardingDisposition.ARCHIVE, "归档"],
  [ForwardingDisposition.TRASH, "移到已删除"],
];

export default function ForwardingCard({ mailboxId }: { mailboxId: string }) {
  const { state, reload, put } = useLoad(async () => (await mailboxes.getForwarding({ mailboxId })).forwarding!, [mailboxId]);
  return (
    <Card title="自动转发" hint="把收到的邮件转发到另一个邮箱。第一次转发到某个地址时，Google 会给它发确认邮件，对方点击链接后才能开启。">
      <CardState state={state} retry={reload}>{(f) => <Form mailboxId={mailboxId} forwarding={f} onChanged={put} onRefresh={reload} />}</CardState>
    </Card>
  );
}

function Form({ mailboxId, forwarding: f, onChanged, onRefresh }: { mailboxId: string; forwarding: Forwarding; onChanged: (f: Forwarding) => void; onRefresh: () => void }) {
  const waiting = f.addresses.filter((a) => !a.verified).map((a) => a.email);
  const [address, setAddress] = useState(f.address || waiting[0] || "");
  const [disposition, setDisposition] = useState<ForwardingDisposition>(f.disposition || ForwardingDisposition.KEEP);
  const { pending, error, done, change } = useChange();
  const save = (enabled: boolean) =>
    change(enabled ? "" : "已关闭转发。", async () => {
      const res = await write(() => mailboxes.updateForwarding({ mailboxId, enabled, address: enabled ? address : "", disposition }));
      onChanged(res.forwarding!);
    });
  const submit = (e: FormEvent) => {
    e.preventDefault();
    save(true);
  };
  return (
    <form className={FORM_CLASS} onSubmit={submit}>
      <p className="break-words text-sm">{f.enabled ? <>正在转发到 <strong>{f.address}</strong>。</> : "没有开启转发。"}</p>
      {waiting.length > 0 ? (
        <Notice kind="info">
          <span className="break-words">{waiting.join("、")} 还没有确认。请在那个邮箱里点击 Google 发来的链接，然后回到这里再次开启。</span>{" "}
          <button type="button" className="text-primary underline underline-offset-4" onClick={onRefresh}>刷新状态</button>
        </Notice>
      ) : null}
      <TextField label="转发到" type="email" value={address} maxLength={320} autoComplete="off" autoCapitalize="none" spellCheck={false} onChange={(e) => setAddress(e.target.value)} required />
      <Field label="这个邮箱里的原邮件">
        {(a) => (
          <select {...a} className={SELECT_CLASS} value={disposition} onChange={(e) => setDisposition(Number(e.target.value) as ForwardingDisposition)}>
            {COPY.map(([v, label]) => (
              <option key={v} value={v}>{label}</option>
            ))}
          </select>
        )}
      </Field>
      {done ? <Notice kind="success">{done}</Notice> : null}
      {error !== undefined ? <Problem error={error} /> : null}
      <div className="flex flex-wrap gap-2">
        <Button type="submit" variant="outline" disabled={pending}>{pending ? "正在保存…" : f.enabled ? "更新转发" : "开启转发"}</Button>
        {f.enabled ? <Button type="button" variant="outline" disabled={pending} onClick={() => save(false)}>关闭转发</Button> : null}
      </div>
    </form>
  );
}
