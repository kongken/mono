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
    for (const label of ["托管域名", "套餐", "审计日志"]) await expect(page.getByRole("navigation", { name: "邮箱分区" }).getByRole("link", { name: label })).toBeVisible();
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
  s.mail.state.hosts[0]!.maxAccounts = 5;
  await dialog.getByLabel("用户 ID").fill(mid(81));
  await dialog.getByLabel("地址名").fill("gina");
  await grant.click();
  await expect(dialog.getByText(/已达到上限/)).toBeVisible();
  const ids = s.mail.calls("GrantMailbox").map((c) => c.body.mutationId);
  expect(new Set(ids).size).toBe(ids.length); // a changed form is a new request
  await page.keyboard.press("Escape");
  await page.getByRole("link", { name: "托管域名" }).click();
  await expect(page.getByRole("row", { name: /^mail\.example\.test 已启用 5 1 5 0 / })).toBeVisible();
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

test("hosted domains: added after Google agrees, changed, disabled, and the audit says what changed", async ({ page }) => {
  const s = await setup(page, { roles: ["mail-admin"] });
  await page.goto("/mail/hosts");
  await page.getByRole("button", { name: "添加域名" }).click();
  const dialog = page.getByRole("dialog");
  const add = dialog.getByRole("button", { name: "核对并添加" });
  await dialog.getByLabel("域名").fill("absent.example.test");
  await dialog.getByLabel("委派管理员").fill("nobody@mail.example.test");
  await dialog.getByLabel("账号上限").fill("0");
  await add.click();
  await expect(dialog.getByText(/请填写 1 到 1000000 之间的整数/)).toBeVisible();
  await expect(dialog.getByLabel("账号上限")).toHaveAttribute("aria-invalid", "true");
  await expect(dialog.getByLabel("账号上限")).toBeFocused();
  expect(s.mail.calls("CreateHostedDomain")).toHaveLength(0);
  await dialog.getByLabel("账号上限").fill("2");
  await add.click();
  await expect(dialog.getByText(/没有这个管理员账号/)).toBeVisible();
  await dialog.getByLabel("委派管理员").fill("workspace-admin@mail.example.test");
  await add.click();
  await expect(dialog.getByText(/Workspace 里没有这个域名/)).toBeVisible();
  await dialog.getByLabel("域名").fill("other.example.test");
  await add.click();
  await expect(dialog.getByText("这个域名已经在托管了。")).toBeVisible();
  // The answer to an addition is lost; repeating it adds nothing twice.
  await dialog.getByLabel("域名").fill("new.example.test");
  s.mail.state.loseNextResponse = true;
  await add.click();
  await expect(dialog.getByRole("alert")).toBeVisible();
  await add.click();
  await expect(dialog).toBeHidden();
  const row = page.getByRole("row", { name: /^new\.example\.test/ });
  await expect(row).toContainText("已启用");
  const sent = s.mail.calls("CreateHostedDomain").map((c) => c.body.mutationId);
  expect(sent.at(-1)).toBe(sent.at(-2));
  expect(new Set(sent).size).toBe(sent.length - 1);

  // The new domain is there for plans at once.
  await page.getByRole("link", { name: "套餐" }).click();
  await page.getByRole("button", { name: "新建套餐" }).click();
  await expect(dialog.getByLabel("域名").locator("option")).toHaveText(["mail.example.test", "other.example.test", "new.example.test"]);
  await page.keyboard.press("Escape");

  await page.getByRole("link", { name: "托管域名" }).click();
  await page.getByRole("button", { name: "修改 mail.example.test" }).click();
  await expect(dialog.getByText("现在已用 5 个。")).toBeVisible();
  await dialog.getByLabel("账号上限").fill("4");
  await expect(dialog.getByText(/上限低于已用数量/)).toBeVisible();
  await dialog.getByLabel(/可以新增/).uncheck();
  await dialog.getByRole("button", { name: "保存" }).click();
  await expect(page.getByRole("row", { name: /^mail\.example\.test 已停用 5 1 4 0 / })).toBeVisible();
  await page.getByRole("link", { name: "审计日志" }).click();
  const entry = page.getByRole("row", { name: /修改托管域名/ });
  await expect(entry).toContainText("状态：已启用 → 已停用");
  await expect(entry).toContainText("账号上限：6 → 4");
  await expect(entry).toContainText("mail.example.test");
  await expect(page.getByRole("row", { name: /添加托管域名/ })).toContainText("委派管理员：无 → w***@mail.example.test");
});

test("hosted domains: removal names what is in the way, and a stale page changes nothing", async ({ page }) => {
  const s = await setup(page, { roles: ["mail-admin"] });
  await page.goto("/mail/hosts");
  const dialog = page.getByRole("dialog");
  await page.getByRole("button", { name: "移除 mail.example.test" }).click();
  await expect(dialog.getByRole("heading", { name: "还不能移除" })).toBeVisible();
  for (const text of [/2 个可发放的套餐/, /4 个邮箱/, /1 个等待付款的购买/, /4 个用户的自有域名/, /个有效订单/]) await expect(dialog.getByText(text)).toBeVisible();
  await expect(dialog.getByRole("button", { name: "移除", exact: true })).toHaveCount(0);
  await dialog.getByRole("button", { name: "返回" }).click();
  expect(s.mail.calls("RemoveHostedDomain")).toHaveLength(0);

  // What was in the way is gone: the dialog looks again, without loading the page.
  const other = s.mail.state.hosts[1]!;
  const plan = { ...s.mail.state.plans[0]!, id: mid(3), domain: other.domain };
  s.mail.state.plans.push(plan);
  const open = page.getByRole("button", { name: "移除 other.example.test" });
  const confirm = dialog.getByRole("button", { name: "移除", exact: true });
  await open.click();
  await expect(dialog.getByText(/1 个可发放的套餐/)).toBeVisible();
  await dialog.getByRole("button", { name: "返回" }).click();
  plan.active = false;
  await open.click();
  await expect(dialog.getByText(/不会删除 Google Workspace 里的域名和任何账号/)).toBeVisible();

  // Somebody else changes it, or begins to use it, while the question is on the screen.
  other.revision += 1;
  await confirm.click();
  await expect(dialog.getByText(/已被他人修改/)).toBeVisible();
  await dialog.getByRole("button", { name: "返回" }).click();
  await open.click();
  await expect(confirm).toBeVisible();
  plan.active = true;
  await confirm.click();
  await expect(dialog.getByText(/刚刚又有了关联的内容/)).toBeVisible();
  await dialog.getByRole("button", { name: "返回" }).click();
  expect(s.mail.state.hosts).toHaveLength(2);

  plan.active = false;
  await open.click();
  await confirm.click();
  // Rows are hidden from getByRole while a dialog is open, so it has to be gone first.
  await expect(dialog).toBeHidden();
  await expect(page.getByRole("row", { name: /^mail\.example\.test/ })).toBeVisible();
  await expect(page.getByRole("row", { name: /^other\.example\.test/ })).toHaveCount(0);
  expect(s.mail.state.hosts.map((h) => h.domain)).toEqual(["mail.example.test"]);
});

test("hosted domains: a late answer closes only the dialog it belongs to", async ({ page }) => {
  await setup(page, { roles: ["mail-admin"] });
  let answer = () => {};
  const held = new Promise<void>((resolve) => (answer = resolve));
  await page.route("**/UpdateHostedDomain", async (route) => {
    await held;
    await route.fallback();
  });
  await page.goto("/mail/hosts");
  await page.getByRole("button", { name: "修改 mail.example.test" }).click();
  const dialog = page.getByRole("dialog");
  await dialog.getByLabel("账号上限").fill("9");
  await dialog.getByRole("button", { name: "保存" }).click();
  await expect(dialog.getByRole("button", { name: "正在保存…" })).toBeDisabled();
  await page.keyboard.press("Escape");
  await page.getByRole("button", { name: "修改 other.example.test" }).click();
  await dialog.getByLabel("账号上限").fill("7");
  answer();
  // The list behind the dialog shows the first change; the second form is still there with its input.
  await expect(page.locator("tr", { hasText: "mail.example.test" }).first()).toContainText("9");
  await expect(dialog.getByRole("heading", { name: "修改 other.example.test" })).toBeVisible();
  await expect(dialog.getByLabel("账号上限")).toHaveValue("7");
});

test("hosted domains: an old password check leads to OzID, and an empty list says what to do", async ({ page }) => {
  const s = await setup(page, { roles: ["mail-admin"] });
  s.accounts.state.authenticatedAt = Date.now() - 16 * 60_000;
  await page.goto("/mail/hosts");
  await page.getByRole("button", { name: "修改 mail.example.test" }).click();
  const dialog = page.getByRole("dialog");
  await dialog.getByLabel("账号上限").fill("9");
  await dialog.getByRole("button", { name: "保存" }).click();
  await expect(dialog.getByTestId("problem-reauth")).toBeVisible();
  expect(s.mail.state.hosts[0]!.maxAccounts).toBe(6);
  await dialog.getByRole("button", { name: "前往 OzID 验证密码" }).click();
  await page.waitForURL(`${OZID}/**`);
  expect(new URL(page.url()).searchParams.get("return_path")).toBe("/mail/hosts");

  s.mail.state.hosts = [];
  await page.goto("/mail/hosts");
  await expect(page.getByText(/还没有托管域名/)).toBeVisible();
  await page.getByRole("link", { name: "套餐" }).click();
  await page.getByRole("button", { name: "新建套餐" }).click();
  await dialog.getByRole("link", { name: "去“托管域名”添加" }).click();
  await expect(page.getByRole("button", { name: "添加域名" })).toBeVisible();
});

test("the pages fit a phone", async ({ page }) => {
  await setup(page, { roles: ["mail-admin"] });
  for (const path of ["/mail", "/mail/plans", "/mail/hosts", "/mail/audit", "/mail/domains", `/mail/mailboxes/${mid(13)}`, `/mail/domains/${mid(31)}`]) {
    await page.goto(path);
    await expect(page.getByRole("heading").first()).toBeVisible();
    expect(await noOverflow(page), path).toBe(true);
  }
});
