import { useEffect, useState, type FormEvent } from "react";
import type { AdminPayment, RefundTerms } from "@kongken/api-client/bff/billing/v1/admin_pb";
import { Field, FORM_CLASS, Notice, useRunner } from "@kongken/account/ui";
import { useLoad } from "@kongken/mail-core/load";
import { Button } from "@kongken/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@kongken/ui/dialog";
import { BillingProblem, billingReasonOf, PaymentBadges } from "@/components/billing";
import { Spinner } from "@/components/Layout";
import { Empty, Item, Table, when } from "@/components/mail";
import { Badge, Textarea } from "@/components/metro/ui";
import { Problem } from "@/components/Problem";
import { attentionText, closeText, deliveryText, payStateOf, REFUND_LABEL, refundEffect, refundOffer, refundReasonText, refundStateOf, resultText, settlementKind } from "@/lib/billing-text.ts";
import { price } from "@/lib/mail-text.ts";
import { isNotFound } from "@/lib/metro-errors";
import { Link } from "@/lib/router";
import { billingAdmin, write } from "@/lib/rpc";
import { billingPathOf, mailboxPathOf } from "@/lib/routes.ts";
import { useRoles } from "@/lib/session";
import { BillingAudit } from "./BillingAuditPage";

export default function PaymentPage({ id }: { id: string }) {
  const { state, reload } = useLoad(() => billingAdmin.getPayment({ paymentId: id }), [id]);
  const roles = useRoles();
  const [refunding, setRefunding] = useState(false);
  const [error, setError] = useState<unknown>();
  const { pending, run } = useRunner();
  const loaded = state.kind === "ready" ? state.value.payment : undefined;
  // A refund on its way, or a result on its way to the product: it moves on without a click.
  const waiting =
    loaded !== undefined &&
    ((payStateOf(loaded.payment!.status) === "paid" && loaded.refunds.some((r) => refundStateOf(r.status) !== "failed")) || loaded.settlements.some((s) => !s.ackedAt && s.result !== "mismatch"));
  useEffect(() => {
    if (!waiting) return;
    const timer = window.setInterval(reload, 4000);
    return () => window.clearInterval(timer);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [waiting]);

  const back = (
    <Link to={billingPathOf("payments")} className="justify-self-start text-sm text-primary underline-offset-4 hover:underline">返回支付单列表</Link>
  );
  if (state.kind === "loading") return <Spinner />;
  if (state.kind === "failed")
    return (
      <div className="grid gap-4">
        {back}
        {isNotFound(state.error) ? <Notice kind="info">没有找到这笔支付单。</Notice> : <Problem error={state.error} retry={reload} />}
      </div>
    );
  const p = state.value.payment!;
  const terms = state.value.terms;
  const pay = p.payment!;
  const offer = refundOffer({ state: payStateOf(pay.status), refunds: p.refunds.map((r) => refundStateOf(r.status)), terms });
  const retry = (settlementId: string) =>
    void run(async () => {
      setError(undefined);
      try {
        await write(() => billingAdmin.retrySettlement({ settlementId }));
      } catch (err) {
        setError(err);
      }
      reload();
    });
  return (
    <div className="grid gap-5">
      {back}
      <div className="flex flex-wrap items-center gap-3">
        <h1 className="text-xl font-semibold">{price(pay.amountMinor, pay.currency)}</h1>
        <PaymentBadges payment={p} />
        {waiting ? <span role="status" className="text-sm text-muted-foreground">正在处理，会自动更新</span> : null}
      </div>
      {p.attention.map((a) => (
        <Notice key={a} kind="error">{attentionText(a)}</Notice>
      ))}
      <dl className="grid gap-x-6 gap-y-3 rounded-lg border bg-card p-4 text-sm sm:grid-cols-2">
        <Item label="支付单"><Code>{pay.id}</Code></Item>
        <Item label="购买单（OzMail）"><Code>{pay.reference}</Code></Item>
        <Item label="用户 ID">{p.userId ? <Code>{p.userId}</Code> : "（账号已注销）"}</Item>
        <Item label="登记时间">{when(p.createdAt)}</Item>
        <Item label="付款时间">{when(pay.paidAt)}</Item>
        <Item label="关闭原因">{closeText(p.closeReason)}</Item>
        <Item label="Stripe 会话"><Code>{p.providerSessionId || "—"}</Code></Item>
        <Item label="Stripe 付款"><Code>{p.providerPaymentId || "—"}</Code></Item>
        <Item label="Stripe 已退金额">{price(p.refundedMinor, pay.currency)}</Item>
        <Item label="争议">{p.disputeStatus || "没有"}</Item>
      </dl>

      <section aria-labelledby="pay-terms" className="grid gap-3">
        <h2 id="pay-terms" className="font-semibold">交付与退款条件</h2>
        {terms ? <Terms terms={terms} canOpenMailbox={roles.includes("mail-admin")} /> : <Notice kind="info">现在无法向产品核对这笔购买，暂时不能退款。</Notice>}
        {offer.ok ? (
          <div>
            <Button type="button" variant="outline" onClick={() => setRefunding(true)}>全额退款</Button>
          </div>
        ) : offer.why && terms ? (
          <p className="text-sm text-muted-foreground">{offer.why}</p>
        ) : null}
      </section>

      <section aria-labelledby="pay-refunds" className="grid gap-3">
        <h2 id="pay-refunds" className="font-semibold">退款</h2>
        <Table label="退款" head={["时间", "状态", "金额", "原因", "说明", "Stripe 退款"]}>
          {p.refunds.length === 0 ? <Empty span={6}>没有退款。</Empty> : null}
          {p.refunds.map((r) => {
            const s = refundStateOf(r.status);
            return (
              <tr key={r.id} className="border-b last:border-0">
                <td className="whitespace-nowrap px-3 py-2">{when(r.createdAt)}</td>
                <td className="px-3 py-2">
                  <Badge tone={s === "failed" ? "bad" : s === "succeeded" ? "ok" : "muted"}>{REFUND_LABEL[s]}</Badge>
                  {r.lastErrorCode ? <span className="ml-2 font-mono text-xs">{r.lastErrorCode}</span> : null}
                </td>
                <td className="whitespace-nowrap px-3 py-2">{price(r.amountMinor, pay.currency)}</td>
                <td className="px-3 py-2" title={r.requestedBy}>{refundReasonText(r.reasonCode)}</td>
                <td className="break-words px-3 py-2">{r.note || "—"}</td>
                <td className="px-3 py-2"><Code>{r.providerRefundId || "—"}</Code></td>
              </tr>
            );
          })}
        </Table>
      </section>

      <section aria-labelledby="pay-settlements" className="grid gap-3">
        <h2 id="pay-settlements" className="font-semibold">交付</h2>
        {error !== undefined ? <BillingProblem error={error} /> : null}
        <Table label="交付" head={["结果", "产品的答复", "次数", "接收时间", "下次重试", ""]}>
          {p.settlements.length === 0 ? <Empty span={6}>还没有要交付的结果。</Empty> : null}
          {p.settlements.map((s) => (
            <tr key={s.id} className="border-b last:border-0">
              <th scope="row" className="whitespace-nowrap px-3 py-2 font-medium">{settlementKind(s.kind)}</th>
              <td className="px-3 py-2">{resultText(s.result)}{s.reason ? `（${deliveryText(s.reason)}）` : ""}</td>
              <td className="px-3 py-2">{s.attempts}</td>
              <td className="whitespace-nowrap px-3 py-2">{when(s.ackedAt)}</td>
              <td className="whitespace-nowrap px-3 py-2">{s.ackedAt ? "—" : when(s.nextRunAt)}</td>
              <td className="px-3 py-2 text-right">
                {s.ackedAt ? null : (
                  <Button type="button" size="sm" variant="ghost" disabled={pending} onClick={() => retry(s.id)}>重新交付</Button>
                )}
              </td>
            </tr>
          ))}
        </Table>
      </section>

      <section aria-labelledby="pay-audit" className="grid gap-3">
        <h2 id="pay-audit" className="font-semibold">操作记录</h2>
        <BillingAudit key={String(p.revision)} target={`payment:${pay.id}`} action="" />
      </section>

      <Dialog open={refunding} onOpenChange={setRefunding}>
        <DialogContent>
          {refunding && terms ? (
            <RefundForm
              payment={p}
              terms={terms}
              onClose={(changed) => {
                setRefunding(false);
                if (changed) reload();
              }}
            />
          ) : null}
        </DialogContent>
      </Dialog>
    </div>
  );
}

const Code = ({ children }: { children: string }) => <span className="break-all font-mono text-xs">{children}</span>;

function Terms({ terms: t, canOpenMailbox }: { terms: RefundTerms; canOpenMailbox: boolean }) {
  return (
    <dl className="grid gap-x-6 gap-y-3 rounded-lg border bg-card p-4 text-sm sm:grid-cols-2">
      <Item label="购买内容">{!t.known ? "产品里没有对应的购买" : t.renewal ? "续费" : "新邮箱"}</Item>
      <Item label="是否已交付">{t.delivered ? "已交付" : "没有交付"}</Item>
      <Item label="退款政策">
        <Badge tone={t.withinPolicy ? "ok" : "bad"}>{t.withinPolicy ? "在政策期限内" : "已超出政策期限"}</Badge>
        {t.policyEndsAt ? <span className="ml-2">{`期限 ${when(t.policyEndsAt)}`}</span> : null}
      </Item>
      {t.mailboxId ? (
        <Item label="邮箱">
          {canOpenMailbox ? <Link to={mailboxPathOf(t.mailboxId)} className="text-primary underline-offset-4 hover:underline">在“邮箱”分区查看</Link> : <Code>{t.mailboxId}</Code>}
        </Item>
      ) : null}
    </dl>
  );
}

/** A full refund: a reason always, and outside the policy one more explicit yes. */
function RefundForm({ payment: p, terms, onClose }: { payment: AdminPayment; terms: RefundTerms; onClose: (changed: boolean) => void }) {
  const [note, setNote] = useState("");
  const [confirmed, setConfirmed] = useState(false);
  // The policy can end while the form is open: the server says so, and the form asks then.
  const [outside, setOutside] = useState(!terms.withinPolicy);
  const [error, setError] = useState<unknown>();
  const { pending, run } = useRunner();
  const amount = price(p.payment!.amountMinor, p.payment!.currency);
  const submit = (e: FormEvent) => {
    e.preventDefault();
    void run(async () => {
      setError(undefined);
      try {
        await write(() => billingAdmin.refundPayment({ paymentId: p.payment!.id, expectedRevision: p.revision, note: note.trim(), confirmOutsidePolicy: outside && confirmed }));
        onClose(true);
      } catch (err) {
        if (billingReasonOf(err) === "outside_policy") setOutside(true);
        setError(err);
      }
    });
  };
  return (
    <>
      <DialogHeader>
        <DialogTitle>{`全额退款 ${amount}？`}</DialogTitle>
        <DialogDescription>{`${refundEffect(terms)}退款原路退回，到账时间由发卡行决定。`}</DialogDescription>
      </DialogHeader>
      <form className={FORM_CLASS} onSubmit={submit}>
        <Field label="退款原因" hint="只有管理员能看到。不要写邮箱地址或卡号。">
          {(a) => <Textarea {...a} value={note} maxLength={500} required onChange={(e) => setNote(e.target.value)} />}
        </Field>
        {outside ? (
          <label className="flex items-start gap-2 text-sm">
            <input type="checkbox" checked={confirmed} required onChange={(e) => setConfirmed(e.target.checked)} className="mt-0.5 size-4 accent-primary" />
            这笔购买已超出退款政策期限，我确认仍要全额退款
          </label>
        ) : null}
        {error !== undefined ? <BillingProblem error={error} /> : null}
        <div className="flex justify-end gap-2">
          <Button type="button" variant="outline" onClick={() => onClose(error !== undefined)}>返回</Button>
          <Button type="submit" variant="destructive" disabled={pending || !note.trim() || (outside && !confirmed)}>{pending ? "正在提交…" : "确认退款"}</Button>
        </div>
      </form>
    </>
  );
}
