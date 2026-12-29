// The words of OzMail and the small rules behind them. Pure, so node:test can cover it.

export type BoxState = "provisioning" | "failed" | "active" | "suspended" | "expired" | "cancelled" | "deleted";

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
  unmanaged_domain: "这个邮箱的域名已不由本服务管理，请联系管理员。",
};

export const reasonText = (reason: string) => REASONS[reason] ?? "";

/** What is wrong with a new mailbox password, or "". Workspace has the last word. */
export function passwordProblem(password: string, repeat: string): { password: string; repeat: string } {
  if (password.length < 8 || password.length > 100 || !/^[\x20-\x7e]+$/.test(password)) return { password: REASONS.invalid_password!, repeat: "" };
  return { password: "", repeat: password === repeat ? "" : "两次输入的密码不一致。" };
}

const DAY = 24 * 60 * 60 * 1000;

/**
 * The reminder for an active mailbox that ends soon: from seven days before the end, and more
 * urgently on the last day. Undefined when there is nothing to say yet.
 */
export function expiryNotice(expiresAt: Date, now: Date): { urgent: boolean; text: string } | undefined {
  const left = expiresAt.getTime() - now.getTime();
  if (left <= 0 || left > 7 * DAY) return undefined;
  if (left <= DAY) return { urgent: true, text: "邮箱将在 24 小时内到期，到期立即停用。请尽快联系管理员延期。" };
  return { urgent: false, text: `邮箱将在 ${Math.ceil(left / DAY)} 天后到期，到期立即停用。需要继续使用请联系管理员延期。` };
}
