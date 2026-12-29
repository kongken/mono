import { expect, test } from "@playwright/test";
import { dom, id, noOverflow, OZID, setup } from "./fake";

const PAGE = `/domains/${id(1)}`;

test("a domain is verified over DNS, then used", async ({ page }) => {
  const s = await setup(page, { domains: [dom(1, "own.example.test", { status: "PENDING_DNS" })] });
  await page.goto("/");
  await page.getByRole("navigation", { name: "主导航" }).getByRole("link", { name: "自有域名" }).click();
  await expect(page.getByText("等待 DNS 验证")).toBeVisible();
  await page.getByRole("link", { name: "own.example.test" }).click();
  await expect(page).toHaveURL(PAGE);
  const records = page.getByRole("table");
  await expect(records.getByRole("row", { name: /TXT @ google-site-verification=abc/ })).toBeVisible();
  await expect(records.getByRole("row", { name: /MX @ smtp\.google\.com 1/ })).toBeVisible();
  await expect(page.getByRole("button", { name: "新建邮箱" })).toHaveCount(0);
  await page.getByRole("button", { name: "我已添加，立即验证" }).click();
  await expect(page.getByText(/还没有查到验证记录/)).toBeVisible();
  s.state.dnsReady = true;
  await page.getByRole("button", { name: "我已添加，立即验证" }).click();
  await expect(page.getByText("可用", { exact: true })).toBeVisible();
  await expect(page.getByText("还没有邮箱。")).toBeVisible();
  await expect(page.getByText("还没有群组。")).toBeVisible();
});

test("mailboxes: created within the plan, removed after a question", async ({ page }) => {
  const s = await setup(page, { domains: [dom(1, "own.example.test", { max: 2 })] });
  await page.goto(PAGE);
  const dialog = page.getByRole("dialog");
  const create = async (local: string) => {
    await page.getByRole("button", { name: "新建邮箱" }).click();
    await dialog.getByLabel("地址名").fill(local);
    await dialog.getByLabel("姓", { exact: true }).fill("张");
    await dialog.getByLabel("名", { exact: true }).fill("三");
    await dialog.getByRole("button", { name: "新建", exact: true }).click();
  };
  await create("hello");
  const list = page.getByRole("list", { name: "域名下的邮箱" });
  await expect(list.getByRole("listitem")).toHaveCount(1);
  await expect(list.getByText("开通中")).toBeVisible();
  await create("hello");
  await expect(dialog.getByText(/已被邮箱、别名或群组使用/)).toBeVisible();
  await dialog.getByLabel("地址名").fill("second");
  await dialog.getByRole("button", { name: "新建", exact: true }).click();
  await expect(list.getByRole("listitem")).toHaveCount(2);
  await expect(page.getByRole("heading", { name: "邮箱（2 / 2）" })).toBeVisible();
  await expect(page.getByRole("button", { name: "新建邮箱" })).toBeDisabled();
  for (const m of s.state.boxesOf.get(id(1))!) m.status = "ACTIVE";
  await expect(list.getByText("可用")).toHaveCount(2, { timeout: 10_000 });
  await page.getByRole("button", { name: "移除 second@own.example.test" }).click();
  await expect(dialog.getByText(/不能再恢复/)).toBeVisible();
  await dialog.getByRole("button", { name: "移除邮箱" }).click();
  await expect(list.getByText("已取消")).toBeVisible();
  await expect(page.getByRole("button", { name: "新建邮箱" })).toBeDisabled(); // it still takes a place
  expect(new Set(s.calls("CreateDomainMailbox").map((c) => c.body.mutationId)).size).toBe(3);
  expect(s.state.writesWithoutCsrf).toEqual([]);
});

test("aliases of a mailbox", async ({ page }) => {
  const s = await setup(page, { domains: [dom(1, "own.example.test")] });
  s.state.boxesOf.set(id(1), [{ ...s.state.boxes[0]!, id: id(20), email: "hello@own.example.test" }]);
  await page.goto(PAGE);
  await page.getByRole("button", { name: "管理 hello@own.example.test 的别名" }).click();
  const dialog = page.getByRole("dialog");
  await dialog.getByLabel("新别名").fill("sales");
  await dialog.getByRole("button", { name: "添加别名" }).click();
  await expect(dialog.getByRole("list", { name: "别名" })).toContainText("sales@own.example.test");
  await dialog.getByRole("button", { name: "删除别名 sales@own.example.test" }).click();
  await expect(dialog.getByText("还没有别名。")).toBeVisible();
  expect(s.calls("DeleteMailboxAlias")[0]!.body).toEqual({ domainId: id(1), mailboxId: id(20), alias: "sales@own.example.test" });
});

test("groups and their members", async ({ page }) => {
  await setup(page, { domains: [dom(1, "own.example.test")] });
  await page.goto(PAGE);
  const dialog = page.getByRole("dialog");
  await page.getByRole("button", { name: "新建群组" }).click();
  await dialog.getByLabel("地址名").fill("team");
  await dialog.getByLabel("名称").fill("团队");
  await dialog.getByRole("button", { name: "新建", exact: true }).click();
  await expect(page.getByText("团队，0 个成员")).toBeVisible();
  await page.getByRole("button", { name: "管理 team@own.example.test 的成员" }).click();
  await dialog.getByLabel("添加成员").fill("friend@example.com");
  await dialog.getByRole("button", { name: "添加", exact: true }).click();
  await expect(dialog.getByRole("list", { name: "成员" })).toContainText("friend@example.com");
  await page.keyboard.press("Escape");
  await expect(page.getByText("团队，1 个成员")).toBeVisible();
  await page.getByRole("button", { name: "管理 team@own.example.test 的成员" }).click();
  await dialog.getByRole("button", { name: "移除成员 friend@example.com" }).click();
  await expect(dialog.getByText(/还没有成员/)).toBeVisible();
  await page.keyboard.press("Escape");
  await page.getByRole("button", { name: "删除群组 team@own.example.test" }).click();
  await dialog.getByRole("button", { name: "删除群组" }).click();
  await expect(page.getByText("还没有群组。")).toBeVisible();
});

test("domains out of use explain themselves and offer nothing", async ({ page }) => {
  await setup(page, { domains: [dom(1, "a.example.test", { status: "SUSPENDED" }), dom(2, "b.example.test", { status: "EXPIRED" }), dom(3, "c.example.test", { status: "FAILED" })] });
  for (const [n, text] of [[1, /管理员停用了这个域名/], [2, /延期后会自动恢复/], [3, /请联系管理员处理/]] as const) {
    await page.goto(`/domains/${id(n)}`);
    await expect(page.getByText(text)).toBeVisible();
    await expect(page.getByRole("button", { name: /新建|验证/ })).toHaveCount(0);
    if (n !== 3) await expect(page.getByText(/群组不受影响，仍会把邮件转给成员/)).toBeVisible();
  }
  await page.goto(`/domains/${id(9)}`);
  await expect(page.getByText("没有找到这个域名。")).toBeVisible();
});

test("signing in comes back to the domain; without a domain the page says where they come from", async ({ page }) => {
  const s = await setup(page, { signedIn: false });
  await page.goto(PAGE);
  await page.waitForURL(`${OZID}/login?**`);
  expect(new URL(page.url()).searchParams.get("return_path")).toBe(PAGE);
  s.accounts.signIn(s.account);
  await page.goto("/domains");
  await expect(page.getByText(/自有域名由管理员发放/)).toBeVisible();
});

test("the domain pages fit a phone", async ({ page }) => {
  const s = await setup(page, { domains: [dom(1, "a-rather-long-label-for-a-domain-name.own.example.test"), dom(2, "own.example.test", { status: "PENDING_DNS" })] });
  s.state.boxesOf.set(id(1), [{ ...s.state.boxes[0]!, email: "a-rather-long-local-part@a-rather-long-label-for-a-domain-name.own.example.test" }]);
  s.state.groups = [{ id: "g1", email: "everybody-in-the-office@a-rather-long-label-for-a-domain-name.own.example.test", name: "很长的群组名称".repeat(6), members: [] }];
  for (const path of ["/domains", PAGE, `/domains/${id(2)}`]) {
    await page.goto(path);
    await expect(page.getByRole("heading").first()).toBeVisible();
    await page.waitForLoadState("networkidle");
    expect(await noOverflow(page), path).toBe(true);
  }
});
