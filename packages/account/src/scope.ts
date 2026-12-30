/**
 * What closing the shared account removes. Both apps show the whole list, not just their
 * own part, because the account is shared and every enabled product's data goes with it.
 */
export const ACCOUNT_SHARED_SCOPE = "共用账号：登录邮箱、密码、昵称与头像、已授予的角色，以及全部已登录设备和管理令牌";

export const ACCOUNT_PRODUCT_SCOPE: { id: string; name: string; data: string }[] = [
  { id: "tripmap", name: "山海足迹", data: "云端足迹与历史快照、照片与附件、好友关系与共同旅行、分享页面、提醒订阅和同步记录" },
  { id: "metro", name: "地铁足迹", data: "乘坐记录、骑行者资料与公开主页" },
  // Closing stops the mailboxes and deletes the groups at once; the rest goes after the retention (docs/mail/spec.md).
  { id: "mail", name: "OzMail", data: "全部邮箱和其中的邮件，以及自有域名、别名与群组。注销后邮箱立即停用，群组立即删除；其余内容满 30 天后自动永久删除，期间也不能恢复" },
];

/** What closing does about payments (docs/billing/spec.md). Unlike the products' data the records are kept. */
export const ACCOUNT_PAYMENT_NOTE = {
  strong: "剩余期限的费用不退",
  rest: "没付款的收银页会立即失效；已付款但还没有开通的，以及注销之后才到账的款项，会自动全额退回。付款和退款记录会保留用于对账，但不再关联你的账号。",
};

/** The word the user types to confirm; the request itself always carries "DELETE". */
export const DELETE_CONFIRM_WORD = "注销";
