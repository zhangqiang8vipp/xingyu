// Run after desktop/npm run ui. Use an isolated browser context, no real credentials.
import { build } from "vite";
import { chromium } from "playwright";
import assert from "node:assert/strict";
import { fileURLToPath } from "node:url";
const browser = await chromium.launch({
  executablePath: process.env.CHROMIUM_PATH || undefined,
});
try {
  for (const platform of ["desktop", "web"]) {
    const page = await browser.newPage({
      viewport: { width: 1320, height: 860 },
    });
    const errors = [];
    page.on("pageerror", (e) => {
      errors.push(e.message);
      console.error(e.message);
    });
    page.setDefaultTimeout(4500);
    let code;
    if (platform === "web") {
      const root = fileURLToPath(new URL("../", import.meta.url))
        .replaceAll("\\", "/")
        .replace(/\/$/, "");
      const result = await build({
        root,
        define: { "process.env.NODE_ENV": JSON.stringify("production") },
        configFile: false,
        logLevel: "error",
        plugins: [
          {
            name: "studio-test",
            resolveId(id) {
              if (id.replaceAll("\\", "/").endsWith("/test-entry"))
                return root + "/test-entry.tsx";
            },
            load(id) {
              if (id === root + "/test-entry.tsx")
                return 'import React from "react";import {createRoot} from "react-dom/client";import WebStudio from "./features/islands/studio-v9";createRoot(document.querySelector("#root")).render(<WebStudio english={false}/>)';
            },
          },
        ],
        build: {
          write: false,
          lib: { entry: "test-entry", formats: ["es"], fileName: "test" },
        },
      });
      code = result[0].output.find((x) => x.type === "chunk" && x.isEntry).code;
    }
    await page.route("http://localhost/**", (route) => {
      const url = new URL(route.request().url());
      if (platform === "web") {
        if (url.pathname === "/v9/index.html")
          return route.fulfill({
            contentType: "text/html",
            body: '<!doctype html><div id="root"></div><script type="module" src="/web.js"></script>',
          });
        if (url.pathname === "/web.js")
          return route.fulfill({ contentType: "text/javascript", body: code });
        return route.abort();
      }
      if (
        !/^\/(?:v9\/(?:index.html|assets\/[\w.-]+)|(?:vendor\/)?[\w.-]+\.(?:css|js))$/.test(
          url.pathname,
        )
      )
        return route.abort();
      return route.fulfill({
        path: fileURLToPath(
          new URL("../../desktop/dist" + url.pathname, import.meta.url),
        ),
      });
    });
    await page.addInitScript((platform) => {
      const members = [
        { member_id: "a", member_type: "human", display_name: "林" },
        { member_id: "b", member_type: "human", display_name: "周" },
        { member_id: "codex", member_type: "agent", display_name: "Codex" },
      ];
      const rooms = [
        { id: "room", title: "星屿", kind: "group", members },
        { id: "dm", title: "周", kind: "dm", members: members.slice(0, 2) },
      ];
      const msg = {
        id: "1",
        from_agent: "human",
        sender_id: "b",
        body: "测试消息",
        kind: "dispatch",
        status: "open",
        to_agent: "codex",
        at: new Date().toISOString(),
      };
      const messages = { room: [msg], dm: [] };
      window.posts = [];
      let version = 1,
        published = [];
      let content = "**第一段**";
      window.__TAURI__ = {
        event: { listen: async () => () => {} },
        core: {
          async invoke(cmd, { path, body, method } = {}) {
            if (cmd === "studio_sse_start") return;
            if (path === "/me")
              return { ActorID: "a", TenantID: "org", display_name: "林" };
            if (path === "/war-room/rooms")
              return { rooms: [{ room: "旧项目", participants: ["codex"] }] };
            if (path.startsWith("/war-room/activity")) return { messages: [] };
            if (path === "/conversations" && body.kind === "room") {
              const c = {
                id: "linked",
                kind: "room",
                room: body.room,
                title: body.title,
                members,
              };
              messages.linked = [];
              rooms.push(c);
              return c;
            }
            if (path === "/conversations/linked") return { data: rooms.at(-1) };
            if (path === "/conversations/room/messages/1/claim") {
              msg.status = "claimed";
              return { data: msg };
            }
            if (path === "/spaces")
              return { spaces: [{ id: "s", name: "项目资料" }] };
            if (path === "/spaces/s/documents")
              return { documents: [{ id: "d", title: "规范" }] };
            if (path === "/documents/d") {
              if (method === "PATCH") {
                if (body.base_version !== version) throw Error("stale");
                content = body.content_markdown;
                return { status: "updated", head_version: ++version };
              }
              return {
                id: "d",
                title: "规范",
                head_version: version,
                head_version_id: "v" + version,
                content_markdown: content,
              };
            }
            if (path === "/sites")
              return {
                sites: [
                  {
                    id: "site",
                    title: "测试站",
                    handle: "xy",
                    status: "active",
                  },
                ],
              };
            if (path === "/search")
              return {
                hits: [{ document_id: "d", title: "规范", snippet: "第一段" }],
                strategy_used: "bm25_only",
              };
            if (path === "/sites/site/publications")
              return { posts: published };
            if (path === "/publications/publish") {
              if (body.document_version_id !== "v2")
                throw Error("wrong revision");
              published = [
                {
                  ...body,
                  title: "规范",
                  logical_publication_id: "post",
                  snapshot_markdown: content,
                },
              ];
              return {};
            }
            if (path === "/publications/post/retract") {
              published = [];
              return {};
            }

            if (path.startsWith("/conversations?")) return { data: rooms };
            if (path === "/conversations/dm") return { data: rooms[1] };
            if (path.endsWith("/tasks")) return { data: [msg] };
            if (path === "/agents?scope=all")
              return { data: [{ handle: "codex", nodes: ["pc1"] }] };
            if (method === "PATCH") {
              const m = messages.room.find((m) => path.endsWith("/" + m.id));
              m.body = body.body;
              return { data: m };
            }
            if (path.includes("/messages")) {
              const id = path.split("/")[2];
              if (body) {
                window.posts.push({ id, ...body });
                messages[id].unshift({
                  ...msg,
                  ...body,
                  id: crypto.randomUUID(),
                  sender_id: "a",
                });
              }
              return { data: [...messages[id]] };
            }
            throw Error(path);
          },
        },
      };
      if (platform === "web") {
        const invoke = window.__TAURI__.core.invoke;
        delete window.__TAURI__;
        window.EventSource = class {
          addEventListener() {}
          close() {}
        };
        window.fetch = async (path, init) => {
          if (!path.startsWith("/api/engine/api/v1/")) throw Error(path);
          return Response.json(
            await invoke("studio_api", {
              path: path.slice("/api/engine/api/v1".length),
              method: init.method,
              body: init.body ? JSON.parse(init.body) : undefined,
            }),
          );
        };
      }
    }, platform);
    await page.goto("http://localhost/v9/index.html");
    const el = (s) => page.locator("[data-xingyu-v9]").locator(s).first();
    const main = el("main textarea");
    await main.fill("独立草稿");
    const desk = page.locator(".xy9-desk");
    const openDesk = async () => {
      await el('[aria-label="All tools"]').click();
      await el('[data-tool="desk"]').click();
      await desk.waitFor();
    };
    const back = page.locator('[aria-label="Back to V9"]');
    await openDesk();
    await desk.locator("input[type=search]").fill("规范");
    await desk.locator("form button").first().click();
    await desk.locator("[data-doc=d]").click();
    await desk.locator("[data-edit]").click();
    await desk.locator("textarea").fill("**第一段**\n\n修订");
    await back.click();
    await openDesk();
    await desk.getByText("规范 · v1", { exact: true }).click();
    if (!(await desk.locator("textarea").inputValue()).includes("修订"))
      throw Error("document draft lost");
    await desk.locator("[data-save]").click();
    await desk.locator("[data-history]").filter({ hasText: "2" }).waitFor();
    await desk.locator("[aria-label=Slug]").fill("test");
    await desk.locator("article form button").click();
    await desk.locator("[data-confirm=publish]").click();
    await desk.locator("[data-post=test]").click();
    await desk.locator("article fieldset button").click();
    await desk.locator("[data-confirm=retract]").click();
    await desk.locator("[data-post=test]").waitFor({ state: "detached" });
    await back.click();
    if ((await main.inputValue()) !== "独立草稿")
      throw Error("tool navigation lost draft");
    await el(".message").waitFor();
    if (process.env.V9_SCREEN)
      await page.screenshot({ path: process.env.V9_SCREEN });
    await el(".launch9").click();
    await page.locator(".star9").filter({ hasText: "周" }).click();
    await el(".mini9 textarea").fill("私聊");
    await el(".mini9 .send").click();
    await el(".mini9 .message").waitFor();
    await page.keyboard.press("Escape");
    await page.keyboard.press("Escape");
    assert.equal(await main.inputValue(), "独立草稿");
    await el('[aria-label="Mention"]').click();
    await page.locator(".dialog9 .line").filter({ hasText: "Codex" }).click();
    await el("select").selectOption("pc1");
    await el('input[type="checkbox"]').check();
    await el("main .send").click();
    await page.waitForFunction(() => window.posts.length === 2);
    const [a, b] = await page.evaluate(() => window.posts);
    assert.equal(a.id, "dm");
    assert.equal(b.id, "room");
    assert.equal(b.kind, "dispatch");
    assert.equal(b.target_node, "pc1");
    assert.ok(b.client_msg_id);
    await el('[aria-label="Message options"]').click();
    await page.getByRole("button", { name: "编辑", exact: true }).click();
    await el(".options9 textarea").fill("修改后的派发说明");
    await page.getByRole("button", { name: "保存", exact: true }).click();
    await page
      .locator(".md9")
      .filter({ hasText: "修改后的派发说明" })
      .waitFor();
    await page.getByRole("button", { name: "认领", exact: true }).click();
    await page
      .locator(".benchScroll")
      .getByText("已认领", { exact: true })
      .waitFor();
    await el('main [aria-label="Library"]').click();
    await page.getByRole("button", { name: "项目资料" }).click();
    await page.getByRole("button", { name: "规范" }).click();
    await el(".benchScroll strong").waitFor();
    await page.getByRole("button", { name: "引用到会话" }).click();
    await main.fill("引用");
    await el("main .send").click();
    await page.waitForFunction(() => window.posts.length === 3);
    assert.deepEqual(await page.evaluate(() => window.posts[2].references), [
      "规范 · d",
    ]);
    await page.locator(".side .line").filter({ hasText: "旧项目" }).click();
    await main.fill("首次消息");
    await el("main .send").click();
    await page.waitForFunction(() => window.posts.length === 4);
    assert.equal(await page.evaluate(() => window.posts[3].id), "linked");
    await page
      .locator("main .message")
      .filter({ hasText: "首次消息" })
      .waitFor();
    await page.keyboard.press("Control+k");
    await el(".dialog9").waitFor();
    await page.keyboard.press("Escape");
    for (const width of [960, 390]) {
      await page.setViewportSize({ width, height: 730 });
      if (await el('[aria-label="Close inspector"]').isVisible())
        await el('[aria-label="Close inspector"]').click();
      assert.ok(await main.isVisible());
      await el(".launch9").click();
      await el(".star9").waitFor();
      await page.keyboard.press("Escape");
    }
    assert.deepEqual(errors, []);
    console.log(platform, "V9 smoke passed");
    await page.close();
  }
} finally {
  await browser.close();
}
