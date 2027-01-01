// The words of the payment administration, and the rules of what a payment offers. Pure, so node:test
// can cover it. The server decides every change again. Codes are listed in docs/billing/spec.md.

export type PayState = "created" | "open" | "paid" | "closed" | "refunded" | "unknown";
// PaymentStatus by number (a contract test keeps the numbers; the enum itself cannot be imported under node:test).
const STATES: PayState[] = ["unknown", "created", "open", "paid", "closed", "refunded"];
export const payStateOf = (status: number): PayState => STATES[status] ?? "unknown";
export const payStatusOf = (state: string): number => Math.max(0, STATES.indexOf(state as PayState));

export const PAY_STATES: PayState[] = ["created", "open", "paid", "closed", "refunded"];
export const PAY_LABEL: Record<PayState, string> = { created: "已登记", open: "等待付款", paid: "已付款", closed: "已关闭", refunded: "已退款", unknown: "未知" };

export type RefundState = "requested" | "submitted" | "succeeded" | "failed" | "unknown";
const REFUND_STATES: RefundState[] = ["unknown", "requested", "submitted", "succeeded", "failed"];
export const refundStateOf = (status: number): RefundState => REFUND_STATES[status] ?? "unknown";
export const REFUND_LABEL: Record<RefundState, string> = { requested: "等待提交", submitted: "Stripe 已受理", succeeded: "已完成", failed: "失败", unknown: "未知" };

const KINDS = ["", "付款", "关闭", "退款"];
export const settlementKind = (kind: number) => KINDS[kind] ?? "";

/** What an administrator has to look at, and what to do about it. */
const ATTENTION: Record<string, string> = {
  provider_mismatch: "Stripe 的记录和这笔支付单对不上（金额、币种、环境或编号），没有交付。请在 Stripe 后台核对。",
  provider_unreachable: "连续多次查询不到 Stripe，会继续自动重试。请检查网络和密钥。",
  disputed: "用户向银行提出了争议。请在 Stripe 后台处理；邮箱不会自动停用。",
  partial_refund: "Stripe 上只退了一部分，本服务不处理部分退款，权益没有改动。",
  refund_failed: "退款没有成功，钱没有退回。处理原因后可以重新退款。",
  delivery_mismatch: "产品认不出这笔付款（金额或购买单对不上），没有交付也没有退款。请核对后重新交付或退款。",
  delivery_overdue: "付款结果很久没有被产品接收，会继续自动重试。请检查产品服务。",
};
export const attentionText = (code: string) => ATTENTION[code] ?? `需要处理：${code}`;

const ATTENTION_LABEL: Record<string, string> = {
  provider_mismatch: "核对不符", provider_unreachable: "查询失败", disputed: "争议", partial_refund: "部分退款", refund_failed: "退款失败", delivery_mismatch: "交付不符", delivery_overdue: "交付超时",
};
export const attentionLabel = (code: string) => ATTENTION_LABEL[code] ?? code;

const CLOSED: Record<string, string> = { expired: "付款页过期", cancelled: "用户取消", account_closed: "账号注销", failed: "付款失败", not_opened: "付款页没有打开" };
export const closeText = (reason: string) => (reason === "" ? "—" : (CLOSED[reason] ?? reason));

const RESULTS: Record<string, string> = { "": "等待交付", delivered: "已接收", rejected: "不能交付，已转退款", deferred: "稍后再试", mismatch: "对不上，等待处理", superseded: "已由后面的结果取代" };
export const resultText = (result: string) => RESULTS[result] ?? result;

/** Why the product answered as it did. */
const DELIVERY: Record<string, string> = {
  provisioning: "正在开通邮箱", provisioning_failed: "开通失败，等待处理", address_taken: "地址已被占用", address_in_use: "地址已被占用", not_provisioned: "没有开通成功，管理员已取消", domain_full: "域名名额已满", hosted_domain_disabled: "域名已停用，不再开通", domain_not_configured: "域名已不再托管",
  account_closed: "账号已注销", not_renewable: "邮箱已经不能续费", expired: "预留已过期",
};
export const deliveryText = (reason: string) => (reason === "" ? "" : (DELIVERY[reason] ?? reason));

/** Who asked for a refund, or why the service did it itself. */
export const refundReasonText = (code: string) => (code === "admin" ? "管理员退款" : code === "external" ? "在 Stripe 后台退款" : `自动退款：${deliveryText(code) || code}`);

const REASONS: Record<string, string> = {
  invalid_note: "请写明退款原因，1 到 500 个字。",
  not_refundable: "只有已付款的支付单可以退款。",
  not_latest_purchase: "这不是最近一次交付的购买。请先退较新的一笔。",
  outside_policy: "这笔购买已经超出退款政策的期限，需要再次确认。",
  terms_unavailable: "现在无法向产品核对这笔购买，没有退款。请稍后再试。",
  already_settled: "产品已经接收了这个结果，不需要再交付。",
  revision_conflict: "这笔支付单刚刚有变化，没有退款。请刷新后再看。",
  not_found: "没有找到这条记录。",
  invalid_page_token: "列表已经过时，请重新查询。",
};
/** The sentence for a refusal, or "" when the reason is not one of the payment section's own. */
export const billingReasonText = (reason: string) => REASONS[reason] ?? "";

const AUDIT_ACTIONS: Record<string, string> = {
  "payment.create": "登记支付单", "payment.paid": "确认付款", "payment.closed": "支付单关闭", "payment.mismatch": "Stripe 记录不符", "payment.rejected": "产品不能交付",
  "payment.dispute": "争议状态变化", "payment.refund": "管理员退款", "payment.refunded": "退款已受理", "refund.external": "Stripe 后台退款", "refund.partial": "部分退款", "refund.failed": "退款失败",
  "settlement.retry": "重新交付",
};
export const billingActionText = (action: string) => AUDIT_ACTIONS[action] ?? action;
export const billingActions = Object.entries(AUDIT_ACTIONS);

type Terms = { known: boolean; delivered: boolean; renewal: boolean; refundable: boolean; withinPolicy: boolean };

/** Whether a payment can be refunded now, or why not. One whose accepted refund came back from the bank can be refunded again. */
export function refundOffer(p: { state: PayState; refunds: RefundState[]; terms: Terms | undefined }): { ok: true; confirm: boolean } | { ok: false; why: string } {
  const cameBack = p.state === "refunded" && p.refunds.length > 0;
  if ((p.state !== "paid" && !cameBack) || p.refunds.some((r) => r !== "failed")) return { ok: false, why: "" };
  if (!p.terms) return { ok: false, why: billingReasonText("terms_unavailable") };
  if (!p.terms.refundable) return { ok: false, why: billingReasonText("not_latest_purchase") };
  return { ok: true, confirm: !p.terms.withinPolicy };
}

/** What a refund takes back, for the person about to do it. */
export function refundEffect(t: Terms, state: PayState): string {
  if (state === "refunded") return "上次退款时已经收回邮箱或年数，这次只重新退钱。";
  if (!t.known) return "产品里没有对应的购买，只退钱。";
  if (!t.delivered) return "还没有交付，退款后不会再开通。";
  return t.renewal ? "会收回这次续费的年数，邮箱的到期时间随之提前；如果因此已经过期，会立即停用。" : "邮箱会立即停用并取消，保留 30 天后由管理员确认删除。";
}
