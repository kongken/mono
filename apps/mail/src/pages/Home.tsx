import { timestampDate } from "@bufbuild/protobuf/wkt";
import { MailboxStatus, type Mailbox } from "@kongken/api-client/bff/mail/v1/mailbox_pb";
import { Notice } from "@kongken/account/ui";
import { useLoad } from "@kongken/mail-core/load";
import { stateOf } from "@kongken/mail-core/status";
import { Spinner } from "@/components/Layout";
import { day, Problem, StateBadge, usePolling } from "@/components/mail";
import { Link } from "@/lib/router";
import { mailboxes } from "@/lib/rpc";
import { mailboxPath, mailPath, PLANS_PATH } from "@/lib/routes.ts";
import { useShopOpen } from "@/lib/shop-context";
import { expiryNotice, STATE_HINT } from "@/lib/text.ts";

export default function HomePage() {
  const { state, reload } = useLoad(async () => (await mailboxes.listMailboxes({})).mailboxes, []);
  usePolling(state.kind === "ready" && state.value.some((m) => m.status === MailboxStatus.PROVISIONING), reload);
  const shopOpen = useShopOpen();
  return (
    <section className="grid gap-4" aria-labelledby="mailboxes-title">
      <h1 id="mailboxes-title" className="text-xl font-semibold">我的邮箱</h1>
      {state.kind === "loading" ? <Spinner /> : null}
      {state.kind === "failed" ? <Problem error={state.error} retry={reload} /> : null}
      {state.kind === "ready" && state.value.length === 0 ? (
        <Notice kind="info">
          {shopOpen ? (
            <>
              你还没有邮箱。可以<Link to={PLANS_PATH} className="font-medium text-primary underline underline-offset-4">自己购买</Link>，也可以由管理员发放，开通后会出现在这里。
            </>
          ) : (
            "你还没有邮箱。邮箱由管理员发放，发放后会出现在这里。"
          )}
        </Notice>
      ) : null}
      {state.kind === "ready" && state.value.length > 0 ? (
        <ul className="grid gap-3 sm:grid-cols-2" data-testid="mailboxes">
          {state.value.map((m) => (
            <Card key={m.id} box={m} shopOpen={shopOpen} />
          ))}
        </ul>
      ) : null}
    </section>
  );
}

function Card({ box, shopOpen }: { box: Mailbox; shopOpen: boolean }) {
  const s = stateOf(box.status);
  const soon = s === "active" && box.expiresAt ? expiryNotice(timestampDate(box.expiresAt), new Date()) : undefined;
  return (
    <li className="grid content-start gap-2 rounded-lg border bg-card p-4">
      <div className="flex items-start justify-between gap-3">
        <h2 className="min-w-0 break-all font-medium">
          <Link to={mailboxPath(box.id)} className="rounded-sm text-primary underline-offset-4 outline-none hover:underline focus-visible:ring-[3px] focus-visible:ring-ring/50">{box.email}</Link>
        </h2>
        <StateBadge status={box.status} />
      </div>
      <p className="text-sm text-muted-foreground">{s === "active" ? `有效期到 ${day(box.expiresAt)}` : s === "expired" && shopOpen ? "邮箱已到期并停用，邮件还在。打开邮箱查看怎样恢复。" : STATE_HINT[s]}</p>
      {s === "active" && !box.passwordSet ? <p className="text-sm font-medium">还没有设置密码，设置后才能登录。</p> : null}
      {s === "active" ? (
        <Link to={mailPath(box.id)} className="justify-self-start rounded-sm text-sm text-primary underline-offset-4 outline-none hover:underline focus-visible:ring-[3px] focus-visible:ring-ring/50">读信</Link>
      ) : null}
      {soon ? <p className={soon.urgent ? "text-sm text-destructive" : "text-sm"}>{soon.text}</p> : null}
    </li>
  );
}
