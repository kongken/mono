import { Notice } from "@kongken/account/ui";
import { useLoad } from "@kongken/mail-core/load";
import { Spinner } from "@/components/Layout";
import { Problem } from "@/components/mail";
import { Link } from "@/lib/router";
import { purchases } from "@/lib/rpc";
import { planPath, PURCHASES_PATH } from "@/lib/routes.ts";
import { money } from "@/lib/shop.ts";
import { reasonText } from "@/lib/text.ts";

export const PAYMENTS_DOWN = "付款服务暂时不可用，现在不能购买和续费，请稍后再来。读信和邮箱设置不受影响。";

/** Why an offer cannot be bought right now. A full domain is about the shop here, not about a custom domain. */
export const unavailableText = (reason: string) => (reason === "domain_full" ? "名额已满，暂时不能购买。" : reasonText(reason) || "暂时不能购买。");

export default function PlansPage() {
  const { state, reload } = useLoad(() => purchases.listOffers({}), []);
  return (
    <section className="grid gap-4" aria-labelledby="plans-title">
      <div className="flex flex-wrap items-baseline justify-between gap-3">
        <h1 id="plans-title" className="text-xl font-semibold">购买邮箱</h1>
        <Link to={PURCHASES_PATH} className="rounded-sm text-sm text-primary underline-offset-4 outline-none hover:underline focus-visible:ring-[3px] focus-visible:ring-ring/50">购买记录</Link>
      </div>
      {state.kind === "loading" ? <Spinner /> : null}
      {state.kind === "failed" ? <Problem error={state.error} retry={reload} /> : null}
      {state.kind === "ready" && (!state.value.enabled || state.value.offers.length === 0) ? <Notice kind="info">现在没有可以购买的邮箱。邮箱也可以由管理员发放，请联系管理员。</Notice> : null}
      {state.kind === "ready" && state.value.enabled && state.value.offers.length > 0 ? (
        <>
          {!state.value.paymentsAvailable ? <Notice kind="error">{PAYMENTS_DOWN}</Notice> : null}
          <ul className="grid gap-3 sm:grid-cols-2" data-testid="plans">
            {state.value.offers.map((o) => {
              const open = o.available && state.value.paymentsAvailable;
              return (
                <li key={o.planId} className="grid content-start gap-2 rounded-lg border bg-card p-4">
                  <h2 className="font-medium">{o.name}</h2>
                  <p className="text-lg font-semibold">
                    {money(o.priceMinor, o.currency)}
                    <span className="text-sm font-normal text-muted-foreground"> / 年</span>
                  </p>
                  <p className="break-all text-sm text-muted-foreground">邮箱地址是“你选的名字@{o.domain}”。</p>
                  {open ? (
                    <Link to={planPath(o.planId)} className="mt-1 inline-flex h-9 items-center justify-self-start rounded-md bg-primary px-4 text-sm font-medium text-primary-foreground outline-none hover:bg-primary/90 focus-visible:ring-[3px] focus-visible:ring-ring/50">
                      购买{o.name}
                    </Link>
                  ) : !o.available ? (
                    <p className="text-sm font-medium">{unavailableText(o.unavailableReason)}</p>
                  ) : null}
                </li>
              );
            })}
          </ul>
        </>
      ) : null}
    </section>
  );
}
