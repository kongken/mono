// Buying and renewing: the words and the small rules behind them. Pure, so node:test can cover it.

import type { Stage } from "@kongken/mail-core/status";

/** An amount in the smallest unit of its currency, such as US$43.21. */
export function money(minor: bigint | number, currency: string): string {
  return new Intl.NumberFormat("zh-CN", { style: "currency", currency: currency || "USD" }).format(Number(minor) / 100);
}

/** The host of the hosted checkout page. The browser is sent nowhere else to pay. */
const CHECKOUT_HOST = "checkout.stripe.com";

/** The address to pay at, or undefined for anything that is not Stripe's checkout page over HTTPS. */
export function checkoutTarget(raw: string): string | undefined {
  let url: URL;
  try {
    url = new URL(raw);
  } catch {
    return undefined;
  }
  return url.protocol === "https:" && url.host === CHECKOUT_HOST && !url.username && !url.password ? url.href : undefined;
}

/**
 * What the page shows. The browser comes back from the checkout page before the server has heard about
 * the payment: `returned` shows that as being confirmed, so nobody is led to pay a second time.
 */
export const shownStage = (stage: Stage, returned: boolean): Stage => (stage === "waiting" && returned ? "confirming" : stage);

export const STAGE_LABEL: Record<Stage, string> = {
  waiting: "等待付款", confirming: "确认中", provisioning: "开通中", completed: "已完成", closed: "已关闭", refunding: "退款中", refunded: "已退款",
};

/** Whether the page has to look again: these end by themselves. */
export const isMoving = (stage: Stage) => stage === "confirming" || stage === "provisioning" || stage === "refunding";

const WHY: Record<string, string> = {
  expired: "没有在保留时间内付款",
  cancelled: "你取消了这次购买",
  account_closed: "账号已注销",
  address_in_use: "付款到账时，这个地址已被别人使用",
  address_taken: "开通时发现这个地址已被占用",
  not_provisioned: "邮箱没有开通成功",
  domain_full: "付款到账时，邮箱名额已满",
  hosted_domain_disabled: "付款到账时，这个邮箱域名已不再开通新邮箱",
  not_renewable: "付款期间邮箱被停用或取消，不能续费",
  term_too_long: "续费后的总有效期超过了十年",
  domain_not_configured: "这个邮箱域名已停止服务",
};

export const whyText = (reason: string) => WHY[reason] ?? "";

/** The refund rules, shown before paying. A renewal of an expired mailbox starts its term at once. */
export function refundPolicy(renewal: boolean, expired = false): string {
  const rest = "其他情况由管理员决定。需要退款请联系管理员。";
  if (!renewal) return `开通后 7 天内可以全额退款。${rest}`;
  if (expired) return `邮箱已经到期，续费后新的周期立即开始，所以付款后默认不能退款。${rest}`;
  return `新的周期开始之前可以全额退款。${rest}`;
}
