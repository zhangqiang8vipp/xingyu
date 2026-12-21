import { expect, test } from "@playwright/test";

test.describe("XINGYU Landing & Single-Screen Multi-Endpoint Collaboration", () => {
  test("landing page uses unified 多端协作 naming with zero console errors", async ({ page }) => {
    const errors: string[] = [];
    page.on("pageerror", (err) => errors.push(err.message));

    await page.goto("/", { waitUntil: "networkidle" });
    await expect(page).toHaveTitle(/多端协作/);
    await expect(page.locator("body")).not.toContainText("多 Agent 作战工作室");
    await expect(page.locator("body")).not.toContainText("作战室");

    const featureBtn = page.getByRole("button", { name: /多端协作与文件防冲突/ });
    await expect(featureBtn).toBeVisible();
    await featureBtn.click();

    await page.getByRole("button", { name: /切换到英文|Switch to Chinese/ }).click();
    await expect(page.getByRole("link", { name: /Open Studio/ }).first()).toBeVisible();
    await page.getByRole("button", { name: /Switch to Chinese|切换到英文/ }).click();
    await expect(page.getByRole("link", { name: /进入工作台/ }).first()).toBeVisible();

    expect(errors).toEqual([]);
  });

  test("single-screen 4-endpoint studio enforces zero page scroll, multi-layer folding, DVR step scrubber, keyboard choice bar, and 3-tab inspector", async ({ page }) => {
    const errors: string[] = [];
    page.on("pageerror", (err) => errors.push(err.message));

    await page.setViewportSize({ width: 1440, height: 920 });
    await page.goto("/studio?demo=1&view=rooms", { waitUntil: "networkidle" });

    // 1. Strict Single-Screen Fit (zero outer window scroll, zero native <select>, zero banned terms)
    await expect(page.locator(".st-crumb")).toHaveText("多端协作");
    await expect(page.locator("select")).toHaveCount(0);
    await expect(page.locator("dialog[open]")).toHaveCount(0);
    await expect(page.locator("body")).not.toContainText("多 Agent 作战工作室");
    await expect(page.locator("body")).not.toContainText("文件租约硬锁");
    await expect(page.locator("body")).not.toContainText("待拍板");
    await expect(page.locator("body")).not.toContainText("体验模式");
    await expect(page.locator("body")).not.toContainText("本机体验");

    const dims = await page.evaluate(() => ({
      scrollH: document.documentElement.scrollHeight,
      innerH: window.innerHeight,
      scrollW: document.documentElement.scrollWidth,
      innerW: window.innerWidth,
    }));
    expect(dims.scrollH).toBeLessThanOrEqual(dims.innerH + 1);
    expect(dims.scrollW).toBeLessThanOrEqual(dims.innerW);

    // 2. Four-Endpoint Accordion Folding & Mini-Rail Folding
    const fleetRail = page.getByRole("region", { name: "在线工作站" });
    await expect(fleetRail).toBeVisible();
    await expect(fleetRail).toContainText("win-dev-01");
    await expect(fleetRail).toContainText("macbook-pro");
    await expect(fleetRail).toContainText("linux-gpu-home");
    await expect(fleetRail).toContainText("cloud-devbox");

    // Idle 4th endpoint cloud-devbox starts folded by default; clicking unfolds it
    const cloudHeader = fleetRail.locator(".rm-host-header", { hasText: "cloud-devbox" });
    await expect(cloudHeader).toHaveAttribute("aria-expanded", "false");
    await cloudHeader.click();
    await expect(cloudHeader).toHaveAttribute("aria-expanded", "true");
    await cloudHeader.click();

    // Collapsible Top SVG Orchestration Graph
    await page.getByRole("button", { name: /展开编排图/ }).click();
    await expect(page.getByRole("region", { name: "多端智能体实时编排图" })).toBeVisible();
    await page.getByRole("button", { name: /收起编排图/ }).click();
    await expect(page.getByRole("region", { name: "多端智能体实时编排图" })).toHaveCount(0);

    // 3. Devin-style DVR Step Timeline Scrubber on @codex Desk
    await fleetRail.getByRole("button", { name: /@codex/i }).click();
    const scrubber = page.getByRole("navigation", { name: "步骤时光轴" });
    await expect(scrubber).toBeVisible();
    await scrubber.getByRole("button", { name: /1\. @grok/ }).click();
    await expect(page.locator(".rm-canvas")).toContainText("10 万并发写入压测");
    await scrubber.getByRole("button", { name: /2\. 待确认/ }).click();
    await expect(page.locator(".rm-canvas")).toContainText("多租户幂等键");

    // 4. Docked Claude Code / Zed Choice Bar -> numeric selection & in-place morph to Single-Box Prompt
    const choiceBar = page.getByRole("region", { name: "待确认提醒" });
    await expect(choiceBar).toBeVisible();
    await choiceBar.getByRole("radio", { name: /方案 B/ }).click();
    await choiceBar.getByRole("radio", { name: /方案 A/ }).click();
    await choiceBar.getByRole("button", { name: "确认并继续" }).click();
    await expect(choiceBar).toHaveCount(0);

    // Bottom bar immediately morphs into Grok/Codex single-box prompt bar
    const promptDock = page.getByRole("region", { name: "智能指令台" });
    await expect(promptDock).toBeVisible();
    await promptDock.locator("textarea").fill("继续执行幂等键迁移脚本并运行回归测试");
    await promptDock.getByRole("button", { name: "发送任务" }).click();
    await expect(page.locator(".rm-canvas")).toContainText("继续执行幂等键迁移脚本并运行回归测试");

    // 5. Three-Tab Right Inspector (Diff | File Locks | CLI & Docs) + Rail Folding
    const inspector = page.getByRole("complementary", { name: "协作护栏" });
    await page.getByRole("button", { name: "护栏", exact: true }).click();
    await expect(inspector).toBeVisible();
    await inspector.getByRole("tab", { name: /文件锁/ }).click();
    await inspector.getByRole("button", { name: "+ 锁定" }).click();
    await inspector.getByPlaceholder(/文件路径或 glob/).fill("site/features/islands/rooms/index.tsx");
    await inspector.getByRole("button", { name: "加锁 30 分钟" }).click();
    await expect(inspector).toContainText("site/features/islands/rooms/index.tsx");

    await inspector.getByRole("tab", { name: /终端与文档/ }).click();
    await expect(inspector).toContainText("活跃终端会话");

    await page.getByRole("button", { name: "隐藏护栏" }).click();
    await expect(inspector).toHaveCount(0);
    await page.getByRole("button", { name: "护栏" }).click();
    await expect(inspector).toBeVisible();

    // 6. Global views & timeline folding
    await fleetRail.getByRole("button", { name: /全员对话/ }).click();
    await expect(page.locator(".rm-thread")).toBeVisible();
    await page.getByRole("button", { name: "全折叠" }).click();
    await expect(page.locator(".rm-stamp").first()).toBeVisible();

    await fleetRail.getByRole("button", { name: /关键决策/ }).click();
    await expect(page.locator(".rm-feed")).toContainText("已排除方案：");

    expect(errors).toEqual([]);
  });
});
