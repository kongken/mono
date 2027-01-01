// The sections of the console and the role that opens each. This only decides what is shown: a
// hidden menu entry is not an authorization, and the server checks the role again on every call.

export type Section = { to: string; label: string; role: string; hint: string };

/** The metro catalogue administration; offered only while the metro upstream answers (see lib/metro.tsx). */
export const METRO_SECTION: Section = {
  to: "/metro",
  label: "地铁目录",
  role: "metro-admin",
  hint: "城市、线路、车型、专题的维护，目录导入导出、审计日志和管理令牌。",
};

/** The OzMail administration; offered only while the mail service is deployed (see lib/mail.tsx). */
export const MAIL_SECTION: Section = {
  to: "/mail",
  label: "邮箱",
  role: "mail-admin",
  hint: "托管域名及其账号上限、套餐、邮箱的发放与延期、停用、取消和删除，以及审计日志。看不到用户的邮件。",
};

/** Payments and refunds; offered only while the billing service is deployed (see lib/billing.tsx). */
export const BILLING_SECTION: Section = {
  to: "/billing",
  label: "支付",
  role: "billing-admin",
  hint: "按支付单、用户或状态查询，处理退款、交付和争议的异常。",
};

export const SECTIONS: Section[] = [
  { to: "/users", label: "用户", role: "ozid-admin", hint: "按邮箱、用户 ID、昵称、状态和角色查询账号。" },
  { to: "/audit/users", label: "账号审计", role: "ozid-admin", hint: "查看账号安全与管理操作的记录：谁、对哪个账号、做了什么、结果如何。" },
  METRO_SECTION,
  MAIL_SECTION,
  BILLING_SECTION,
];

/**
 * What the menu and the home page offer: the sections of the roles the account holds, and the metro, mail
 * and payment administration only when that service is there to be administered, so no section is a
 * pretence. This only decides what is shown; the server checks the role again on every call.
 */
export function sectionsFor(roles: readonly string[], metroAvailable = true, mailAvailable = true, billingAvailable = true): Section[] {
  return SECTIONS.filter(
    (s) => roles.includes(s.role) && (s !== METRO_SECTION || metroAvailable) && (s !== MAIL_SECTION || mailAvailable) && (s !== BILLING_SECTION || billingAvailable),
  );
}

/** Roles the console knows how to describe; an account may hold others it has no section for. */
export const ADMIN_ROLES = ["ozid-admin", "metro-admin", "mail-admin", "billing-admin"];

export const isAdmin = (roles: readonly string[]) => roles.some((r) => ADMIN_ROLES.includes(r));
