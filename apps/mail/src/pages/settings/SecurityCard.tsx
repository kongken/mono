import { useState } from "react";
import type { AppToken } from "@kongken/api-client/bff/mail/v1/mailbox_pb";
import { Notice } from "@kongken/account/ui";
import { Button } from "@kongken/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@kongken/ui/dialog";
import { useLoad } from "@kongken/mail-core/load";
import { Card, CardState, useChange } from "@/components/Card";
import { Problem } from "@/components/mail";
import { mailboxes, write } from "@/lib/rpc";

export default function SecurityCard({ mailboxId }: { mailboxId: string }) {
  return (
    <Card title="安全">
      <TwoStep mailboxId={mailboxId} />
      <SignOut mailboxId={mailboxId} />
      <Apps mailboxId={mailboxId} />
    </Card>
  );
}

function TwoStep({ mailboxId }: { mailboxId: string }) {
  const { state, reload } = useLoad(() => mailboxes.getTwoStepStatus({ mailboxId }), [mailboxId]);
  return (
    <div className="grid gap-1">
      <h3 className="text-sm font-medium">两步验证</h3>
      <CardState state={state} retry={reload}>
        {(s) => (
          <p className="text-sm text-muted-foreground">
            {s.enrolled ? "已开启。" : s.enforced ? "还没有开启，而且管理员要求必须开启。" : "还没有开启。"}请登录这个邮箱的 Google 账号管理两步验证。
          </p>
        )}
      </CardState>
    </div>
  );
}

function SignOut({ mailboxId }: { mailboxId: string }) {
  const [asking, setAsking] = useState(false);
  const { pending, error, done, change } = useChange();
  return (
    <div className="grid gap-2 border-t pt-3">
      <h3 className="text-sm font-medium">退出所有设备</h3>
      <p className="text-sm text-muted-foreground">结束这个邮箱在所有浏览器和设备上的登录。怀疑别人登录过时，请先修改密码，再退出所有设备。</p>
      {done ? <Notice kind="success">{done}</Notice> : null}
      {error !== undefined ? <Problem error={error} /> : null}
      <div>
        <Button type="button" variant="outline" disabled={pending} onClick={() => setAsking(true)}>{pending ? "正在退出…" : "退出所有设备"}</Button>
      </div>
      <Dialog open={asking} onOpenChange={setAsking}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>退出所有设备？</DialogTitle>
            <DialogDescription>所有登录了这个邮箱的 Gmail 网页和设备都需要重新登录。OzMail 网页不受影响。</DialogDescription>
          </DialogHeader>
          <div className="flex justify-end gap-2">
            <Button type="button" variant="outline" onClick={() => setAsking(false)}>返回</Button>
            <Button
              type="button"
              onClick={() => {
                setAsking(false);
                change("已退出所有设备。", async () => void (await write(() => mailboxes.signOut({ mailboxId }))));
              }}
            >
              确认退出
            </Button>
          </div>
        </DialogContent>
      </Dialog>
    </div>
  );
}

function Apps({ mailboxId }: { mailboxId: string }) {
  const { state, reload } = useLoad(async () => (await mailboxes.listAppTokens({ mailboxId })).tokens, [mailboxId]);
  const { pending, error, done, change } = useChange();
  const revoke = (t: AppToken) =>
    change(`已撤销 ${t.name || t.clientId} 的访问。`, async () => {
      await write(() => mailboxes.revokeAppToken({ mailboxId, clientId: t.clientId }));
      reload();
    });
  return (
    <div className="grid gap-2 border-t pt-3">
      <h3 className="text-sm font-medium">第三方应用</h3>
      <CardState state={state} retry={reload}>
        {(tokens) =>
          tokens.length === 0 ? (
            <p className="text-sm text-muted-foreground">没有第三方应用可以访问这个邮箱的账号。</p>
          ) : (
            <ul aria-label="第三方应用" className="divide-y rounded-md border">
              {tokens.map((t) => (
                <li key={t.clientId} className="flex items-center gap-3 px-3 py-2">
                  <span className="grid min-w-0 flex-1">
                    <span className="truncate text-sm">{t.name || t.clientId}</span>
                    <span className="truncate text-xs text-muted-foreground" title={t.scopes.join("\n")}>{t.scopes.length} 项权限</span>
                  </span>
                  <Button type="button" size="sm" variant="outline" disabled={pending} aria-label={`撤销 ${t.name || t.clientId}`} onClick={() => revoke(t)}>撤销</Button>
                </li>
              ))}
            </ul>
          )
        }
      </CardState>
      {done ? <Notice kind="success">{done}</Notice> : null}
      {error !== undefined ? <Problem error={error} /> : null}
    </div>
  );
}
