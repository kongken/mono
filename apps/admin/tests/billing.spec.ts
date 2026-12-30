import { expect, test, type Page } from "@playwright/test";
import { pid } from "./fake-billing";
import { OZID, setup } from "./fake";

// The payment administration inside the console, against a fake BFF (UI behaviour only). The same rules
// against the real chain are in internal/billing/integration and internal/e2e (TestChainBilling*).

const noOverflow = (page: Page) => page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth);
const open = (page: Page, n: number) => page.goto(`/billing/payments/${pid(n)}`);

test.describe("who sees payments", () => {
  test("every other administrator has no payment section and makes no payment call, even by address", async ({ page }) => {
    const s = await setup(page, { roles: ["ozid-admin", "metro-admin", "mail-admin"] });
    await page.goto("/");
    await expect(page.getByTestId("sections").getByRole("link", { name: "邮箱", exact: true })).toBeVisible();
    await expect(page.getByTestId("sections").getByRole("link", { name: "支付" })).toHaveCount(0);
    for (const path of ["/billing", "/billing/audit", `/billing/payments/${pid(1)}`]) {
      await page.goto(path);
      await expect(page.getByTestId("no-permission")).toBeVisible();
    }
    expect(s.billing.state.calls).toHaveLength(0);
  });

  test("a payment administrator gets this section and nothing of the others", async ({ page }) => {
    const s = await setup(page, { roles: ["billing-admin"] });
    await page.goto("/");
    await expect(page.getByTestId("my-roles")).toHaveText("支付管理员");
    await page.getByTestId("sections").getByRole("link", { name: "支付" }).click();
    await expect(page.getByRole("rowheader")).toHaveCount(9);
    for (const path of ["/users", "/mail"]) {
      await page.goto(path);
      await expect(page.getByTestId("no-permission")).toBeVisible();
    }
    // The mailbox of a purchase is named, but it is no link: that section is not theirs.
    await open(page, 1);
    await expect(page.getByText("新邮箱", { exact: true })).toBeVisible();
    await expect(page.getByRole("link", { name: /“邮箱”分区/ })).toHaveCount(0);
    expect(s.admin.userCalls()).toHaveLength(0);
    expect(s.mail.state.calls).toHaveLength(0);
  });

  test("without the billing service there is no section and no page", async ({ page }) => {
    await setup(page, { roles: ["billing-admin"], billing: "absent" });
    await page.goto("/");
    await expect(page.getByText("这个环境没有部署支付服务")).toBeVisible();
    await page.goto("/billing");
    await expect(page.getByTestId("billing-absent")).toBeVisible();
  });

  test("an anonymous visitor goes to OzID and comes back to the payment they asked for", async ({ page }) => {
    await setup(page, { signedIn: false });
    await open(page, 1);
    await page.waitForURL(`${OZID}/login?**`);
    expect(new URL(page.url()).searchParams.get("return_path")).toBe(`/billing/payments/${pid(1)}`);
  });

  test("a closed perimeter shows no payment", async ({ page }) => {
    const s = await setup(page, { roles: ["billing-admin"] });
    s.billing.state.perimeterClosed = true;
    await page.goto("/billing");
    await expect(page.getByTestId("problem-not_allowed")).toBeVisible();
    await expect(page.getByRole("rowheader")).toHaveCount(0);
  });
});

test("payments are found by number, state and what needs attention", async ({ page }) => {
  const s = await setup(page, { roles: ["billing-admin"] });
  await page.goto("/billing");
  const rows = page.getByRole("rowheader");
  await expect(rows).toHaveCount(9);
  const search = page.getByRole("button", { name: "查询" });
  await page.getByLabel("只看需要处理的").check();
  await expect(rows).toHaveCount(9); // nothing is asked before the button is pressed
  await search.click();
  await expect(rows).toHaveCount(4);
  for (const label of ["交付不符", "退款失败", "争议"]) await expect(page.getByText(label, { exact: true }).first()).toBeVisible();
  await page.getByLabel("只看需要处理的").uncheck();
  await page.getByLabel("状态").selectOption("closed");
  await search.click();
  await expect(rows).toHaveCount(1);
  await expect(page.getByText("（账号已注销）")).toBeVisible();
  await page.getByLabel("状态").selectOption("");
  await page.getByLabel("编号").fill("  pi_fake_02 ");
  await search.click();
  await expect(rows).toHaveCount(1);
  expect(s.billing.calls("ListPayments").at(-1)!.body.query).toBe("pi_fake_02");
  await page.getByLabel("编号").fill("nothing");
  await search.click();
  await expect(page.getByText("没有符合条件的支付单。")).toBeVisible();
});

test("a refund within the policy: a reason, one button, and the page follows it to the end", async ({ page }) => {
  const s = await setup(page, { roles: ["billing-admin", "mail-admin"] });
  await open(page, 1);
  await expect(page.getByText("在政策期限内")).toBeVisible();
  await expect(page.getByRole("link", { name: /“邮箱”分区/ })).toBeVisible();
  await page.getByRole("button", { name: "全额退款" }).click();
  const dialog = page.getByRole("dialog", { name: "全额退款 43.22 USD？" });
  await expect(dialog.getByText(/邮箱会立即停用并取消，保留 30 天/)).toBeVisible();
  await expect(dialog.getByRole("checkbox")).toHaveCount(0);
  const confirm = dialog.getByRole("button", { name: "确认退款" });
  await expect(confirm).toBeDisabled();
  await dialog.getByLabel("退款原因").fill("工单 31");
  // The answer to the first attempt is lost; pressing again refunds nothing twice.
  s.billing.state.loseNextResponse = true;
  await confirm.click();
  await expect(dialog.getByRole("alert")).toBeVisible();
  await confirm.click();
  await expect(dialog).toHaveCount(0);
  await expect(page.getByText("等待提交")).toBeVisible();
  await expect(page.getByRole("button", { name: "全额退款" })).toHaveCount(0);
  expect(s.billing.state.payments[0]!.refunds).toHaveLength(1);
  s.billing.settle();
  await expect(page.getByText("已退款", { exact: true })).toBeVisible({ timeout: 10_000 });
  await expect(page.getByRole("region", { name: "审计日志" }).getByText("管理员退款")).toBeVisible();
  expect(s.billing.state.writesWithoutCsrf).toEqual([]);
});

test("outside the policy a refund needs a second, explicit yes", async ({ page }) => {
  const s = await setup(page, { roles: ["billing-admin"] });
  await open(page, 2);
  await expect(page.getByText("已超出政策期限")).toBeVisible();
  await page.getByRole("button", { name: "全额退款" }).click();
  const dialog = page.getByRole("dialog");
  await dialog.getByLabel("退款原因").fill("特例");
  const confirm = dialog.getByRole("button", { name: "确认退款" });
  await expect(confirm).toBeDisabled();
  await dialog.getByLabel(/已超出退款政策期限/).check();
  await confirm.click();
  await expect(dialog).toHaveCount(0);
  expect(s.billing.calls("RefundPayment").map((c) => c.body.confirmOutsidePolicy)).toEqual([true]);
});

test("the policy ends while the form is open: the form asks then", async ({ page }) => {
  const s = await setup(page, { roles: ["billing-admin"] });
  await open(page, 1);
  await page.getByRole("button", { name: "全额退款" }).click();
  const dialog = page.getByRole("dialog");
  await dialog.getByLabel("退款原因").fill("晚了一步");
  s.billing.state.payments[0]!.terms!.withinPolicy = false;
  await dialog.getByRole("button", { name: "确认退款" }).click();
  await expect(dialog.getByText(/需要再次确认/)).toBeVisible();
  await expect(dialog.getByRole("button", { name: "确认退款" })).toBeDisabled();
  expect(s.billing.state.payments[0]!.refunds).toHaveLength(0);
  await dialog.getByLabel(/已超出退款政策期限/).check();
  await dialog.getByRole("button", { name: "确认退款" }).click();
  await expect(dialog).toHaveCount(0);
});

test("an old password check leads to OzID and refunds nothing", async ({ page }) => {
  const s = await setup(page, { roles: ["billing-admin"] });
  s.accounts.state.authenticatedAt = Date.now() - 16 * 60_000;
  await open(page, 1);
  await page.getByRole("button", { name: "全额退款" }).click();
  await page.getByLabel("退款原因").fill("工单 32");
  await page.getByRole("button", { name: "确认退款" }).click();
  await page.getByRole("button", { name: "前往 OzID 验证密码" }).click();
  await page.waitForURL(`${OZID}/security?**`);
  expect(new URL(page.url()).searchParams.get("return_path")).toBe(`/billing/payments/${pid(1)}`);
  expect(s.billing.state.payments[0]!.refunds).toHaveLength(0);
});

test("what cannot be refunded says why and offers no button", async ({ page }) => {
  await setup(page, { roles: ["billing-admin"] });
  const button = page.getByRole("button", { name: "全额退款" });
  await open(page, 3);
  await expect(page.getByText(/不是最近一次交付的购买/)).toBeVisible();
  await expect(button).toHaveCount(0);
  await open(page, 6);
  await expect(page.getByText(/现在无法向产品核对/)).toBeVisible();
  await expect(page.getByText(/向银行提出了争议/)).toBeVisible();
  await expect(button).toHaveCount(0);
  for (const n of [7, 8]) {
    await open(page, n);
    await expect(page.getByRole("heading", { level: 1 })).toContainText("USD");
    await expect(button).toHaveCount(0);
  }
  await expect(page.getByText("测试", { exact: true })).toBeVisible();
  await page.goto(`/billing/payments/${pid(99)}`);
  await expect(page.getByText("没有找到这笔支付单。")).toBeVisible();
});

test("a failed refund can be repeated, and a delivery put aside can be tried again", async ({ page }) => {
  const s = await setup(page, { roles: ["billing-admin"] });
  await open(page, 5);
  await expect(page.getByText(/退款没有成功/)).toBeVisible();
  await expect(page.getByText("charge_disputed")).toBeVisible();
  await expect(page.getByRole("button", { name: "全额退款" })).toBeVisible();
  await open(page, 4);
  await expect(page.getByText(/产品认不出这笔付款/)).toBeVisible();
  await page.getByRole("button", { name: "重新交付" }).click();
  await expect(page.getByText("已接收")).toBeVisible();
  await expect(page.getByText(/产品认不出这笔付款/)).toHaveCount(0);
  await expect(page.getByRole("button", { name: "重新交付" })).toHaveCount(0);
  expect(s.billing.calls("RetrySettlement")).toHaveLength(1);
});

test("a refund the bank sent back is refunded again, without taking anything back twice", async ({ page }) => {
  const s = await setup(page, { roles: ["billing-admin"] });
  await open(page, 9);
  await expect(page.getByText("已退款", { exact: true })).toBeVisible();
  await page.getByRole("button", { name: "全额退款" }).click();
  const dialog = page.getByRole("dialog");
  await expect(dialog.getByText(/这次只重新退钱/)).toBeVisible();
  await dialog.getByLabel("退款原因").fill("银行退回，重新退款");
  await dialog.getByRole("button", { name: "确认退款" }).click();
  await expect(page.getByText("等待提交")).toBeVisible();
  s.billing.settle();
  await expect(page.getByText("已完成", { exact: true })).toBeVisible({ timeout: 10_000 });
  await expect(page.getByRole("button", { name: "全额退款" })).toHaveCount(0);
  await expect(page.getByText(/退款没有成功/)).toHaveCount(0);
});

test("the audit is filtered by action and leads to the payment", async ({ page }) => {
  const s = await setup(page, { roles: ["billing-admin"] });
  await page.goto("/billing/audit");
  await page.getByLabel("操作").selectOption("payment.refund");
  await expect(page.getByText("没有记录。")).toBeVisible();
  expect(s.billing.calls("ListAuditLogs").at(-1)!.body.action).toBe("payment.refund");
  await page.getByLabel("操作").selectOption("");
  await page.getByRole("link", { name: /支付单 0{8}/ }).click();
  await expect(page).toHaveURL(new RegExp(pid(1)));
});

test("a plan is put on sale from the plan form, and only one that can be sold", async ({ page }) => {
  const s = await setup(page, { roles: ["mail-admin"] });
  await page.goto("/mail/plans");
  await expect(page.getByRole("row", { name: /个人邮箱/ })).toContainText("不销售");
  await page.getByRole("button", { name: "修改 自有域名" }).click();
  await expect(page.getByRole("dialog").getByRole("group", { name: "销售" })).toHaveCount(0);
  await page.keyboard.press("Escape");
  await page.getByRole("button", { name: "修改 个人邮箱" }).click();
  const dialog = page.getByRole("dialog");
  await dialog.getByLabel("用户可以购买新邮箱").check();
  await dialog.getByRole("button", { name: "保存" }).click();
  await expect(dialog.getByText(/只有以 USD 定价、价格大于零的单邮箱套餐可以销售。$/).last()).toBeVisible();
  await dialog.getByLabel("币种").fill("usd");
  await dialog.getByLabel("用户可以续费").check();
  await dialog.getByRole("button", { name: "保存" }).click();
  await expect(page.getByRole("row", { name: /个人邮箱/ })).toContainText("可购买、可续费");
  // Changing something else leaves the switches as they are.
  await page.getByRole("button", { name: "修改 个人邮箱" }).click();
  await dialog.getByLabel("名称").fill("个人");
  await dialog.getByRole("button", { name: "保存" }).click();
  await expect(page.getByRole("row", { name: /个人/ })).toContainText("可购买、可续费");
  expect(s.mail.state.plans[0]).toMatchObject({ purchasable: true, renewable: true, currency: "USD" });
  await page.goto("/mail/usage");
  await expect(page.getByRole("columnheader", { name: "其中等待付款" })).toBeVisible();
});

test("no payment page is wider than a phone", async ({ page }) => {
  await setup(page, { roles: ["billing-admin", "mail-admin"] });
  await page.setViewportSize({ width: 360, height: 760 });
  for (const path of ["/billing", "/billing/audit", `/billing/payments/${pid(5)}`, "/mail/plans"]) {
    await page.goto(path);
    await expect(page.getByRole("table").first()).toBeVisible();
    expect(await noOverflow(page), path).toBe(true);
  }
  await page.goto(`/billing/payments/${pid(2)}`);
  await page.getByRole("button", { name: "全额退款" }).click();
  await expect(page.getByRole("dialog")).toBeInViewport({ ratio: 1 });
  expect(await noOverflow(page)).toBe(true);
});
