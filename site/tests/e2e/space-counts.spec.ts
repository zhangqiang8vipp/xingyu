import { expect, test } from "@playwright/test";

test("目录累计所有下级空间及本层和下级文章，筛选不改变统计", async ({ page }) => {
  await page.addInitScript(() => {
    const spaces = ["项目", "TrustMore", "其他", "自动记录", "空空间", "归档"].map((name, i) => ({
      id: String(i), name, workspace_id: "demo", description: "",
      parent_space_id: [null, "0", "0", "2", null, null][i],
    }));
    const documents = ["0", "1", "1", "3"].map((space_id, i) => ({
      space_id, id: String(i), title: "文档" + i, summary: "", tags: [], updated_at: new Date().toISOString(),
    }));
    localStorage.setItem("xingyu-studio-writing-v1", JSON.stringify({ spaces, documents, posts: [], links: [], revisions: {} }));
  });
  await page.goto("/studio?view=library&demo=1&space=1");
  const counts = (name: string) => page.locator(".wr-space-item").filter({ hasText: name }).locator(".wr-space-counts > span");
  await expect(counts("项目")).toHaveText(["3", "4"]);
  await expect(counts("TrustMore")).toHaveText(["0", "2"]);
  await expect(counts("其他")).toHaveText(["1", "1"]);
  await expect(counts("空空间")).toHaveText(["0", "0"]);
  await page.locator(".wr-space-item").filter({ hasText: "项目" }).click();
  await expect(page.locator(".wr-space-hero")).toContainText("共 4 篇");
  await expect(page.locator(".wr-folder-tile").filter({ hasText: "其他" })).toContainText("1 个下级空间 · 1 篇");
  await page.getByRole("searchbox", { name: "筛选空间" }).fill("自动记录");
  await page.locator(".wr-space-item").filter({ hasText: "自动记录" }).click();
  await page.locator('summary[aria-label="文档操作"]').first().click();
  await page.getByRole("button", { name: "移到回收站", exact: true }).click();
  await page.getByRole("button", { name: "确认移到回收站" }).click();
  await expect(counts("项目")).toHaveText(["3", "3"]);
  await expect(counts("其他")).toHaveText(["1", "0"]);
  await expect(counts("自动记录")).toHaveText(["0", "0"]);
  await page.getByRole("searchbox", { name: "筛选空间" }).fill("TrustMore");
  await expect(counts("其他")).toHaveCount(0);
  await expect(counts("项目")).toHaveText(["3", "3"]);
  await page.setViewportSize({ width: 375, height: 760 });
  await expect(counts("TrustMore").last()).toBeInViewport();
});
