// The words of the OzMail administration, and the rules of what a mailbox offers. Pure, so
// node:test can cover it. The server decides every change again.

export type BoxState = "provisioning" | "failed" | "active" | "suspended" | "expired" | "cancelled" | "deleted";

export const BOX_STATES: BoxState[] = ["provisioning", "failed", "active", "suspended", "expired", "cancelled", "deleted"];

export const BOX_LABEL: Record<BoxState, string> = {
  provisioning: "开通中", failed: "开通失败", active: "正常", suspended: "已停用", expired: "已到期", cancelled: "已取消", deleted: "已删除",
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
  plan_kind_mismatch: "套餐类型不对：自有域名套餐不能用来开单个邮箱，反过来也不行。",
  domain_not_configured: "套餐的域名不在服务配置里。",
  invalid_expiry: "到期时间必须晚于现在和原来的到期时间，并且在十年以内。",
  invalid_plan_name: "套餐名称需要 1 到 40 个字符。",
  invalid_price: "价格不能是负数。",
  invalid_currency: "币种是三个大写字母，例如 CNY。",
  invalid_max_mailboxes: "邮箱数量需要在 1 到 1000 之间。",
  invalid_state: "邮箱当前的状态不允许这个操作，请刷新后再看。",
  order_expired: "订单已经到期，请先延期。",
  order_cancelled: "订单已经取消。",
  retention_not_over: "停用还不满 30 天，不能删除。",
  revision_conflict: "这条记录已被他人修改，没有做任何改动。请刷新后再操作。",
  mutation_reused: "这次提交的编号已用于另一个请求，请重新打开表单。",
  not_found: "没有找到这条记录。",
};

/** The sentence for a refusal, or "" when the reason is not one of the mail service's own. */
export const reasonText = (reason: string) => REASONS[reason] ?? "";

/** What last_error_code says to an administrator. */
const CODES: Record<string, string> = {
  address_taken: "Workspace 里已经有这个地址，而且不是本服务创建的。原账号没有任何改动。",
  address_conflict: "Workspace 说这个地址已被占用（可能是群组或别名），正在重试。",
  ownership_mismatch: "Workspace 里的账号和这条记录对不上，已停止删除。请先在 Google 管理控制台核对，再重新确认删除。",
  unmanaged_domain: "这个域名已不在服务配置里，不再对它做任何操作。",
  provider_unauthorized: "服务账号缺少这项操作的授权。",
  provider_unavailable: "Google 暂时不可用，会自动重试。",
  provider_not_ready: "Workspace 账号还没有就绪，会自动重试。",
  provider_refused: "Google 拒绝了这次请求的内容。",
  account_missing: "Workspace 里找不到这个账号，会自动重试。",
  still_present: "删除后账号仍然存在，会再次核对。",
};

export const codeText = (code: string) => (code === "" ? "" : (CODES[code] ?? `错误代码：${code}`));

export type BoxAction = "suspend" | "resume" | "cancel" | "delete" | "retry" | "extend";

/** The changes a mailbox offers in its state. */
export function boxActions(m: { status: BoxState; deletable: boolean; orderCancelled: boolean }): BoxAction[] {
  const out: BoxAction[] = [];
  if (m.status === "active") out.push("suspend");
  if (m.status === "suspended") out.push("resume");
  if (m.status === "failed") out.push("retry");
  if (!m.orderCancelled && m.status !== "deleted") out.push("extend");
  if (["failed", "active", "suspended", "expired"].includes(m.status)) out.push("cancel");
  if (m.deletable) out.push("delete");
  return out;
}

export const ACTION_TEXT: Record<Exclude<BoxAction, "extend">, { label: string; title: string; body: string; danger: boolean }> = {
  suspend: { label: "停用", title: "停用这个邮箱？", body: "用户立即不能登录和使用网页邮箱。之后可以恢复；延期不会自动恢复管理员停用的邮箱。", danger: false },
  resume: { label: "恢复", title: "恢复这个邮箱？", body: "用户可以重新登录和使用。", danger: false },
  cancel: { label: "取消", title: "取消这个邮箱？", body: "邮箱立即停用，不能再恢复。Workspace 账号保留 30 天，之后由管理员确认删除；删除之前地址不能再次发放。", danger: true },
  delete: { label: "确认删除", title: "永久删除这个邮箱？", body: "会删除 Workspace 账号和其中的全部邮件，不能撤销。删除完成后地址可以再次发放。", danger: true },
  retry: { label: "重试开通", title: "重新开通？", body: "会再次核对地址并创建 Workspace 账号。", danger: false },
};

const AUDIT_ACTIONS: Record<string, string> = {
  "plan.create": "新建套餐", "plan.update": "修改套餐", "mailbox.grant": "发放邮箱", "mailbox.provision": "开通邮箱", "mailbox.suspend": "停用邮箱",
  "mailbox.resume": "恢复邮箱", "mailbox.cancel": "取消邮箱", "mailbox.confirm_delete": "确认删除", "mailbox.delete": "删除 Workspace 账号",
  "mailbox.retry": "重试开通", "mailbox.expire": "到期停用", "mailbox.restore": "延期恢复", "mailbox.account_closed": "账号注销", "mailbox.set_password": "设置密码",
  "mailbox.update_name": "修改姓名", "mailbox.forwarding_request": "申请转发", "mailbox.forwarding_on": "开启转发", "mailbox.forwarding_off": "关闭转发",
  "mailbox.vacation": "修改自动回复", "mailbox.sign_out": "退出所有设备", "mailbox.revoke_app": "撤销第三方应用",
  "order.extend": "订单延期",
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
