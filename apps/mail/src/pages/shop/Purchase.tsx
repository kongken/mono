import { useEffect, useRef, useState, type ReactNode } from "react";
import { Code, ConnectError } from "@connectrpc/connect";
import { timestampDate } from "@bufbuild/protobuf/wkt";
import { MailboxStatus } from "@kongken/api-client/bff/mail/v1/mailbox_pb";
import { PurchaseKind, type Purchase } from "@kongken/api-client/bff/mail/v1/purchase_pb";
import { Notice } from "@kongken/account/ui";
import { Button } from "@kongken/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@kongken/ui/dialog";
import { cn } from "@kongken/ui/utils";
import { useLoad } from "@kongken/mail-core/load";
import { stageOf, type Stage } from "@kongken/mail-core/status";
import { useChange } from "@/components/Card";
import { Spinner } from "@/components/Layout";
import { day, Problem, usePolling } from "@/components/mail";
import { Link } from "@/lib/router";
import { purchases, write } from "@/lib/rpc";
import { mailboxPath, PLANS_PATH, PURCHASES_PATH } from "@/lib/routes.ts";
import { checkoutTarget, isMoving, money, shownStage, STAGE_LABEL, whyText } from "@/lib/shop.ts";

const POLL_MS = 3000;
/** After this long "a few seconds" is not true any more, and the page says so. */
const SLOW_MS = 30_000;

export const kindLabel = (p: Purchase) => (p.kind === PurchaseKind.RENEW ? "续费" : "新购");

export function StageBadge({ stage }: { stage: Stage }) {
  const tone = stage === "completed" ? "bg-secondary text-secondary-foreground" : stage === "waiting" ? "bg-primary/10 text-primary" : "bg-muted text-muted-foreground";
  return <span className={cn("inline-flex shrink-0 items-center whitespace-nowrap rounded-full px-2 py-0.5 text-xs font-medium", tone)}>{STAGE_LABEL[stage]}</span>;
}

const LINK = "rounded-sm text-sm text-primary underline-offset-4 outline-none hover:underline focus-visible:ring-[3px] focus-visible:ring-ring/50";

/**
 * What became of a purchase. The page only looks: neither opening it nor coming back from the checkout
 * page delivers anything, so it can be left at any time.
 */
export default function PurchasePage({ id, returned }: { id: string; returned: boolean }) {
  const last = useRef<Purchase>(undefined);
  const { state, reload, put } = useLoad(async () => {
    try {
      last.current = (await purchases.getPurchase({ purchaseId: id })).purchase!;
    } catch (e) {
      // One failed look while waiting says nothing about the payment: keep what is known.
      if (!last.current || ConnectError.from(e).code === Code.Unauthenticated) throw e;
    }
    return last.current;
  }, [id]);
  const stage = state.kind === "ready" ? shownStage(stageOf(state.value.state), returned) : undefined;
  usePolling(stage !== undefined && isMoving(stage), reload, POLL_MS);
  const [slow, setSlow] = useState(false);
  useEffect(() => {
    setSlow(false);
    if (stage !== "confirming") return;
    const timer = window.setTimeout(() => setSlow(true), SLOW_MS);
    return () => window.clearTimeout(timer);
  }, [stage]);
  const back = <Link to={PURCHASES_PATH} className={`justify-self-start ${LINK}`}>返回购买记录</Link>;
  if (state.kind === "loading") return <Spinner />;
  if (state.kind === "failed" || !stage)
    return (
      <div className="grid gap-4">
        {back}
        <Problem error={state.kind === "failed" ? state.error : undefined} retry={reload} texts={{ not_found: "没有找到这笔购买。" }} />
      </div>
    );
  const p = state.value;
  return (
    <div className="grid max-w-xl gap-5" data-testid="purchase" data-stage={stage}>
      {back}
      <div className="flex flex-wrap items-center gap-3">
        <h1 className="break-all text-xl font-semibold">
          {kindLabel(p)} {p.email}
        </h1>
        <StageBadge stage={stage} />
      </div>
      <div aria-live="polite">
        <Status p={p} stage={stage} slow={slow} />
      </div>
      <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-4 gap-y-2 rounded-lg border bg-card p-4 text-sm">
        <Row name="套餐">{`${p.planName}，${p.years} 年`}</Row>
        <Row name="金额">{money(p.amountMinor, p.currency)}</Row>
        <Row name="下单时间">{day(p.createdAt)}</Row>
        {p.periodEndsAt && (stage === "completed" || stage === "provisioning") ? <Row name="有效期到">{day(p.periodEndsAt)}</Row> : null}
      </dl>
      {stage === "waiting" ? <Unpaid p={p} onChanged={put} onStale={reload} /> : null}
      {stage === "completed" && p.mailboxId ? (
        <Link to={mailboxPath(p.mailboxId)} className={`justify-self-start ${LINK}`}>{p.kind === PurchaseKind.NEW ? "设置邮箱密码" : "打开邮箱"}</Link>
      ) : null}
      {(stage === "closed" || stage === "refunded") && p.kind === PurchaseKind.NEW ? <Link to={PLANS_PATH} className={`justify-self-start ${LINK}`}>重新选择套餐</Link> : null}
    </div>
  );
}

function Row({ name, children }: { name: string; children: ReactNode }) {
  return (
    <>
      <dt className="text-muted-foreground">{name}</dt>
      <dd className="break-words text-right">{children}</dd>
    </>
  );
}

const clock = new Intl.DateTimeFormat("zh-CN", { hour: "2-digit", minute: "2-digit", hour12: false });

function Status({ p, stage, slow }: { p: Purchase; stage: Stage; slow: boolean }) {
  const why = whyText(p.reason);
  switch (stage) {
    case "waiting":
      return <Notice kind="info">{`还没有收到付款。${p.kind === PurchaseKind.NEW ? "这个地址" : "这次续费"}会为你保留到 ${p.reservedUntil ? clock.format(timestampDate(p.reservedUntil)) : "一小时后"}，过时自动关闭，不会扣款。`}</Notice>;
    case "confirming":
      return (
        <Notice kind="info">
          {slow ? "确认比平时慢一些。你可以离开这个页面，付款确认后会自动处理，随时可以在购买记录里查看结果。请不要再次付款；如果你没有完成付款，这笔购买会自动关闭，不会扣款。" : "正在确认付款，通常只需要几秒。这个页面会自动更新，不需要再次付款。"}
        </Notice>
      );
    case "provisioning":
      if (p.mailboxStatus === MailboxStatus.FAILED) return <Notice kind="error">付款已经收到，但开通遇到了问题，管理员会处理。不需要再次付款；如果一直没有开通，可以联系管理员退款。</Notice>;
      return <Notice kind="info">付款已经收到，正在开通邮箱，通常几分钟内完成。你可以离开这个页面，开通后会出现在“我的邮箱”里。</Notice>;
    case "completed":
      return <Notice kind="success">{p.kind === PurchaseKind.NEW ? "邮箱已经开通。设置密码后就可以登录 Gmail 或其他邮件客户端。" : `续费成功，有效期到 ${day(p.periodEndsAt)}。`}</Notice>;
    case "closed":
      return <Notice kind="info">{`${why ? `${why}，` : ""}这笔购买已关闭，没有扣款。`}</Notice>;
    case "refunding":
      return <Notice kind="error">{`${why ? `${why}，` : ""}这次购买没有成功，正在全额退款。退款会原路退回，到账时间取决于发卡银行。`}</Notice>;
    case "refunded":
      return <Notice kind="info">{`${why ? `${why}，` : ""}这笔购买已全额退款。退款原路退回，到账时间取决于发卡银行。`}</Notice>;
  }
}

/** Going on with the payment, or giving it up. */
function Unpaid({ p, onChanged, onStale }: { p: Purchase; onChanged: (p: Purchase) => void; onStale: () => void }) {
  const { pending, error, change } = useChange();
  const [asking, setAsking] = useState(false);
  const [blocked, setBlocked] = useState(false);
  const pay = () =>
    change("", async () => {
      setBlocked(false);
      const res = await write(() => purchases.resumeCheckout({ purchaseId: p.id }));
      const target = checkoutTarget(res.checkoutUrl);
      if (target) return window.location.assign(target);
      // No page to pay at: the purchase has moved on, or the address was not Stripe's.
      if (res.checkoutUrl) setBlocked(true);
      onChanged(res.purchase!);
    });
  const cancel = () =>
    change("", async () => {
      try {
        onChanged((await write(() => purchases.cancelPurchase({ purchaseId: p.id }))).purchase!);
      } catch (e) {
        onStale();
        throw e;
      } finally {
        setAsking(false);
      }
    });
  return (
    <div className="grid gap-3">
      {error !== undefined ? <Problem error={error} /> : null}
      {blocked ? <Notice kind="error">付款页的地址不正确，没有跳转。请联系管理员。</Notice> : null}
      <div className="flex flex-wrap gap-2">
        <Button type="button" disabled={pending} onClick={pay}>{pending ? "正在处理…" : "继续付款"}</Button>
        <Button type="button" variant="outline" disabled={pending} onClick={() => setAsking(true)}>取消购买</Button>
      </div>
      <Dialog open={asking} onOpenChange={setAsking}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>取消这次购买？</DialogTitle>
            <DialogDescription className="break-words">{`付款页会立即失效${p.kind === PurchaseKind.NEW ? `，${p.email} 不再为你保留` : ""}。如果付款刚好已经完成，会按付款成功处理。`}</DialogDescription>
          </DialogHeader>
          <Button type="button" variant="destructive" disabled={pending} onClick={cancel}>{pending ? "正在取消…" : "取消购买"}</Button>
        </DialogContent>
      </Dialog>
    </div>
  );
}
