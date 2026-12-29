import { useState, type FormEvent } from "react";
import type { Mailbox } from "@kongken/api-client/bff/mail/v1/mailbox_pb";
import { FORM_CLASS, Notice, TextField } from "@kongken/account/ui";
import { Button } from "@kongken/ui/button";
import { Card, useChange } from "@/components/Card";
import { Problem } from "@/components/mail";
import { mailboxes, write } from "@/lib/rpc";

export default function NameCard({ box, onChanged }: { box: Mailbox; onChanged: (box: Mailbox) => void }) {
  const [family, setFamily] = useState(box.familyName);
  const [given, setGiven] = useState(box.givenName);
  const { pending, error, done, change } = useChange();
  const submit = (e: FormEvent) => {
    e.preventDefault();
    change("姓名已修改，Google 可能需要一段时间才会在各处更新。", async () => {
      const res = await write(() => mailboxes.updateName({ mailboxId: box.id, givenName: given, familyName: family }));
      onChanged(res.mailbox!);
    });
  };
  return (
    <Card title="姓名" hint="收件人看到的发件人名字。">
      <form className={FORM_CLASS} onSubmit={submit}>
        <div className="grid grid-cols-2 gap-3">
          <TextField label="姓" name="family-name" value={family} maxLength={60} onChange={(e) => setFamily(e.target.value)} required />
          <TextField label="名" name="given-name" value={given} maxLength={60} onChange={(e) => setGiven(e.target.value)} required />
        </div>
        {done ? <Notice kind="success">{done}</Notice> : null}
        {error !== undefined ? <Problem error={error} /> : null}
        <div>
          <Button type="submit" variant="outline" disabled={pending}>{pending ? "正在保存…" : "保存姓名"}</Button>
        </div>
      </form>
    </Card>
  );
}
