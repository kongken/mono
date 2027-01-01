// The words of the OzMail administration, and the rules of what a mailbox offers. Pure, so
// node:test can cover it. The server decides every change again.

import type { BoxState, DomainState } from "@kongken/mail-core/status";

export const BOX_STATES: BoxState[] = ["provisioning", "failed", "active", "suspended", "expired", "cancelled", "deleted"];

export const BOX_LABEL: Record<BoxState, string> = {
  provisioning: "开通中", failed: "开通失败", active: "正常", suspended: "已停用", expired: "已到期", cancelled: "已取消", deleted: "已删除",
};

export const DOMAIN_STATES: DomainState[] = ["provisioning", "failed", "pending_dns", "active", "suspended", "expired", "cancelled", "deleted"];

export const DOMAIN_LABEL: Record<DomainState, string> = {
  provisioning: "登记中", failed: "登记失败", pending_dns: "等待 DNS 验证", active: "正常", suspended: "已停用", expired: "已到期", cancelled: "已取消", deleted: "已删除",
};

/** The reasons the mail service refuses with (ErrorDetail.reason). */
const REASONS: Record<string, string> = {
  domain_full: "这个域名的账号数已达到上限，没有发放，也没有生成订单。",
  address_in_use: "这个地址已经登记，删除完成之前不能再次发放。",
  invalid_local_part: "地址名只能用小写字母、数字、点、连字符和下划线，1 到 64 个字符，并以字母或数字开头和结尾。",
  reserved_local_part: "这个地址名是保留的，不能发放。",
  invalid_user_id: "用户 ID 应当是 OzID 账号的 UUID。",
  user_not_found: "没有这个 OzID 账号。",
  user_not_active: "这个 OzID 账号不是正常状态，不能发放。",
  plan_not_found: "套餐不存在。",
  plan_inactive: "这个套餐已停止发放。",
  invalid_domain: "域名格式不对，应当是 example.org 这样的完整域名。",
  domain_reserved: "这个域名属于本服务自己的邮箱域名，不能作为自有域名。",
  domain_in_use: "这个域名已经登记，删除完成之前不能再次发放。",
  plan_kind_mismatch: "套餐类型不对：自有域名套餐不能用来开单个邮箱，反过来也不行。",
  domain_not_configured: "套餐的域名没有托管，请先在“托管域名”里添加。",
  hosted_domain_disabled: "这个托管域名已停用，不能新增。",
  hosted_domain_exists: "这个域名已经在托管了。",
  hosted_domain_removed: "这次提交已经添加过这个域名，之后它又被移除了。请重新打开表单再添加。",
  hosted_domain_overlap: "这个域名和某个用户的自有域名重叠（相同、上级或子域名），不能托管。",
  hosted_domain_in_use: "这个域名刚刚又有了关联的内容，没有移除。返回后再点“移除”可以看到是什么。",
  invalid_admin_subject: "委派管理员应当是一个完整的邮箱地址。",
  invalid_max_accounts: "账号上限需要是 1 到 1000000 之间的整数。",
  domain_not_in_workspace: "这个管理员所在的 Workspace 里没有这个域名。请先在 Google 管理控制台添加域名（别名域名不行），或核对管理员地址。",
  domain_not_verified: "这个域名在 Workspace 里还没有通过验证，请先在 Google 管理控制台完成验证。",
  admin_subject_not_found: "Google 里没有这个管理员账号，或者它已被停用。确认地址无误时，请检查服务账号密钥是否有效、服务器时间是否准确。",
  workspace_unauthorized: "Google 拒绝了核对：这个 Workspace 没有给服务账号委派所需的权限，或者填写的账号不是管理员。",
  workspace_unavailable: "Google 暂时没有响应，没有做任何修改，请稍后再试。",
  invalid_expiry: "到期时间必须晚于现在和原来的到期时间，并且在十年以内。",
  invalid_plan_name: "套餐名称需要 1 到 40 个字符。",
  invalid_price: "价格不能是负数。",
  plan_not_sellable: "只有以 USD 定价、价格大于零的单邮箱套餐可以销售。",
  invalid_currency: "币种是三个大写字母，例如 CNY。",
  invalid_max_mailboxes: "邮箱数量需要在 1 到 1000 之间。",
  invalid_state: "当前的状态不允许这个操作，请刷新后再看。",
  order_expired: "订单已经到期，请先延期。",
  order_cancelled: "订单已经取消。",
  retention_not_over: "停用还不满 30 天，不能删除（自有域名要求域名和其中每个邮箱都满 30 天）。",
  revision_conflict: "这条记录已被他人修改，没有做任何改动。请刷新后再操作。",
  mutation_reused: "这次提交的编号已用于另一个请求，请重新打开表单。",
  not_found: "没有找到这条记录。",
};

/** The sentence for a refusal, or "" when the reason is not one of the mail service's own. */
export const reasonText = (reason: string) => REASONS[reason] ?? "";

/** What last_error_code says to an administrator. */
const CODES: Record<string, string> = {
  address_taken: "Workspace 里已经有这个地址，而且不是本服务创建的。原账号没有任何改动。",
  address_conflict: "Google 说这个地址或域名已被占用（可能是群组、别名，或在别的 Workspace 里）。会重试一个多小时；仍然占用时开通失败，用户付过款的自动退款。",
  domain_taken: "Workspace 里已经有这个域名，而且不是本服务添加的。原域名没有任何改动。",
  waiting_for_mailboxes: "正在等域名下的邮箱全部删除。",
  ownership_mismatch: "Workspace 里的账号或域名和这条记录对不上，没有改动它。请先在 Google 管理控制台核对；要删除的，核对后重新确认删除。",
  unmanaged_domain: "承载它的域名已不在“托管域名”里，不再对它做任何操作。重新添加后可以继续处理。",
  provider_unauthorized: "服务账号缺少这项操作的授权。",
  provider_unavailable: "Google 暂时不可用，会自动重试。",
  provider_not_ready: "Workspace 账号还没有就绪，会自动重试。",
  provider_refused: "Google 拒绝了这次请求的内容。",
  account_missing: "Workspace 里找不到这个账号，会自动重试。",
  still_present: "删除后账号仍然存在，会再次核对。",
  busy: "同一个域名的另一个修改正在进行，会自动重试。",
};

export const codeText = (code: string) => (code === "" ? "" : (CODES[code] ?? `错误代码：${code}`));

export type BoxAction = "suspend" | "resume" | "cancel" | "delete" | "retry" | "extend";

/** The changes a mailbox offers in its state. One that stopped only with its domain resumes with the domain, not on its own. */
export function boxActions(m: { status: BoxState; deletable: boolean; orderCancelled: boolean; withDomain?: boolean }): BoxAction[] {
  const out: BoxAction[] = [];
  if (m.status === "active") out.push("suspend");
  if (m.status === "suspended" && !m.withDomain) out.push("resume");
  if (m.status === "failed") out.push("retry");
  if (!m.orderCancelled && m.status !== "deleted") out.push("extend");
  if (["failed", "active", "suspended", "expired"].includes(m.status)) out.push("cancel");
  if (m.deletable) out.push("delete");
  return out;
}

/** The changes a domain offers in its state; they are the ones of a mailbox. */
export function domainActions(d: { status: DomainState; deletable: boolean; orderCancelled: boolean }): BoxAction[] {
  if (d.status !== "pending_dns") return boxActions({ ...d, status: d.status });
  return d.orderCancelled ? [] : ["extend", "cancel"];
}

export type ActionText = { label: string; title: string; body: string; danger: boolean };

export const DOMAIN_ACTION_TEXT: Record<Exclude<BoxAction, "extend">, ActionText> = {
  suspend: { label: "停用", title: "停用这个域名？", body: "域名下的全部邮箱立即不能使用，用户也不能管理它们。群组不会停用，仍会把邮件转给成员。恢复后，原来可用的邮箱会一起恢复。", danger: false },
  resume: { label: "恢复", title: "恢复这个域名？", body: "原来可用的邮箱会一起恢复；单独停用过的邮箱保持停用。", danger: false },
  cancel: { label: "取消", title: "取消这个域名？", body: "域名和其中的全部邮箱立即停用，群组立即删除，不能再恢复。邮箱保留 30 天，之后由管理员确认删除。还没有通过 DNS 验证的域名会立即清理。", danger: true },
  delete: { label: "确认删除", title: "永久删除这个域名？", body: "会删除域名下的全部邮箱、邮件和群组，并从 Workspace 移除域名，不能撤销。", danger: true },
  retry: { label: "重试登记", title: "重新登记？", body: "会再次核对并把域名添加到 Workspace。", danger: false },
};

export const ACTION_TEXT: Record<Exclude<BoxAction, "extend">, ActionText> = {
  suspend: { label: "停用", title: "停用这个邮箱？", body: "用户立即不能登录和使用网页邮箱。之后可以恢复；延期不会自动恢复管理员停用的邮箱。", danger: false },
  resume: { label: "恢复", title: "恢复这个邮箱？", body: "用户可以重新登录和使用。", danger: false },
  cancel: { label: "取消", title: "取消这个邮箱？", body: "邮箱立即停用，不能再恢复。Workspace 账号保留 30 天，之后由管理员确认删除；删除之前地址不能再次发放。如果是用户付款购买、但一直没有开通成功的邮箱，会立即清理并自动全额退款。", danger: true },
  delete: { label: "确认删除", title: "永久删除这个邮箱？", body: "会删除 Workspace 账号和其中的全部邮件，不能撤销。删除完成后地址可以再次发放。", danger: true },
  retry: { label: "重试开通", title: "重新开通？", body: "会再次核对地址并创建 Workspace 账号。", danger: false },
};

/** The largest account limit the server takes. */
export const MAX_ACCOUNTS = 1_000_000;

/** An account limit someone typed, or undefined when it is not a whole number the server takes. */
export function parseLimit(text: string): number | undefined {
  const t = text.trim();
  const n = Number(t);
  return /^\d{1,7}$/.test(t) && n >= 1 && n <= MAX_ACCOUNTS ? n : undefined;
}

/** What keeps a hosted domain from being removed, and what to do about each. The server decides again. */
export function hostBlockers(d: { used: number; reserved: number; activePlans: number; activeOrders: number; customDomains: number }): string[] {
  const out: string[] = [];
  if (d.activePlans > 0) out.push(`${d.activePlans} 个可发放的套餐：先在“套餐”里停用。`);
  if (d.used > d.reserved) out.push(`${d.used - d.reserved} 个邮箱：取消并确认删除，等删除完成。`);
  if (d.reserved > 0) out.push(`${d.reserved} 个等待付款的购买：付款页关闭后自动结束。`);
  if (d.customDomains > 0) out.push(`${d.customDomains} 个用户的自有域名加在它的 Workspace 里：取消并确认删除，等删除完成。`);
  if (d.activeOrders > 0) out.push(`${d.activeOrders} 个有效订单：随邮箱或自有域名取消而结束。`);
  return out;
}

export const REMOVE_HOST_TEXT: ActionText = {
  label: "移除", title: "移除这个托管域名？", body: "本服务不再管理这个域名，也不能再在它下面新增邮箱。不会删除 Google Workspace 里的域名和任何账号，以后可以重新添加。", danger: true,
};

const SETTING: Record<string, string> = { status: "状态", admin_subject: "委派管理员", max_accounts: "账号上限" };
const HOST_STATE: Record<string, string> = { enabled: "已启用", disabled: "已停用", unmanaged: "未托管" };

/** One audited change of a setting, such as "账号上限：3 → 5". An address in it arrives shortened. */
export function settingChangeText(c: { field: string; before: string; after: string }): string {
  const value = (v: string) => (c.field === "status" ? (HOST_STATE[v] ?? v) : v) || "无";
  return `${SETTING[c.field] ?? c.field}：${value(c.before)} → ${value(c.after)}`;
}

const AUDIT_ACTIONS: Record<string, string> = {
  "hosted_domain.create": "添加托管域名", "hosted_domain.update": "修改托管域名", "hosted_domain.remove": "移除托管域名", "hosted_domain.import": "从旧配置导入托管域名",
  "plan.create": "新建套餐", "plan.update": "修改套餐", "mailbox.grant": "发放邮箱", "mailbox.provision": "开通邮箱", "mailbox.suspend": "停用邮箱",
  "mailbox.resume": "恢复邮箱", "mailbox.cancel": "取消邮箱", "mailbox.confirm_delete": "确认删除", "mailbox.delete": "删除 Workspace 账号",
  "mailbox.retry": "重试开通", "mailbox.expire": "到期停用", "mailbox.restore": "延期恢复", "mailbox.account_closed": "账号注销", "mailbox.set_password": "设置密码",
  "mailbox.update_name": "修改姓名", "mailbox.forwarding_request": "申请转发", "mailbox.forwarding_on": "开启转发", "mailbox.forwarding_off": "关闭转发",
  "mailbox.vacation": "修改自动回复", "mailbox.sign_out": "退出所有设备", "mailbox.revoke_app": "撤销第三方应用",
  "mailbox.create": "新建域名邮箱", "mailbox.domain_cancelled": "随域名取消", "domain.grant": "发放域名", "domain.provision": "登记域名", "domain.verify": "通过 DNS 验证",
  "domain.suspend": "停用域名", "domain.resume": "恢复域名", "domain.cancel": "取消域名", "domain.confirm_delete": "确认删除域名", "domain.delete": "移除 Workspace 域名",
  "domain.groups_delete": "删除域名的全部群组", "domain.retry": "重试登记域名", "domain.expire": "域名到期", "domain.restore": "域名延期恢复", "domain.account_closed": "账号注销（域名）", "alias.create": "新建别名", "alias.delete": "删除别名",
  "group.create": "新建群组", "group.delete": "删除群组", "group.member_add": "添加群组成员", "group.member_remove": "移除群组成员",
  "order.extend": "订单延期", "order.shorten": "退款收回年数", "mailbox.refunded": "退款取消邮箱",
  "purchase.create": "提交购买", "purchase.fulfil": "交付购买", "purchase.close": "购买关闭", "purchase.reject": "不能交付，退款", "purchase.refunded": "购买已退款",
};

export const auditActionText = (action: string) => AUDIT_ACTIONS[action] ?? action;
export const auditActions = Object.entries(AUDIT_ACTIONS);

export const ACTOR_LABEL: Record<string, string> = { admin: "管理员", user: "用户", system: "系统" };

/** Minor units as an amount: 1200 CNY is "12.00 CNY". Currencies without minor units are shown as they are. */
export function price(minor: bigint, currency: string): string {
  if (["JPY", "KRW", "VND"].includes(currency)) return `${minor} ${currency}`;
  return `${minor / 100n}.${String(minor % 100n).padStart(2, "0")} ${currency}`;
}

/** An amount someone typed, in minor units, or undefined when it is not one. */
export function parsePrice(text: string, currency: string): bigint | undefined {
  const digits = ["JPY", "KRW", "VND"].includes(currency) ? 0 : 2;
  const m = /^(\d{1,9})(?:\.(\d+))?$/.exec(text.trim());
  if (!m || (m[2] ?? "").length > digits) return undefined;
  return BigInt(m[1]!) * 10n ** BigInt(digits) + BigInt((m[2] ?? "").padEnd(digits, "0") || "0");
}

/** The end of a day someone picked (YYYY-MM-DD), in their own time zone. */
export function endOfDay(date: string): Date | undefined {
  const at = new Date(`${date}T23:59:59`);
  return Number.isNaN(at.getTime()) ? undefined : at;
}
