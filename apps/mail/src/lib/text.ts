// The words of OzMail and the small rules behind them. Pure, so node:test can cover it.

import type { BoxState, DomainState } from "@kongken/mail-core/status";

export const STATE_LABEL: Record<BoxState, string> = {
  provisioning: "开通中", failed: "开通失败", active: "可用", suspended: "已停用", expired: "已到期", cancelled: "已取消", deleted: "已删除",
};

/** What a state means for the owner; "" when there is nothing to explain. */
export const STATE_HINT: Record<BoxState, string> = {
  provisioning: "正在创建邮箱账号，通常几分钟内完成，这个页面会自动更新。",
  failed: "开通没有成功，请联系管理员处理。",
  active: "",
  suspended: "管理员停用了这个邮箱，暂时不能登录、收发和修改设置。",
  expired: "邮箱已到期并停用，邮件还在。请联系管理员延期，延期后会自动恢复。",
  cancelled: "邮箱已取消并停用，之后会被删除。",
  deleted: "",
};

export const DOMAIN_LABEL: Record<DomainState, string> = {
  provisioning: "登记中", failed: "登记失败", pending_dns: "等待 DNS 验证", active: "可用", suspended: "已停用", expired: "已到期", cancelled: "已取消", deleted: "已删除",
};

export const DOMAIN_HINT: Record<DomainState, string> = {
  provisioning: "正在登记域名，通常几分钟内完成，这个页面会自动更新。",
  failed: "登记没有成功，请联系管理员处理。",
  pending_dns: "",
  active: "",
  suspended: "管理员停用了这个域名，其中的邮箱暂时都不能使用。群组不受影响，仍会把邮件转给成员。",
  expired: "域名已到期，其中的邮箱已停用，邮件还在。请联系管理员延期，延期后会自动恢复。群组不受影响，仍会把邮件转给成员。",
  cancelled: "域名已取消，其中的群组已删除，邮箱已停用，之后会被删除。",
  deleted: "",
};

/** An expired mailbox its owner can renew: what renewing does, and from when it may be gone. */
export const expiredHint = (deletableFrom: string) =>
  `邮箱已到期并停用，邮件还在。续费后会自动恢复，有效期从付款到账时重新计算。${deletableFrom ? `一直不续费的话，${deletableFrom}之后可能会被永久删除。` : ""}`;

/** The reasons the mail service refuses with (ErrorDetail.reason). */
const REASONS: Record<string, string> = {
  not_found: "没有找到这个邮箱。",
  mailbox_not_active: "邮箱当前不可用，不能进行这个操作。",
  invalid_password: "密码需要 8 到 100 个字符，只能使用英文字母、数字和半角符号。",
  password_rejected: "Google 没有接受这个密码，请换一个更强的密码。",
  rate_limited: "操作太频繁，请稍后再试。",
  provider_unavailable: "Google 暂时没有响应，没有做任何修改，请稍后再试。",
  provider_unauthorized: "服务还没有获得这项功能的授权，请联系管理员。",
  provider_not_ready: "邮箱刚刚开通，Google 还在准备，请过几分钟再试。",
  provider_refused: "Google 没有接受这次修改的内容。",
  domain_full: "邮箱数量已达到套餐上限。已移除但还没有删除完成的邮箱仍占用名额。",
  domain_not_active: "域名当前不可用，不能进行这个操作。",
  dns_not_found: "还没有查到验证记录。DNS 修改通常要几分钟到几小时才会生效，请稍后再试。",
  address_in_use: "这个地址已被邮箱、别名或群组使用。",
  invalid_local_part: "地址名只能用小写字母、数字、点、连字符和下划线，并以字母或数字开头和结尾。",
  reserved_local_part: "这个地址名是保留的，请换一个。",
  too_many_aliases: "一个邮箱最多 30 个别名。",
  too_many_groups: "一个域名最多 50 个群组。",
  invalid_group_name: "群组名称需要 1 到 60 个字符，不能包含尖括号。",
  invalid_member: "请填写有效的邮箱地址。",
  invalid_state: "当前的状态不允许这个操作，请刷新后再看。",
  busy: "另一个修改正在进行，请稍后再试。",
  invalid_name: "姓和名都需要 1 到 60 个字符，不能包含尖括号。",
  invalid_forwarding_address: "请填写另一个有效的邮箱地址。",
  invalid_vacation: "主题最长 250 个字符且不能换行，内容最长 10000 个字符。",
  empty_vacation: "开启自动回复需要填写主题或内容。",
  invalid_period: "结束日期不能早于开始日期。",
  app_not_found: "没有找到这个应用，它可能已被撤销。",
  ownership_mismatch: "这里的记录和 Google 里的账号或域名对不上，暂时不能使用，请联系管理员。",
  account_missing: "Google 里暂时找不到这个邮箱账号，请稍后再试；如果一直这样，请联系管理员。",
  too_large: "文件超过 25 MB，请用 Gmail 或邮件客户端下载。",
  invalid_query: "搜索内容最长 500 个字符。",
  plan_not_for_sale: "这个套餐现在不出售了，请返回重新选择。",
  plan_not_found: "没有找到这个套餐，请返回重新选择。",
  not_renewable: "这个邮箱现在不能自己续费，请联系管理员。",
  purchase_pending: "你有一笔还没有付款的购买，请先完成或取消它。",
  price_changed: "价格刚刚有变化，请核对新的金额后再提交。",
  term_too_long: "续费后的总有效期不能超过十年，请减少年数。",
  invalid_years: "一次可以购买 1 到 3 年。",
  purchases_disabled: "这里没有开放购买，邮箱由管理员发放。",
  billing_unavailable: "付款服务暂时不可用，没有扣款，请稍后再试。读信和邮箱设置不受影响。",
  payment_refused: "付款服务没有接受这笔付款，没有扣款。请稍后重新购买，或联系管理员。",
  payment_processing: "这笔付款正在处理，现在不能取消。请稍后刷新查看结果。",
  checkout_window_closed: "保留时间快到了，来不及完成付款。请取消后重新购买。",
  unmanaged_domain: "这个邮箱的域名已不由本服务管理，请联系管理员。",
};

export const reasonText = (reason: string) => REASONS[reason] ?? "";

/** What is wrong with a new mailbox password, or "". Workspace has the last word. */
export function passwordProblem(password: string, repeat: string): { password: string; repeat: string } {
  if (password.length < 8 || password.length > 100 || !/^[\x20-\x7e]+$/.test(password)) return { password: REASONS.invalid_password!, repeat: "" };
  return { password: "", repeat: password === repeat ? "" : "两次输入的密码不一致。" };
}

/** The day of a moment as a date input wants it, in the reader's time zone. */
export function inputDay(at: Date): string {
  const two = (n: number) => String(n).padStart(2, "0");
  return `${at.getFullYear()}-${two(at.getMonth() + 1)}-${two(at.getDate())}`;
}

/** The first moment of a chosen day, or undefined for an empty field. */
export function dayStart(day: string): Date | undefined {
  const at = new Date(`${day}T00:00:00`);
  return Number.isNaN(at.getTime()) ? undefined : at;
}

/** The moment right after a chosen day, so that the day itself still counts. */
export function dayEnd(day: string): Date | undefined {
  const at = dayStart(day);
  at?.setDate(at.getDate() + 1);
  return at;
}

/** What the missing authorization means while reading; elsewhere it is about a setting. */
export const READ_UNAUTHORIZED = "这个服务还没有获得读取邮件的授权，暂时不能在网页上读信。邮箱设置不受影响，也可以用 Gmail 或邮件客户端收信。请联系管理员。";

const SYSTEM_LABELS: Record<string, string> = { INBOX: "收件箱", STARRED: "已加星标", IMPORTANT: "重要", SENT: "已发送", DRAFT: "草稿", SPAM: "垃圾邮件", TRASH: "已删除" };

export const labelText = (l: { id: string; name: string; system: boolean }) => (l.system ? (SYSTEM_LABELS[l.id] ?? l.name) : l.name);

export function fileSize(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${Math.round(bytes / 1024)} KB`;
  if (bytes < 1024 ** 3) return `${(bytes / 1024 ** 2).toFixed(1)} MB`;
  return `${(bytes / 1024 ** 3).toFixed(1)} GB`;
}

/** When a mail came: the time for today, the day for this year, the date for anything older. */
export function mailDate(at: Date, now: Date): string {
  const sameDay = at.toDateString() === now.toDateString();
  const opts: Intl.DateTimeFormatOptions = sameDay
    ? { hour: "2-digit", minute: "2-digit", hour12: false }
    : at.getFullYear() === now.getFullYear()
      ? { month: "long", day: "numeric" }
      : { year: "numeric", month: "long", day: "numeric" };
  return new Intl.DateTimeFormat("zh-CN", opts).format(at);
}

const DAY = 24 * 60 * 60 * 1000;

/**
 * The reminder for an active mailbox that ends soon: from seven days before the end, and more
 * urgently on the last day. Undefined when there is nothing to say yet.
 */
export function expiryNotice(expiresAt: Date, now: Date, what = "邮箱", renewable = false): { urgent: boolean; text: string } | undefined {
  const left = expiresAt.getTime() - now.getTime();
  if (left <= 0 || left > 7 * DAY) return undefined;
  const how = renewable ? "续费" : "联系管理员延期";
  if (left <= DAY) return { urgent: true, text: `${what}将在 24 小时内到期，到期立即停用。请尽快${how}。` };
  return { urgent: false, text: `${what}将在 ${Math.ceil(left / DAY)} 天后到期，到期立即停用。需要继续使用请${how}。` };
}
