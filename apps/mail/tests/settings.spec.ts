import { expect, test } from "@playwright/test";
import { box, fail, id, noOverflow, OZID, setup } from "./fake";

const PAGE = `/mailboxes/${id(1)}`;

test("name, aliases, two-step status and storage", async ({ page }) => {
  const s = await setup(page);
  await page.goto(PAGE);
  await expect(page.getByRole("list", { name: "别名" })).toHaveText("hi@mail.example.test");
  await expect(page.getByText(/管理员要求必须开启/)).toBeVisible();
  await expect(page.getByText("已用 3.0 GB，共 30.0 GB，其中邮件 1.0 GB。")).toBeVisible();
  await expect(page.getByText(/2026-12-26 的数据/)).toBeVisible();
  const name = page.getByRole("region", { name: "姓名" });
  await name.getByLabel("姓", { exact: true }).fill("周");
  await name.getByLabel("名", { exact: true }).fill("小周");
  await name.getByRole("button", { name: "保存姓名" }).click();
  await expect(name.getByText(/姓名已修改/)).toBeVisible();
  expect(s.calls("UpdateName")[0]!.body).toEqual({ mailboxId: id(1), givenName: "小周", familyName: "周" });
});

test("forwarding waits until the other mailbox agreed", async ({ page }) => {
  const s = await setup(page);
  await page.goto(PAGE);
  const card = page.getByRole("region", { name: "自动转发" });
  await expect(card.getByText("没有开启转发。")).toBeVisible();
  await card.getByLabel("转发到").fill("me@example.com");
  await card.getByRole("button", { name: "开启转发" }).click();
  await expect(card.getByText(/me@example.com 还没有确认/)).toBeVisible();
  await expect(card.getByText("没有开启转发。")).toBeVisible();
  s.state.settings.forwarding.addresses[0]!.verified = true;
  await card.getByLabel("这个邮箱里的原邮件").selectOption("归档");
  await card.getByRole("button", { name: "开启转发" }).click();
  await expect(card.getByText("正在转发到 me@example.com。")).toBeVisible();
  expect(s.calls("UpdateForwarding").at(-1)!.body.disposition).toBe("FORWARDING_DISPOSITION_ARCHIVE");
  await card.getByRole("button", { name: "关闭转发" }).click();
  await expect(card.getByText("没有开启转发。")).toBeVisible();
});

test("turning forwarding on needs a fresh password check, turning it off does not", async ({ page }) => {
  const s = await setup(page);
  Object.assign(s.state.settings.forwarding, { enabled: true, address: "me@example.com", addresses: [{ email: "me@example.com", verified: true }] });
  s.state.reauthNeeded = true;
  await page.goto(PAGE);
  const card = page.getByRole("region", { name: "自动转发" });
  await card.getByRole("button", { name: "更新转发" }).click();
  await expect(card.getByTestId("problem-reauth")).toBeVisible();
  await card.getByRole("button", { name: "关闭转发" }).click();
  await expect(card.getByText("没有开启转发。")).toBeVisible();
  await page.getByRole("button", { name: "退出所有设备" }).click();
  await page.getByRole("button", { name: "确认退出" }).click();
  await page.getByRole("region", { name: "安全" }).getByRole("button", { name: "前往 OzID 验证密码" }).click();
  await page.waitForURL(`${OZID}/security?**`);
});

test("the automatic reply covers the chosen days", async ({ page }) => {
  const s = await setup(page);
  s.state.settings.vacation = { enabled: false, subject: "旧的", formatted: true };
  await page.goto(PAGE);
  const card = page.getByRole("region", { name: "自动回复" });
  await expect(card.getByText(/保存后会替换它/)).toBeVisible();
  await card.getByLabel("开启自动回复").check();
  await card.getByLabel("主题").fill("");
  await card.getByRole("button", { name: "保存自动回复" }).click();
  await expect(card.getByText("开启自动回复需要填写主题或内容。")).toBeVisible();
  await card.getByLabel("内容").fill("下周回来");
  await card.getByLabel("开始日期").fill("2027-02-01");
  await card.getByLabel("结束日期").fill("2027-02-07");
  await card.getByRole("button", { name: "保存自动回复" }).click();
  await expect(card.getByText("自动回复已开启。")).toBeVisible();
  const sent = s.calls("UpdateVacation").at(-1)!.body.vacation;
  expect(new Date(sent.endsAt).getTime() - new Date(sent.startsAt).getTime()).toBe(7 * 864e5);
  await page.reload();
  await expect(card.getByLabel("结束日期")).toHaveValue("2027-02-07");
});

test("signing out everywhere asks first; an application is revoked", async ({ page }) => {
  const s = await setup(page);
  await page.goto(PAGE);
  await page.getByRole("button", { name: "退出所有设备" }).click();
  await page.getByRole("dialog").getByRole("button", { name: "返回" }).click();
  expect(s.calls("SignOut")).toHaveLength(0);
  await page.getByRole("button", { name: "退出所有设备" }).click();
  await page.getByRole("dialog").getByRole("button", { name: "确认退出" }).click();
  await expect(page.getByText("已退出所有设备。")).toBeVisible();
  await page.getByRole("button", { name: "撤销 日历同步" }).click();
  await expect(page.getByText("已撤销 日历同步 的访问。")).toBeVisible();
  await expect(page.getByText(/没有第三方应用可以访问/)).toBeVisible();
  expect(s.state.writesWithoutCsrf).toEqual([]);
});

test("one setting that is not available leaves the others alone", async ({ page }) => {
  const s = await setup(page);
  s.handlers.ListAppTokens = () => fail(400, "failed_precondition", "provider_unauthorized");
  s.handlers.GetStorageUsage = () => fail(400, "failed_precondition", "provider_not_ready");
  await page.goto(PAGE);
  await expect(page.getByRole("region", { name: "安全" }).getByText(/没有获得这项功能的授权/)).toBeVisible();
  await expect(page.getByText(/通常要等两到三天/)).toBeVisible();
  await expect(page.getByText("没有开启转发。")).toBeVisible();
  await expect(page.getByRole("button", { name: "退出所有设备" })).toBeEnabled();
});

test("the settings fit a phone", async ({ page }) => {
  const s = await setup(page, { boxes: [box(1, "a-rather-long-local-part-that-wraps-somewhere")] });
  s.state.settings.aliases = ["another-rather-long-local-part-that-has-to-wrap@mail.example.test"];
  await page.goto(PAGE);
  await expect(page.getByRole("list", { name: "别名" })).toBeVisible();
  expect(await noOverflow(page)).toBe(true);
});
