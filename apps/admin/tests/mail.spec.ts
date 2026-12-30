import { expect, test, type Page } from "@playwright/test";
import { mid } from "./fake-mail";
import { OZID, setup } from "./fake";

// The OzMail administration inside the console, against a fake BFF (UI behaviour only). The same rules
// against the real chain are in internal/mail/integration and internal/e2e (TestChainMail*).

const noOverflow = (page: Page) => page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth);
const inDays = (n: number) => new Date(Date.now() + n * 864e5).toISOString().slice(0, 10);

test.describe("who sees the mail administration", () => {
  test("other administrators have no mail section and make no mail call, even by address", async ({ page }) => {
    const s = await setup(page, { roles: ["ozid-admin", "metro-admin"] });
    await page.goto("/");
    await expect(page.getByTestId("sections").getByRole("link", { name: "用户", exact: true })).toBeVisible();
    await expect(page.getByTestId("sections").getByRole("link", { name: "邮箱" })).toHaveCount(0);
    for (const path of ["/mail", "/mail/plans", `/mail/mailboxes/${mid(11)}`]) {
      await page.goto(path);
      await expect(page.getByTestId("no-permission")).toBeVisible();
    }
    expect(s.mail.state.calls).toHaveLength(0);
  });

  test("a mail administrator gets this section and no user data", async ({ page }) => {
    const s = await setup(page, { roles: ["mail-admin"] });
    await page.goto("/");
    await expect(page.getByTestId("my-roles")).toHaveText("邮箱管理员");
    await page.getByTestId("sections").getByRole("link", { name: "邮箱" }).click();
    await expect(page.getByRole("rowheader", { name: "ada@mail.example.test" })).toBeVisible();
    for (const label of ["套餐", "域名用量", "审计日志"]) await expect(page.getByRole("navigation", { name: "邮箱分区" }).getByRole("link", { name: label })).toBeVisible();
    await page.goto("/users");
    await expect(page.getByTestId("no-permission")).toBeVisible();
    expect(s.admin.userCalls()).toHaveLength(0);
  });

  test("without the mail service there is no section and no page", async ({ page }) => {
    await setup(page, { roles: ["mail-admin"], mail: "absent" });
    await page.goto("/");
    await expect(page.getByText("这个环境没有部署邮箱服务")).toBeVisible();
    await page.goto("/mail");
    await expect(page.getByTestId("mail-absent")).toBeVisible();
  });

  test("an anonymous visitor goes to OzID and comes back to the page they asked for", async ({ page }) => {
    await setup(page, { signedIn: false });
    await page.goto("/mail/plans");
    await page.waitForURL(`${OZID}/login?**`);
    expect(new URL(page.url()).searchParams.get("return_path")).toBe("/mail/plans");
  });

  test("a closed perimeter shows no data", async ({ page }) => {
    const s = await setup(page, { roles: ["mail-admin"] });
    s.mail.state.perimeterClosed = true;
    await page.goto("/mail");
    await expect(page.getByTestId("problem-not_allowed")).toBeVisible();
    await expect(page.getByText("ada@mail.example.test")).toHaveCount(0);
  });
});

test("granting: provisioning is shown and becomes active on its own", async ({ page }) => {
  const s = await setup(page, { roles: ["mail-admin"] });
  await page.goto("/mail");
  await page.getByRole("button", { name: "发放邮箱" }).click();
  const dialog = page.getByRole("dialog");
  await dialog.getByRole("button", { name: "发放", exact: true }).click();
  await expect(dialog.getByText("请填写全部内容。")).toBeVisible();
  expect(s.mail.calls("GrantMailbox")).toHaveLength(0);
  // Only plans for single mailboxes are offered.
  await expect(dialog.getByLabel("套餐").locator("option")).toHaveCount(2);
  await dialog.getByLabel("用户 ID").fill(mid(81));
  await dialog.getByLabel("套餐").selectOption({ index: 1 });
  await dialog.getByLabel("地址名").fill("frank");
  await dialog.getByLabel("到期日").fill(inDays(90));
  // The answer to the first attempt is lost; repeating it grants nothing twice.
  s.mail.state.loseNextResponse = true;
  await dialog.getByRole("button", { name: "发放", exact: true }).click();
  await expect(dialog.getByRole("alert")).toBeVisible();
  await dialog.getByRole("button", { name: "发放", exact: true }).click();
  await expect(page.getByRole("heading", { name: "frank@mail.example.test" })).toBeVisible();
  await expect(page.getByText("开通中", { exact: true })).toBeVisible();
  const grants = s.mail.calls("GrantMailbox");
  expect(grants).toHaveLength(2);
  expect(grants[0]!.body.mutationId).toBe(grants[1]!.body.mutationId);
  expect(s.mail.state.boxes.filter((b) => b.email.startsWith("frank@"))).toHaveLength(1);
  s.mail.settle();
  await expect(page.getByText("正常", { exact: true })).toBeVisible({ timeout: 10_000 });
  expect(s.mail.state.writesWithoutCsrf).toEqual([]);
});

test("granting: a full domain, a taken address and an unknown account are said plainly", async ({ page }) => {
  const s = await setup(page, { roles: ["mail-admin"] });
  await page.goto("/mail");
  await page.getByRole("button", { name: "发放邮箱" }).click();
  const dialog = page.getByRole("dialog");
  await dialog.getByLabel("用户 ID").fill(mid(81));
  await dialog.getByLabel("套餐").selectOption({ index: 1 });
  await dialog.getByLabel("地址名").fill("ada");
  await dialog.getByLabel("到期日").fill(inDays(90));
  const grant = dialog.getByRole("button", { name: "发放", exact: true });
  await grant.click();
  await expect(dialog.getByText(/这个地址已经登记/)).toBeVisible();
  await dialog.getByLabel("用户 ID").fill(mid(79));
  await grant.click();
  await expect(dialog.getByText("没有这个 OzID 账号。")).toBeVisible();
  s.mail.state.maxAccounts = 5;
  await dialog.getByLabel("用户 ID").fill(mid(81));
  await dialog.getByLabel("地址名").fill("gina");
  await grant.click();
  await expect(dialog.getByText(/已达到上限/)).toBeVisible();
  const ids = s.mail.calls("GrantMailbox").map((c) => c.body.mutationId);
  expect(new Set(ids).size).toBe(ids.length); // a changed form is a new request
  await page.keyboard.press("Escape");
  await page.getByRole("link", { name: "域名用量" }).click();
  await expect(page.getByRole("row", { name: /mail\.example\.test 5 1 5 0/ })).toBeVisible();
});

test("lifecycle: suspend, resume, extend, cancel; each state offers only what it allows", async ({ page }) => {
  await setup(page, { roles: ["mail-admin"] });
  await page.goto(`/mail/mailboxes/${mid(11)}`);
  const act = async (label: string) => {
    await page.getByRole("button", { name: label, exact: true }).click();
    await page.getByRole("dialog").getByRole("button", { name: label, exact: true }).click();
    await expect(page.getByRole("dialog")).toHaveCount(0);
  };
  await act("停用");
  await expect(page.getByText("已停用", { exact: true })).toBeVisible();
  await expect(page.getByRole("button", { name: "确认删除" })).toHaveCount(0);
  await act("恢复");
  await expect(page.getByText("正常", { exact: true })).toBeVisible();
  await act("取消");
  await expect(page.getByText("已取消", { exact: true })).toBeVisible();
  for (const label of ["停用", "恢复", "延期", "取消", "确认删除"]) await expect(page.getByRole("button", { name: label, exact: true })).toHaveCount(0);

  await page.goto(`/mail/mailboxes/${mid(14)}`);
  await page.getByRole("button", { name: "延期" }).click();
  await page.getByLabel("新的到期日").fill(inDays(-10));
  await page.getByRole("dialog").getByRole("button", { name: "延期" }).click();
  await expect(page.getByRole("dialog").getByText(/到期时间必须晚于现在/)).toBeVisible();
  await page.getByLabel("新的到期日").fill(inDays(100));
  await page.getByRole("dialog").getByRole("button", { name: "延期" }).click();
  await expect(page.getByText("正常", { exact: true })).toBeVisible();
});

test("deleting needs 30 days, the typed address and a confirmation", async ({ page }) => {
  const s = await setup(page, { roles: ["mail-admin"] });
  await page.goto("/mail");
  await page.getByLabel("状态").selectOption("待确认删除");
  await page.getByRole("button", { name: "查询" }).click();
  await expect(page.getByRole("rowheader")).toHaveCount(1);
  await page.getByRole("link", { name: "cid@mail.example.test" }).click();
  await page.getByRole("button", { name: "确认删除" }).click();
  const confirm = page.getByRole("dialog").getByRole("button", { name: "确认删除" });
  await expect(confirm).toBeDisabled();
  await page.getByLabel("输入邮箱地址以确认").fill("dot@mail.example.test");
  await expect(confirm).toBeDisabled();
  await page.getByLabel("输入邮箱地址以确认").fill("cid@mail.example.test");
  await confirm.click();
  await expect(page.getByText("正在同步到 Workspace…")).toBeVisible();
  s.mail.settle();
  await expect(page.getByText("已删除", { exact: true })).toBeVisible({ timeout: 10_000 });
});

test("a failed provisioning says why and can be retried; a stale page changes nothing", async ({ page }) => {
  const s = await setup(page, { roles: ["mail-admin"] });
  await page.goto(`/mail/mailboxes/${mid(12)}`);
  await expect(page.getByText(/原账号没有任何改动/)).toBeVisible();
  s.mail.state.boxes.find((b) => b.id === mid(12))!.revision += 1; // somebody else was faster
  await page.getByRole("button", { name: "重试开通" }).click();
  await page.getByRole("dialog").getByRole("button", { name: "重试开通" }).click();
  await expect(page.getByRole("dialog").getByText(/已被他人修改/)).toBeVisible();
  await page.getByRole("dialog").getByRole("button", { name: "返回" }).click();
  await page.getByRole("button", { name: "重试开通" }).click();
  await page.getByRole("dialog").getByRole("button", { name: "重试开通" }).click();
  await expect(page.getByText("开通中", { exact: true })).toBeVisible();
  await expect(page.getByRole("cell", { name: "重试开通" })).toBeVisible(); // the mailbox's own audit
});

test("plans are created and changed; the form refuses what is not an amount", async ({ page }) => {
  const s = await setup(page, { roles: ["mail-admin"] });
  await page.goto("/mail/plans");
  await page.getByRole("button", { name: "新建套餐" }).click();
  const dialog = page.getByRole("dialog");
  await dialog.getByLabel("名称").fill("学生邮箱");
  await dialog.getByLabel("价格").fill("1.234");
  await dialog.getByRole("button", { name: "保存" }).click();
  await expect(dialog.getByText("价格不是有效的金额。")).toBeVisible();
  await dialog.getByLabel("价格").fill("1.2");
  await dialog.getByRole("button", { name: "保存" }).click();
  await expect(page.getByRole("row", { name: /学生邮箱 单个邮箱 mail\.example\.test 1\.20 CNY/ })).toBeVisible();
  await page.getByRole("button", { name: "修改 个人邮箱" }).click();
  await dialog.getByLabel(/可以发放/).uncheck();
  await dialog.getByRole("button", { name: "保存" }).click();
  await expect(page.getByRole("row", { name: /个人邮箱.*已停用/ })).toBeVisible();
  expect(s.mail.calls("UpdatePlan")[0]!.body).toMatchObject({ expectedRevision: "1", priceMinor: "990" });
});

test("custom domains: granted, waiting for DNS, suspended, and what each state offers", async ({ page }) => {
  const s = await setup(page, { roles: ["mail-admin"] });
  await page.goto("/mail/domains");
  await expect(page.getByRole("row", { name: /one\.example\.test 正常.* 2 \/ 5/ })).toBeVisible();
  await page.getByRole("button", { name: "发放域名" }).click();
  const dialog = page.getByRole("dialog");
  await expect(dialog.getByLabel("套餐").locator("option")).toHaveCount(2); // only plans for custom domains
  await dialog.getByLabel("用户 ID").fill(mid(81));
  await dialog.getByLabel("套餐").selectOption({ index: 1 });
  await dialog.getByLabel("域名").fill("one.example.test");
  await dialog.getByLabel("到期日").fill(inDays(90));
  await dialog.getByRole("button", { name: "发放", exact: true }).click();
  await expect(dialog.getByText(/这个域名已经登记/)).toBeVisible();
  await dialog.getByLabel("域名").fill("new.example.test");
  await dialog.getByRole("button", { name: "发放", exact: true }).click();
  await expect(page.getByRole("heading", { name: "new.example.test" })).toBeVisible();
  await expect(page.getByText("登记中", { exact: true })).toBeVisible();
  s.mail.settle();
  await expect(page.getByText("等待 DNS 验证", { exact: true })).toBeVisible({ timeout: 10_000 });
  await expect(page.getByRole("button", { name: "停用", exact: true })).toHaveCount(0);

  await page.goto(`/mail/domains/${mid(31)}`);
  await page.getByRole("button", { name: "停用", exact: true }).click();
  await expect(dialog.getByText(/域名下的全部邮箱立即不能使用/)).toBeVisible();
  await expect(dialog.getByText(/群组不会停用/)).toBeVisible();
  await dialog.getByRole("button", { name: "停用", exact: true }).click();
  await expect(page.getByText("已停用", { exact: true })).toBeVisible();
  await expect(page.getByText(/发给群组的邮件仍会转给成员/)).toBeVisible();
  await page.getByRole("button", { name: "取消", exact: true }).click();
  await expect(dialog.getByText(/群组立即删除/)).toBeVisible();
  await page.keyboard.press("Escape");
  // A mailbox that stopped with its domain cannot be resumed on its own.
  await page.goto(`/mail/mailboxes/${mid(16)}`);
  await expect(page.getByText(/随所属域名停用/)).toBeVisible();
  await expect(page.getByRole("button", { name: "取消", exact: true })).toBeVisible();
  await expect(page.getByRole("button", { name: "恢复", exact: true })).toHaveCount(0);
  await page.goto(`/mail/domains/${mid(34)}`);
  await expect(page.getByText(/原域名没有任何改动/)).toBeVisible();
  await expect(page.getByRole("button", { name: "重试登记" })).toBeVisible();
});

test("deleting a domain wants its name", async ({ page }) => {
  const s = await setup(page, { roles: ["mail-admin"] });
  await page.goto("/mail/domains");
  await page.getByLabel("状态").selectOption("待确认删除");
  await page.getByRole("button", { name: "查询" }).click();
  await page.getByRole("link", { name: "old.example.test" }).click();
  await page.getByRole("button", { name: "确认删除" }).click();
  const confirm = page.getByRole("dialog").getByRole("button", { name: "确认删除" });
  await expect(confirm).toBeDisabled();
  await page.getByLabel("输入域名以确认").fill("old.example.test");
  await confirm.click();
  await expect(page.getByText("正在同步到 Workspace…")).toBeVisible();
  s.mail.settle();
  await expect(page.getByText("已删除", { exact: true })).toBeVisible({ timeout: 10_000 });
});

test("the pages fit a phone", async ({ page }) => {
  await setup(page, { roles: ["mail-admin"] });
  for (const path of ["/mail", "/mail/plans", "/mail/usage", "/mail/audit", "/mail/domains", `/mail/mailboxes/${mid(13)}`, `/mail/domains/${mid(31)}`]) {
    await page.goto(path);
    await expect(page.getByRole("heading").first()).toBeVisible();
    expect(await noOverflow(page), path).toBe(true);
  }
});
