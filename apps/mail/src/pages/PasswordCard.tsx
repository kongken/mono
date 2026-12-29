import { useState, type FormEvent } from "react";
import type { Mailbox } from "@kongken/api-client/bff/mail/v1/mailbox_pb";
import { FORM_CLASS, Notice, PasswordField, useRunner } from "@kongken/account/ui";
import { Button } from "@kongken/ui/button";
import { Problem } from "@/components/mail";
import { mailboxes, write } from "@/lib/rpc";
import { passwordProblem } from "@/lib/text.ts";

/**
 * Sets the password of the Workspace account. It goes straight into the request, is cleared as soon as
 * the server answered, and is kept nowhere.
 */
export default function PasswordCard({ box, onChanged }: { box: Mailbox; onChanged: (box: Mailbox) => void }) {
  const [password, setPassword] = useState("");
  const [repeat, setRepeat] = useState("");
  const [problem, setProblem] = useState({ password: "", repeat: "" });
  const [error, setError] = useState<unknown>();
  const [saved, setSaved] = useState(false);
  const { pending, run } = useRunner();
  const first = !box.passwordSet;
  const submit = (e: FormEvent) => {
    e.preventDefault();
    const found = passwordProblem(password, repeat);
    setProblem(found);
    setSaved(false);
    setError(undefined);
    if (found.password || found.repeat) return;
    void run(async () => {
      try {
        const res = await write(() => mailboxes.setPassword({ mailboxId: box.id, password }));
        setSaved(true);
        onChanged(res.mailbox!);
      } catch (err) {
        setError(err);
      } finally {
        setPassword("");
        setRepeat("");
      }
    });
  };
  return (
    <section aria-labelledby="password-title" className="grid max-w-lg gap-3 rounded-lg border bg-card p-4">
      <h2 id="password-title" className="font-semibold">{first ? "设置邮箱密码" : "修改邮箱密码"}</h2>
      <p className="text-sm leading-relaxed text-muted-foreground">
        这是登录 Gmail 和邮件客户端用的密码，和 OzID 的登录密码无关。我们只把它转交给 Google，不保存，忘记后在这里重新设置即可。
      </p>
      {saved ? <Notice kind="success">{`密码已设置，可以用 ${box.email} 和新密码登录 Gmail 或其他邮件客户端了。`}</Notice> : null}
      {error !== undefined ? <Problem error={error} /> : null}
      <form className={FORM_CLASS} onSubmit={submit} noValidate>
        {/* Lets a password manager file the password under the mailbox, not the OzID account. */}
        <input type="text" name="username" autoComplete="username" value={box.email} readOnly hidden />
        <PasswordField label="新密码" name="new-password" autoComplete="new-password" hint="8 到 100 个字符，英文字母、数字和半角符号。" value={password} error={problem.password} onChange={(e) => setPassword(e.target.value)} required />
        <PasswordField label="再次输入新密码" name="repeat-password" autoComplete="new-password" value={repeat} error={problem.repeat} onChange={(e) => setRepeat(e.target.value)} required />
        <div>
          <Button type="submit" disabled={pending}>{pending ? "正在提交…" : first ? "设置密码" : "修改密码"}</Button>
        </div>
      </form>
    </section>
  );
}
