import { expect, test } from "@playwright/test";

test("宽表独立滚动，阅读器可全屏和在新标签页重开", async ({ page }) => {
  await page.goto("/studio?demo=1", { waitUntil: "networkidle" });
  await page.evaluate(() => {
    const columns = "账号ID|平台|平台说明|登录邮箱/用户名|收件邮箱/别名|UID|状态|安全项|最近证据日期|密码|备注|平台地址";
    const row = "AC-001|Example|测试账号与邮箱|reader@example.com|同登录邮箱|123456|待验证|验证提醒|2026-11-22|待填写|" +
      "这是一段需要换行的说明。".repeat(8) + "|https://example.com";
    const doc = {
      id: "wide", title: "宽表测试", updated_at: new Date().toISOString(), head_version: 1,
      content_markdown: ["## 账号主表", "", columns, columns.split("|").map(() => "---").join("|"), ...Array(16).fill(row)].join("\n"),
    };
    localStorage.setItem("xingyu-studio-writing-v1", JSON.stringify({ documents: [doc], spaces: [], posts: [], links: [], revisions: {} }));
    window.dispatchEvent(new CustomEvent("xingyu:read-doc", { detail: doc.id }));
  });
  const reader = page.locator(".cmd-reader");
  const table = reader.locator(".md-table-sandbox");
  await expect(table).toBeVisible();
  expect(await table.evaluate(el => el.scrollWidth > el.clientWidth)).toBe(true);
  expect(await table.locator("th").evaluateAll(cells => cells.every(cell => cell.clientHeight < 60))).toBe(true);
  const first = table.locator("td").first();
  const heading = table.locator("th").nth(1);
  const left = await first.evaluate(el => el.getBoundingClientRect().left);
  const top = await heading.evaluate(el => el.getBoundingClientRect().top);
  await table.evaluate(el => el.scrollTo(140, 160));
  await expect.poll(() => table.evaluate(el => el.scrollTop > 0 && el.scrollLeft > 0)).toBe(true);
  expect(await first.evaluate(el => el.getBoundingClientRect().left)).toBeCloseTo(left, 0);
  expect(await heading.evaluate(el => el.getBoundingClientRect().top)).toBeCloseTo(top, 0);
  await reader.getByRole("button", { name: "全屏阅读" }).click();
  await expect.poll(() => reader.evaluate(el => el.getBoundingClientRect().width)).toBe(page.viewportSize()!.width);
  const popup = page.waitForEvent("popup");
  await reader.getByRole("link", { name: "在新标签页打开" }).click();
  const tab = await popup;
  await expect(tab.locator(".cmd-reader.is-expanded h2")).toHaveText("账号主表");
  await tab.reload();
  await expect(tab.locator(".cmd-reader.is-expanded h2")).toHaveText("账号主表");
  await tab.close();
  await page.keyboard.press("Escape");
  await expect(reader).toBeVisible();
  await expect(reader).not.toHaveClass(/is-expanded/);
  await page.setViewportSize({ width: 360, height: 740 });
  await expect.poll(() => reader.evaluate(el => el.clientWidth)).toBe(360);
  expect(await reader.locator(".cmd-reader-head").evaluate(el => el.scrollWidth <= el.clientWidth)).toBe(true);
  expect(await reader.locator(".cmd-reader-stage").evaluate(el => el.scrollWidth <= el.clientWidth)).toBe(true);
  await page.keyboard.press("Escape");
  await expect(reader).toHaveCount(0);
});
