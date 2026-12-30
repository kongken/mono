import { expect, test, type Page } from "@playwright/test";
import { box, buy, checkoutOf, fail, id, iso, noOverflow, OZID, PLAN, setup } from "./fake";

// Buying and renewing against a fake BFF: what the pages say before and after a payment, and where they
// lead. That nothing is delivered without Stripe's word is tested in internal/e2e (TestChainBilling*).

const shop = async (page: Page, opts: Parameters<typeof setup>[1] = {}) => {
  const s = await setup(page, opts);
  s.state.shop.enabled = true;
  return s;
};
const stage = (page: Page) => page.getByTestId("purchase");
const long = (days: number, years = 0) => {
  const at = new Date(iso(days));
  at.setUTCFullYear(at.getUTCFullYear() + years);
  return new Intl.DateTimeFormat("zh-CN", { dateStyle: "long" }).format(at);
};

// Scenario 1.
test("a mailbox is chosen, paid for, confirmed and set up", async ({ page }) => {
  const s = await shop(page, { boxes: [] });
  await page.goto("/");
  await page.getByRole("link", { name: "自己购买" }).click();
  await expect(page.getByTestId("plans")).toContainText("US$43.21 / 年");
  await expect(page.getByTestId("plans")).toContainText("mail.example.test");
  await page.getByRole("link", { name: "购买单个邮箱" }).click();
  await expect(page).toHaveURL(`/plans/${PLAN}`);

  // Everything to know before paying: the total, the end, the refund rules, and that nothing renews itself.
  const summary = page.getByTestId("order-summary");
  await expect(summary).toContainText("US$43.21");
  await page.getByRole("radio", { name: /2 年/ }).check();
  await expect(summary).toContainText("US$86.42");
  await expect(summary).toContainText(long(0, 2));
  await expect(summary).toContainText("开通后 7 天内可以全额退款");
  await expect(page.getByText("到期不会自动续费")).toBeVisible();
  await page.getByLabel("地址名").fill("xiaolin");
  await page.getByRole("button", { name: "去付款 US$86.42" }).click();
  await page.waitForURL(/^https:\/\/checkout\.stripe\.com\//);
  const bought = s.state.shop.list[0]!;
  expect(page.url()).toBe(checkoutOf(bought.id));
  expect(s.calls("CreatePurchase").map((c) => c.body)).toMatchObject([{ kind: "PURCHASE_KIND_NEW", planId: PLAN, localPart: "xiaolin", years: 2, expectedAmountMinor: "8642" }]);
  expect(s.state.writesWithoutCsrf).toEqual([]);

  // Back from the checkout page before the server has heard of the payment: it is being confirmed, and
  // nothing offers to pay again.
  await page.goto(`/purchases/${bought.id}/return`);
  await expect(stage(page)).toHaveAttribute("data-stage", "confirming");
  await expect(page.getByText("不需要再次付款")).toBeVisible();
  await expect(page.getByRole("button")).toHaveText(["退出登录"]);
  bought.state = "CONFIRMING";
  await page.waitForTimeout(3500);
  await expect(stage(page)).toHaveAttribute("data-stage", "confirming");
  Object.assign(bought, { state: "PROVISIONING", mailboxId: id(7), mailboxStatus: "PROVISIONING", periodEndsAt: iso(730) });
  await expect(stage(page)).toHaveAttribute("data-stage", "provisioning", { timeout: 10_000 });
  await expect(page.getByText("你可以离开这个页面")).toBeVisible();
  s.state.boxes = [box(7, "xiaolin", { passwordSet: false })];
  Object.assign(bought, { state: "COMPLETED", mailboxStatus: "ACTIVE" });
  await expect(stage(page)).toHaveAttribute("data-stage", "completed", { timeout: 10_000 });
  await page.getByRole("link", { name: "设置邮箱密码" }).click();
  await expect(page.getByRole("heading", { name: "设置邮箱密码" })).toBeVisible();
  // Looking at the result asked for nothing but the result.
  expect(new Set(s.state.calls.map((c) => c.method).filter((m) => /Purchase|Checkout/.test(m)))).toEqual(new Set(["CreatePurchase", "GetPurchase"]));
});

test("a slow confirmation says the page can be left, and a failed look changes nothing", async ({ page }) => {
  await page.clock.install();
  const s = await shop(page);
  s.state.shop.list = [buy(1)];
  await page.goto(`/purchases/${id(1)}/return`);
  await expect(page.getByText("通常只需要几秒")).toBeVisible();
  s.handlers.GetPurchase = () => fail(503, "unavailable", "unavailable");
  await page.clock.runFor(35_000);
  await expect(page.getByText("确认比平时慢一些。你可以离开这个页面")).toBeVisible();
  await expect(page.getByText("请不要再次付款")).toBeVisible();
  await expect(page.getByRole("button", { name: /付款/ })).toHaveCount(0);
});

// Scenario 6: not paid; going on, giving up, or running out of time.
test("an unpaid purchase can be continued or cancelled", async ({ page }) => {
  const s = await shop(page);
  s.state.shop.list = [buy(1)];
  await page.goto(`/purchases/${id(1)}`);
  await expect(stage(page)).toHaveAttribute("data-stage", "waiting");
  await expect(page.getByText(/会为你保留到/)).toBeVisible();
  await page.getByRole("button", { name: "继续付款" }).click();
  await page.waitForURL(checkoutOf(id(1)));

  await page.goto(`/purchases/${id(1)}`);
  await page.getByRole("button", { name: "取消购买" }).click();
  const dialog = page.getByRole("dialog");
  await expect(dialog).toContainText("付款页会立即失效");
  await dialog.getByRole("button", { name: "取消购买" }).click();
  await expect(stage(page)).toHaveAttribute("data-stage", "closed");
  await expect(page.getByText("你取消了这次购买，这笔购买已关闭，没有扣款。")).toBeVisible();
  await expect(page.getByRole("button", { name: "继续付款" })).toHaveCount(0);
  await expect(page.getByRole("link", { name: "重新选择套餐" })).toBeVisible();
});

test("a payment that was faster than the cancellation is shown as paid", async ({ page }) => {
  const s = await shop(page);
  s.state.shop.list = [buy(1)];
  const cancel = s.handlers.CancelPurchase!;
  s.handlers.CancelPurchase = (b) => {
    s.state.shop.list[0]!.state = "CONFIRMING";
    return cancel(b);
  };
  await page.goto(`/purchases/${id(1)}`);
  await page.getByRole("button", { name: "取消购买" }).click();
  await page.getByRole("dialog").getByRole("button", { name: "取消购买" }).click();
  await expect(stage(page)).toHaveAttribute("data-stage", "confirming");
  await expect(page.getByRole("button", { name: /付款/ })).toHaveCount(0);
});

test("every end is told apart", async ({ page }) => {
  const s = await shop(page);
  s.state.shop.list = [
    buy(1, { state: "CLOSED", reason: "expired" }),
    buy(2, { state: "REFUNDING", reason: "address_taken" }),
    buy(3, { state: "REFUNDED", reason: "domain_full" }),
    buy(4, { state: "PROVISIONING", mailboxStatus: "FAILED", mailboxId: id(8) }),
    buy(5, { state: "COMPLETED", kind: "RENEW", mailboxId: id(1), mailboxStatus: "ACTIVE", periodEndsAt: iso(400) }),
  ];
  for (const [n, text] of [
    [1, "没有在保留时间内付款，这笔购买已关闭，没有扣款"],
    [2, "开通时发现这个地址已被占用，这次购买没有成功，正在全额退款"],
    [3, "这笔购买已全额退款"],
    [4, "开通遇到了问题，管理员会处理。不需要再次付款"],
    [5, `续费成功，有效期到 ${long(400)}`],
  ] as const) {
    await page.goto(`/purchases/${id(n)}`);
    await expect(page.getByText(text)).toBeVisible();
    await expect(page.getByRole("button", { name: /付款/ })).toHaveCount(0);
  }
  await page.goto(`/purchases/${id(77)}`);
  await expect(page.getByText("没有找到这笔购买。")).toBeVisible();
});

test("the browser only ever goes to Stripe's checkout page", async ({ page }) => {
  const s = await shop(page);
  s.state.shop.list = [buy(1)];
  for (const bad of ["https://checkout.stripe.com.evil.example/x", "http://checkout.stripe.com/x", "https://evil.example/checkout.stripe.com", "javascript:alert(1)"]) {
    s.state.checkoutUrl = bad;
    await page.goto(`/purchases/${id(1)}`);
    await page.getByRole("button", { name: "继续付款" }).click();
    await expect(page.getByText("付款页的地址不正确，没有跳转")).toBeVisible();
    expect(new URL(page.url()).pathname).toBe(`/purchases/${id(1)}`);
  }
});

test("a refused order explains itself where it can be repaired", async ({ page }) => {
  const s = await shop(page);
  await page.goto(`/plans/${PLAN}`);
  await page.getByLabel("地址名").fill("taken");
  s.state.refuse.set("CreatePurchase", fail(409, "already_exists", "address_in_use"));
  await page.getByRole("button", { name: /去付款/ }).click();
  await expect(page.getByLabel("地址名")).toHaveAttribute("aria-invalid", "true");
  await expect(page.getByText("这个地址已被邮箱、别名或群组使用。")).toBeVisible();

  // The price changed since the page was opened: the new total is shown before anything is paid.
  s.state.shop.price = 5000;
  await page.getByLabel("地址名").fill("free");
  await page.getByRole("button", { name: "去付款 US$43.21" }).click();
  await expect(page.getByText("价格刚刚有变化，请核对新的金额后再提交。")).toBeVisible();
  await expect(page.getByRole("button", { name: "去付款 US$50.00" })).toBeVisible();
  expect(s.state.shop.list).toHaveLength(0);

  s.state.refuse.set("CreatePurchase", fail(400, "failed_precondition", "purchase_pending"));
  await page.getByRole("button", { name: /去付款/ }).click();
  await expect(page.getByText("你有一笔还没有付款的购买")).toBeVisible();
  await page.getByRole("link", { name: "查看购买记录" }).click();
  await expect(page).toHaveURL("/purchases");
  // Each attempt was a request of its own.
  const ids = s.calls("CreatePurchase").map((c) => c.body.mutationId);
  expect(new Set(ids).size).toBe(ids.length);
});

// Scenario 9.
test("an active mailbox is renewed from its end, an expired one from now", async ({ page }) => {
  const s = await shop(page, { boxes: [box(1, "lin", { expiresAt: iso(5) }), box(2, "old", { status: "EXPIRED", expiresAt: iso(-20), deleteAfter: iso(10) })] });
  await page.goto(`/mailboxes/${id(1)}`);
  await expect(page.getByText("需要继续使用请续费")).toBeVisible();
  await page.getByRole("link", { name: "续费" }).click();
  const summary = page.getByTestId("order-summary");
  await expect(summary).toContainText(`现在的到期日${long(5)}`);
  await expect(summary).toContainText(`新的到期日${long(5, 1)}`);
  await expect(summary).toContainText("新的周期开始之前可以全额退款");
  await expect(page.getByLabel("地址名")).toHaveCount(0);
  await page.getByRole("button", { name: /去付款/ }).click();
  await page.waitForURL(/^https:\/\/checkout\.stripe\.com\//);
  expect(s.calls("CreatePurchase").map((c) => c.body)).toMatchObject([{ kind: "PURCHASE_KIND_RENEW", mailboxId: id(1), years: 1 }]);

  // One renewal at a time.
  await page.goto(`/mailboxes/${id(1)}/renew`);
  await expect(page.getByText("你有一笔还没有付款的购买")).toBeVisible();
  await expect(page.getByTestId("order-form")).toHaveCount(0);

  await page.goto(`/mailboxes/${id(2)}`);
  await expect(page.getByText(`续费后会自动恢复，有效期从付款到账时重新计算。一直不续费的话，${long(10)}之后可能会被永久删除。`)).toBeVisible();
  await page.getByRole("link", { name: "续费" }).click();
  await expect(summary).toContainText(`新的到期日${long(0, 1)}`);
  await expect(summary).toContainText("付款后默认不能退款");
});

test("a mailbox that cannot be renewed points to the administrator", async ({ page }) => {
  const s = await shop(page, { boxes: [box(1, "a", { status: "SUSPENDED" }), box(2, "b", { status: "EXPIRED", expiresAt: iso(-1) }), box(3, "c", { expiresAt: iso(3) })] });
  s.state.shop.renewable = false; // also what a mailbox on a custom domain looks like
  for (const [n, text] of [[1, /管理员停用了这个邮箱/], [2, /请联系管理员延期/], [3, /请联系管理员延期/]] as const) {
    await page.goto(`/mailboxes/${id(n)}`);
    await expect(page.getByText(text)).toBeVisible();
    await expect(page.getByRole("link", { name: "续费" })).toHaveCount(0);
  }
  await page.goto(`/mailboxes/${id(3)}/renew`);
  await expect(page.getByText("这个邮箱现在不能自己续费，请联系管理员。")).toBeVisible();
});

// Scenario 16.
test("without payments nothing leads to buying, and the rest of OzMail is as before", async ({ page }) => {
  const s = await setup(page, { boxes: [box(1, "lin", { expiresAt: iso(3) })] });
  await page.goto("/");
  await expect(page.getByText("lin@mail.example.test")).toBeVisible();
  await expect(page.getByRole("navigation", { name: "主导航" }).getByRole("link")).toHaveText(["我的邮箱", "自有域名"]);
  await page.goto(`/mailboxes/${id(1)}`);
  await expect(page.getByText("需要继续使用请联系管理员延期")).toBeVisible();
  await expect(page.getByRole("link", { name: "续费" })).toHaveCount(0);
  await expect(page.getByRole("heading", { name: "修改邮箱密码" })).toBeVisible();
  await page.goto("/plans");
  await expect(page.getByText("现在没有可以购买的邮箱")).toBeVisible();
  expect(s.calls("CreatePurchase")).toHaveLength(0);
});

test("while payments are down the plans are shown but not for sale", async ({ page }) => {
  const s = await shop(page);
  s.state.shop.paymentsAvailable = false;
  await page.goto("/plans");
  await expect(page.getByText("付款服务暂时不可用")).toBeVisible();
  await expect(page.getByTestId("plans")).toContainText("US$43.21");
  await expect(page.getByRole("link", { name: "购买单个邮箱" })).toHaveCount(0);
  await page.goto(`/plans/${PLAN}`);
  await expect(page.getByText("读信和邮箱设置不受影响")).toBeVisible();
  await expect(page.getByTestId("order-form")).toHaveCount(0);
  // It broke down between opening the form and sending it.
  s.state.shop.paymentsAvailable = true;
  await page.goto(`/plans/${PLAN}`);
  await page.getByLabel("地址名").fill("later");
  s.state.refuse.set("CreatePurchase", fail(503, "unavailable", "billing_unavailable"));
  await page.getByRole("button", { name: /去付款/ }).click();
  await expect(page.getByText("付款服务暂时不可用，没有扣款")).toBeVisible();
});

test("a full domain says so instead of taking an order", async ({ page }) => {
  const s = await shop(page);
  s.state.shop.full = true;
  await page.goto("/plans");
  await expect(page.getByText("名额已满，暂时不能购买。")).toBeVisible();
  await expect(page.getByRole("link", { name: "购买单个邮箱" })).toHaveCount(0);
  await page.goto(`/plans/${PLAN}`);
  await expect(page.getByText("名额已满，暂时不能购买。")).toBeVisible();
  await expect(page.getByTestId("order-form")).toHaveCount(0);
});

test("the history lists everything and pages on", async ({ page }) => {
  const s = await shop(page);
  s.state.shop.list = Array.from({ length: 23 }, (_, i) => buy(i + 10, { email: `n${i}@mail.example.test`, state: i === 0 ? "AWAITING_PAYMENT" : "COMPLETED" }));
  await page.goto("/plans");
  await page.getByRole("link", { name: "购买记录" }).click();
  const rows = page.getByTestId("purchases").getByRole("listitem");
  await expect(rows).toHaveCount(20);
  await expect(rows.first()).toContainText("等待付款");
  await page.getByRole("button", { name: "加载更多" }).click();
  await expect(rows).toHaveCount(23);
  await expect(page.getByRole("button", { name: "加载更多" })).toHaveCount(0);
  await rows.nth(22).getByRole("link").click();
  await expect(page).toHaveURL(`/purchases/${id(32)}`);
});

test("signing in leads back to the result of a purchase", async ({ page }) => {
  await setup(page, { signedIn: false });
  await page.goto(`/purchases/${id(1)}/return`);
  await page.waitForURL(`${OZID}/login?**`);
  expect(new URL(page.url()).searchParams.get("return_path")).toBe(`/purchases/${id(1)}/return`);
});

test("the pages fit a phone", async ({ page }) => {
  const s = await shop(page, { boxes: [box(1, "a-rather-long-local-part-that-wraps-somewhere")] });
  s.state.shop.list = [buy(1, { email: "a-rather-long-local-part-that-wraps-somewhere@mail.example.test" }), buy(2, { state: "REFUNDING", reason: "address_taken" })];
  for (const path of ["/", "/plans", `/plans/${PLAN}`, `/mailboxes/${id(1)}`, "/purchases", `/purchases/${id(1)}`, `/purchases/${id(2)}`]) {
    await page.goto(path);
    await expect(page.getByRole("heading").first()).toBeVisible();
    expect(await noOverflow(page), path).toBe(true);
  }
});
