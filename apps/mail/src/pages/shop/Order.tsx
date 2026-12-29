import { useId, useState, type FormEvent, type ReactNode } from "react";
import { MailboxStatus } from "@kongken/api-client/bff/mail/v1/mailbox_pb";
import { PurchaseKind, type Offer } from "@kongken/api-client/bff/mail/v1/purchase_pb";
import { FORM_CLASS, Notice, TextField, useRunner } from "@kongken/account/ui";
import { Button } from "@kongken/ui/button";
import { useLoad } from "@kongken/mail-core/load";
import { reasonOf } from "@kongken/mail-core/reason";
import { Spinner } from "@/components/Layout";
import { day, Problem } from "@/components/mail";
import { Link, navigate } from "@/lib/router";
import { mailboxes, purchases, write } from "@/lib/rpc";
import { mailboxPath, PLANS_PATH, purchasePath, PURCHASES_PATH } from "@/lib/routes.ts";
import { checkoutTarget, money, refundPolicy } from "@/lib/shop.ts";
import { reasonText } from "@/lib/text.ts";
import { PAYMENTS_DOWN, unavailableText } from "./Plans";

const LINK = "rounded-sm text-sm text-primary underline-offset-4 outline-none hover:underline focus-visible:ring-[3px] focus-visible:ring-ring/50";

function Back({ to, children }: { to: string; children: ReactNode }) {
  return <Link to={to} className={`justify-self-start ${LINK}`}>{children}</Link>;
}

/** A new mailbox: its name, the years, and everything to know before paying. */
export function NewOrderPage({ planId }: { planId: string }) {
  const { state, reload } = useLoad(() => purchases.listOffers({}), [planId]);
  const back = <Back to={PLANS_PATH}>返回套餐</Back>;
  if (state.kind === "loading") return <Spinner />;
  if (state.kind === "failed")
    return (
      <div className="grid gap-4">
        {back}
        <Problem error={state.error} retry={reload} />
      </div>
    );
  const offer = state.value.offers.find((o) => o.planId === planId);
  return (
    <div className="grid max-w-xl gap-5">
      {back}
      <h1 className="text-xl font-semibold">{offer ? `购买${offer.name}` : "购买邮箱"}</h1>
      {!offer ? (
        <Notice kind="info">{reasonText("plan_not_for_sale")}</Notice>
      ) : !offer.available ? (
        <Notice kind="info">{unavailableText(offer.unavailableReason)}</Notice>
      ) : !state.value.paymentsAvailable ? (
        <Notice kind="error">{PAYMENTS_DOWN}</Notice>
      ) : (
        <OrderForm offer={offer} kind={PurchaseKind.NEW} onStale={reload} />
      )}
    </div>
  );
}

/** More years for a mailbox. */
export function RenewPage({ mailboxId }: { mailboxId: string }) {
  const { state, reload } = useLoad(async () => {
    const [box, offers] = await Promise.all([mailboxes.getMailbox({ mailboxId }), purchases.listOffers({ mailboxId })]);
    return { box: box.mailbox!, offers };
  }, [mailboxId]);
  const back = <Back to={mailboxPath(mailboxId)}>返回邮箱</Back>;
  if (state.kind === "loading") return <Spinner />;
  if (state.kind === "failed")
    return (
      <div className="grid gap-4">
        {back}
        <Problem error={state.error} retry={reload} />
      </div>
    );
  const { box, offers } = state.value;
  const offer = offers.offers[0];
  return (
    <div className="grid max-w-xl gap-5">
      {back}
      <h1 className="break-all text-xl font-semibold">续费 {box.email}</h1>
      {!offer ? (
        <Notice kind="info">{reasonText("not_renewable")}</Notice>
      ) : !offer.available ? (
        <div className="grid gap-2">
          <Notice kind="info">{unavailableText(offer.unavailableReason)}</Notice>
          {offer.unavailableReason === "purchase_pending" ? <Back to={PURCHASES_PATH}>查看购买记录</Back> : null}
        </div>
      ) : !offers.paymentsAvailable ? (
        <Notice kind="error">{PAYMENTS_DOWN}</Notice>
      ) : (
        <OrderForm offer={offer} kind={PurchaseKind.RENEW} mailboxId={mailboxId} currentEnd={day(box.expiresAt)} expired={box.status === MailboxStatus.EXPIRED} onStale={reload} />
      )}
    </div>
  );
}

type FormProps = { offer: Offer; kind: PurchaseKind; mailboxId?: string; currentEnd?: string; expired?: boolean; onStale: () => void };

function OrderForm({ offer, kind, mailboxId = "", currentEnd, expired = false, onStale }: FormProps) {
  const isNew = kind === PurchaseKind.NEW;
  const group = useId();
  // A changed form is a new request; pressing the button again repeats the same one.
  const [mutationId, setMutationId] = useState(() => crypto.randomUUID());
  const [local, setLocal] = useState("");
  const [years, setYears] = useState(offer.terms[0]?.years ?? 1);
  const [error, setError] = useState<unknown>();
  const { pending, run } = useRunner();
  const term = offer.terms.find((t) => t.years === years) ?? offer.terms[0];
  if (!term) return <Notice kind="info">{reasonText("term_too_long")}</Notice>;
  const changed = () => {
    setMutationId(crypto.randomUUID());
    setError(undefined);
  };
  const submit = (e: FormEvent) => {
    e.preventDefault();
    setError(undefined);
    void run(async () => {
      try {
        const res = await write(() =>
          purchases.createPurchase({ mutationId, kind, planId: isNew ? offer.planId : "", localPart: isNew ? local : "", mailboxId, years: term.years, expectedAmountMinor: term.amountMinor }),
        );
        const target = checkoutTarget(res.checkoutUrl);
        // Whatever comes back later, the page of the purchase is where to go on.
        navigate(purchasePath(res.purchase!.id), true);
        if (target) window.location.assign(target);
      } catch (err) {
        setError(err);
        setMutationId(crypto.randomUUID());
        if (["price_changed", "plan_not_for_sale", "domain_full"].includes(reasonOf(err))) onStale();
      }
    });
  };
  const wrongAddress = ["address_in_use", "invalid_local_part", "reserved_local_part"].includes(reasonOf(error)) ? reasonText(reasonOf(error)) : "";
  return (
    <form className={FORM_CLASS} onSubmit={submit} data-testid="order-form">
      {isNew ? (
        <TextField
          label="地址名"
          name="local-part"
          hint={`邮箱地址是“地址名@${offer.domain}”，开通后不能修改。`}
          value={local}
          error={wrongAddress}
          maxLength={64}
          autoComplete="off"
          autoCapitalize="none"
          autoCorrect="off"
          spellCheck={false}
          onChange={(e) => {
            setLocal(e.target.value);
            changed();
          }}
          required
        />
      ) : null}
      <fieldset className="grid gap-2">
        <legend className="mb-2 text-sm font-medium">购买年数</legend>
        {offer.terms.map((t) => (
          <label key={t.years} className="flex cursor-pointer items-center gap-3 rounded-md border bg-card px-3 py-2.5 text-sm has-checked:border-primary has-checked:bg-secondary has-focus-visible:ring-[3px] has-focus-visible:ring-ring/50">
            <input
              type="radio"
              name={group}
              value={t.years}
              checked={t.years === term.years}
              className="size-4 accent-primary"
              onChange={() => {
                setYears(t.years);
                changed();
              }}
            />
            <span className="flex-1">{t.years} 年</span>
            <span className="font-medium">{money(t.amountMinor, offer.currency)}</span>
          </label>
        ))}
      </fieldset>
      <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-4 gap-y-2 rounded-lg border bg-card p-4 text-sm" data-testid="order-summary">
        <dt className="text-muted-foreground">总价</dt>
        <dd className="text-right text-base font-semibold">{money(term.amountMinor, offer.currency)}</dd>
        {currentEnd && !expired ? (
          <>
            <dt className="text-muted-foreground">现在的到期日</dt>
            <dd className="text-right">{currentEnd}</dd>
          </>
        ) : null}
        <dt className="text-muted-foreground">{isNew ? "到期日" : "新的到期日"}</dt>
        <dd className="text-right font-medium">{day(term.expiresAt)}</dd>
        {isNew || expired ? <dd className="col-span-2 text-xs text-muted-foreground">有效期从付款到账{isNew ? "并开始开通" : ""}时计算，实际到期时间以届时为准。</dd> : null}
        <dt className="text-muted-foreground">退款</dt>
        <dd className="leading-relaxed">{refundPolicy(!isNew, expired)}</dd>
      </dl>
      {error !== undefined && !wrongAddress ? (
        <div className="grid gap-2">
          <Problem error={error} />
          {reasonOf(error) === "purchase_pending" ? <Back to={PURCHASES_PATH}>查看购买记录</Back> : null}
        </div>
      ) : null}
      <div className="grid gap-2">
        <Button type="submit" disabled={pending}>{pending ? "正在打开付款页…" : `去付款 ${money(term.amountMinor, offer.currency)}`}</Button>
        <p className="text-xs leading-relaxed text-muted-foreground">在 Stripe 的页面上用银行卡付款，我们不会接触你的卡号。一次性付款，到期不会自动续费。</p>
      </div>
    </form>
  );
}
