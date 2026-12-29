import { expect, test } from "@playwright/test";
import { box, fail, id, iso, noOverflow, OZID, setup } from "./fake";

const PASSWORD = "Brand-new-phrase-42";

test("an anonymous visitor goes to OzID and comes back to the page they asked for", async ({ page }) => {
  const s = await setup(page, { signedIn: false });
  await page.goto(`/mailboxes/${id(1)}`);
  await page.waitForURL(`${OZID}/login?**`);
  const url = new URL(page.url());
  expect(url.searchParams.get("app_id")).toBe("mail");
  expect(url.searchParams.get("return_path")).toBe(`/mailboxes/${id(1)}`);
  expect(s.state.calls).toHaveLength(0);
});

test("somebody without a mailbox is told where mailboxes come from", async ({ page }) => {
  await setup(page, { boxes: [] });
  await page.goto("/");
  await expect(page.getByText("邮箱由管理员发放")).toBeVisible();
});

test("a new mailbox goes from provisioning to active by itself, then gets its password", async ({ page }) => {
  const s = await setup(page, { boxes: [box(1, "lin", { status: "PROVISIONING", passwordSet: false })] });
  await page.goto("/");
  await expect(page.getByText("开通中", { exact: true })).toBeVisible();
  s.state.boxes[0]!.status = "ACTIVE";
  await expect(page.getByText("可用", { exact: true })).toBeVisible({ timeout: 10_000 });
  await expect(page.getByText("还没有设置密码")).toBeVisible();
  await page.getByRole("link", { name: "lin@mail.example.test" }).click();
  await expect(page.getByRole("heading", { name: "设置邮箱密码" })).toBeVisible();

  await page.getByLabel("新密码", { exact: true }).fill("short");
  await page.getByLabel("再次输入新密码").fill("short");
  await page.getByRole("button", { name: "设置密码" }).click();
  await expect(page.getByLabel("新密码", { exact: true })).toHaveAttribute("aria-invalid", "true");
  await page.getByLabel("新密码", { exact: true }).fill(PASSWORD);
  await page.getByRole("button", { name: "设置密码" }).click();
  await expect(page.getByText("两次输入的密码不一致。")).toBeVisible();
  expect(s.calls("SetPassword")).toHaveLength(0);

  await page.getByLabel("再次输入新密码").fill(PASSWORD);
  await page.getByRole("button", { name: "设置密码" }).click();
  await expect(page.getByText(/密码已设置/)).toBeVisible();
  expect(s.calls("SetPassword").map((c) => c.body)).toEqual([{ mailboxId: id(1), password: PASSWORD }]);
  await expect(page.getByRole("heading", { name: "修改邮箱密码" })).toBeVisible();
  // The password is not kept in the page, the address or the storage.
  await expect(page.getByLabel("新密码", { exact: true })).toHaveValue("");
  const kept = await page.evaluate(() => JSON.stringify([{ ...localStorage }, { ...sessionStorage }, location.href, document.documentElement.outerHTML]));
  expect(kept).not.toContain(PASSWORD);
  expect(s.state.writesWithoutCsrf).toEqual([]);
});

test("an old password check offers the confirmation at OzID and keeps nothing", async ({ page }) => {
  const s = await setup(page);
  s.state.reauthNeeded = true;
  await page.goto(`/mailboxes/${id(1)}`);
  await page.getByLabel("新密码", { exact: true }).fill(PASSWORD);
  await page.getByLabel("再次输入新密码").fill(PASSWORD);
  await page.getByRole("button", { name: "修改密码" }).click();
  await page.getByRole("button", { name: "前往 OzID 验证密码" }).click();
  await page.waitForURL(`${OZID}/security?**`);
  expect(page.url()).not.toContain(PASSWORD);
  expect(new URL(page.url()).searchParams.get("return_path")).toBe(`/mailboxes/${id(1)}`);
});

test("a refused password says what to do", async ({ page }) => {
  const s = await setup(page);
  await page.goto(`/mailboxes/${id(1)}`);
  for (const [refusal, text] of [
    [fail(400, "invalid_argument", "password_rejected"), /换一个更强的密码/],
    [fail(503, "unavailable", "provider_unavailable"), /没有做任何修改/],
  ] as const) {
    s.state.refuse.set("SetPassword", refusal);
    await page.getByLabel("新密码", { exact: true }).fill(PASSWORD);
    await page.getByLabel("再次输入新密码").fill(PASSWORD);
    await page.getByRole("button", { name: "修改密码" }).click();
    await expect(page.getByText(text)).toBeVisible();
  }
});

test("only an active mailbox offers changes; the others explain themselves", async ({ page }) => {
  await setup(page, { boxes: [box(1, "a", { status: "EXPIRED", expiresAt: iso(-1) }), box(2, "b", { status: "SUSPENDED" }), box(3, "c", { status: "FAILED" }), box(4, "d", { status: "CANCELLED" })] });
  for (const [n, text] of [[1, /延期后会自动恢复/], [2, /管理员停用了这个邮箱/], [3, /请联系管理员处理/], [4, /之后会被删除/]] as const) {
    await page.goto(`/mailboxes/${id(n)}`);
    await expect(page.getByText(text)).toBeVisible();
    await expect(page.getByRole("button", { name: /密码/ })).toHaveCount(0);
  }
  await page.goto(`/mailboxes/${id(9)}`);
  await expect(page.getByText("没有找到这个邮箱。")).toBeVisible();
});

test("the end is announced seven days and one day ahead", async ({ page }) => {
  await setup(page, { boxes: [box(1, "later", { expiresAt: iso(8) }), box(2, "week", { expiresAt: iso(5.5) }), box(3, "today", { expiresAt: iso(0.5) })] });
  await page.goto("/");
  await expect(page.getByTestId("mailboxes").getByRole("listitem")).toHaveCount(3);
  await expect(page.getByText("邮箱将在 6 天后到期")).toBeVisible();
  await expect(page.getByText("邮箱将在 24 小时内到期")).toBeVisible();
  await expect(page.getByText(/后到期/)).toHaveCount(1);
});

test("when the browser's session becomes another account, the page does not show the old one's mailboxes", async ({ page }) => {
  const s = await setup(page);
  await page.goto("/");
  await expect(page.getByText("lin@mail.example.test")).toBeVisible();
  const other = s.accounts.addAccount({ email: "other@example.com", password: "correct horse battery", displayName: "小周", roles: [] });
  s.accounts.signIn(other);
  s.state.boxes = [box(5, "zhou")];
  await page.evaluate(() => document.dispatchEvent(new Event("visibilitychange")));
  await expect(page.getByText("zhou@mail.example.test")).toBeVisible();
  await expect(page.getByText("lin@mail.example.test")).toHaveCount(0);
});

test("the pages fit a phone", async ({ page }) => {
  await setup(page, { boxes: [box(1, "a-rather-long-local-part-that-wraps-somewhere", { expiresAt: iso(0.5) })] });
  for (const path of ["/", `/mailboxes/${id(1)}`]) {
    await page.goto(path);
    await expect(page.getByRole("heading").first()).toBeVisible();
    expect(await noOverflow(page), path).toBe(true);
  }
});
