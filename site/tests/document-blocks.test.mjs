import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import test from "node:test";
import { parseXingyuBlock, summarizeQuiz } from "../features/document-blocks/schema.ts";
import { XINGYU_DOCUMENT_BLOCK_CATALOG, getXingyuBlockShortList, xingyuBlockMcpInstructions } from "../features/document-blocks/catalog.ts";
import { parseXingyuDocument } from "../features/document-blocks/xingyu-document.ts";
import {
  XINGYU_DOCUMENT_COMPONENT_CATALOG,
  XINGYU_DOCUMENT_CAPABILITY_URI,
  getXingyuDocumentShortList,
  xingyuDocumentCapabilityManifest,
  xingyuDocumentMcpInstructions,
} from "../features/document-blocks/catalog.ts";

const source = (path) => readFile(new URL(`../${path}`, import.meta.url), "utf8");

test("chart SVG titles survive React server rendering as escaped text", async () => {
  const [{ default: ts }, { default: React }, { renderToStaticMarkup }] = await Promise.all([
    import("typescript"), import("react"), import("react-dom/server"),
  ]);
  const compiled = ts.transpileModule(await source("features/document-blocks/MiniChartView.tsx"), {
    compilerOptions: { jsx: ts.JsxEmit.React, module: ts.ModuleKind.ESNext, target: ts.ScriptTarget.ES2022 },
  }).outputText;
  const moduleText = `import React from ${JSON.stringify(import.meta.resolve("react"))};\n${compiled}`;
  const { default: MiniChartView } = await import(`data:text/javascript;base64,${Buffer.from(moduleText).toString("base64")}`);
  for (const [kind, label] of [["bar", "柱状图"], ["line", "折线图"], ["pie", "饼图"]]) {
    const html = renderToStaticMarkup(React.createElement(MiniChartView, { block: {
      version: 1, type: "chart", kind, title: "学习 <记录>", items: [{ label: "一", value: 1 }, { label: "二", value: 2 }],
    } }));
    assert.ok(html.includes(`<title>学习 &lt;记录&gt; · ${label}</title>`));
    assert.ok(!html.includes("<title></title>"));
  }
});

test("XINGYU writing showcase has valid copyable examples for every registered block", async () => {
  const guide = await source("../docs/guides/xingyu-writing-showcase.md");
  const examples = [...guide.matchAll(/```xingyu-block\r?\n([\s\S]*?)```/g)];
  assert.equal(examples.length, 18, "nine rendered examples and nine copyable examples");
  const types = new Set();
  for (const [, json] of examples) {
    const block = parseXingyuBlock(json);
    assert.ok(block, "published example must satisfy the real block schema");
    types.add(block.type);
  }
  assert.deepEqual([...types].sort(), XINGYU_DOCUMENT_BLOCK_CATALOG.map(block => block.type).sort());
  assert.match(guide, /演示数据/);
});

const quiz = {
  version: 1,
  type: "quiz_result",
  title: "Java 泛型练习",
  items: [
    { title: "泛型作用", status: "partial", explanation: "需要说明类型检查。" },
    { title: "编译期检查", status: "correct" },
    { title: "原始 List", status: "incorrect" },
    { title: "泛型 T", status: "correct" },
    { title: "泛型与继承", status: "partial" },
  ],
};

test("XINGYU quiz block parses and derives results without trusting counts", () => {
  const parsed = parseXingyuBlock(JSON.stringify(quiz));
  assert.deepEqual(parsed, quiz);
  assert.deepEqual(summarizeQuiz(parsed.items), { correct: 2, partial: 2, incorrect: 1 });
  assert.equal(parseXingyuBlock(JSON.stringify({ ...quiz, correct: 100 })), null);
});

test("metric blocks preserve authored values and notes", () => {
  const metrics = { version: 1, type: "metric_grid", title: "学习记录", items: [
    { label: "学习时长", value: "12.5 小时", note: "个人记录" },
    { label: "复习章节", value: "8 章" },
  ] };
  assert.deepEqual(parseXingyuBlock(JSON.stringify(metrics)), metrics);
});

test("unknown, malformed, oversized and extra-key blocks are rejected", () => {
  const invalid = [
    "",
    "not json",
    JSON.stringify({ version: 2, type: "quiz_result", items: quiz.items }),
    JSON.stringify({ version: 1, type: "fake", items: quiz.items }),
    JSON.stringify({ version: 1, type: "metric_grid", items: [] }),
    JSON.stringify({ version: 1, type: "quiz_result", items: [] }),
    JSON.stringify({ ...quiz, items: [...quiz.items, ...Array.from({ length: 60 }, () => quiz.items[0])] }),
    JSON.stringify({ version: 1, type: "metric_grid", items: Array.from({ length: 13 }, () => ({ label: "a", value: "1" })) }),
    JSON.stringify({ version: 1, type: "quiz_result", items: [{ title: "a", status: "passed" }] }),
    JSON.stringify({ version: 1, type: "metric_grid", items: [{ label: "x", value: 100 }] }),
    JSON.stringify({ version: 1, type: "metric_grid", items: [{ label: "x", value: "1", onClick: "alert(1)" }] }),
    JSON.stringify({ ...quiz, title: "\u0000" }),
    " ".repeat(17_000),
  ];
  for (const item of invalid) assert.equal(parseXingyuBlock(item), null, item.slice(0, 80));
});

test("HTML-looking text is never treated as markup or evaluated", async () => {
  const value = "<img src=x onerror=alert(1)>";
  const parsed = parseXingyuBlock(JSON.stringify({
    version: 1, type: "metric_grid", items: [{ label: value, value: "1" }],
  }));
  assert.equal(parsed.items[0].label, value);
  const view = await source("features/document-blocks/XingyuBlockView.tsx");
  assert.doesNotMatch(view, /dangerouslySetInnerHTML|eval\(|new Function\(/);
  assert.match(view, /\{item\.label\}/);
  assert.match(view, /<details className="xy-quiz-explanation">/);
});

test("Markdown Plus routes only valid fences into the new renderer", async () => {
  const [markdown, mcp, pkg] = await Promise.all([
    source("features/markdown/MarkdownRenderer.tsx"),
    source("worker/blog-mcp.ts"),
    source("package.json"),
  ]);
  assert.match(markdown, /rehypeSanitize/);
  assert.match(markdown, /plainText: \["mermaid", "xingyu-block", "xingyu-document"/);
  assert.match(markdown, /parseXingyuBlock\(source\)/);
  assert.match(markdown, /if \(block\) return .*<XingyuBlockView block=\{block\} \/>/);
  assert.match(markdown, /Malformed\/unknown blocks remain visible/);
  assert.match(markdown, /parseXingyuDocument\(source\)/);
  assert.match(markdown, /if \(document\.ok\) return .*<XingyuDocumentView source=\{source\} \/>/);
  assert.match(markdown, /Malformed\/unknown documents remain visible/);
  assert.match(markdown, /previewAuthorizedUrl/);
  assert.match(mcp, /xingyu-block 或 xingyu-document JSON/);
  assert.match(mcp, /xingyuDocumentMcpInstructions/);
  assert.match(mcp, /version: "2\.1\.0"/);
  const toolDescriptions = await source("worker/mcp/draft-tools.ts");
  assert.match(toolDescriptions, /可选的 xingyu-block/);
  assert.match(toolDescriptions, /以 xingyu-block 为语言标记/);
  assert.match(toolDescriptions, /以 xingyu-document 为语言标记/);
  const guide = await source("../docs/guides/ai-document-blocks-mcp.md");
  assert.equal((guide.match(/```xingyu-block/g) || []).length, 4);
  assert.match(pkg, /tests\/document-blocks\.test\.mjs/);
});


test("AI blocks inherit the existing XINGYU design without restyling the website", async () => {
  const [css, globals, layout, component] = await Promise.all([
    source("features/document-blocks/blocks.css"),
    source("app/globals.css"),
    source("app/layout.tsx"),
    source("features/document-blocks/XingyuBlockView.tsx"),
  ]);
  for (const token of ["--ink", "--muted", "--blue", "--soft", "--line"]) {
    assert.ok(css.includes("var(" + token), "native site token missing: " + token);
    assert.ok(globals.includes(token + ":"), "token not defined by current site: " + token);
  }
  assert.match(css, /\.markdown-body \.xy-block/);
  assert.match(css, /html\[data-theme="dark"\] \.markdown-body \.xy-block/);
  assert.doesNotMatch(css, /(?:^|\n)\s*(?::root|body|html|main|button|h1|p)\s*\{/);
  assert.doesNotMatch(layout, /document-blocks|quiet-island|apps-sdk-ui/);
  assert.match(component, /import "\.\/blocks\.css"/);
  assert.doesNotMatch(css, /#fbfaf7|#26302f|#4a7870/);
});


test("status list block uses explicit progress states without inferred status", () => {
  const input = {
    version: 1, type: "status_list", title: "开发计划",
    items: [
      { title: "解析器实现", status: "done", detail: "现有结构化 Markdown 可以识别" },
      { title: "视觉验收", status: "active" },
      { title: "全量上线", status: "pending" },
      { title: "外部依赖", status: "blocked" },
    ],
  };
  assert.deepEqual(parseXingyuBlock(JSON.stringify(input)), input);
  assert.equal(parseXingyuBlock(JSON.stringify({
    ...input, items: [{ title: "流程", status: "success" }],
  })), null);
  assert.equal(parseXingyuBlock(JSON.stringify({
    ...input, items: [{ title: "流程", status: "done", onclick: "alert(1)" }],
  })), null);
  assert.equal(parseXingyuBlock(JSON.stringify({
    ...input, items: Array.from({ length: 41 }, () => ({ title: "进度", status: "done" })),
  })), null);
});

test("timeline block preserves explicit labels but rejects unknown properties", () => {
  const input = {
    version: 1, type: "timeline", title: "项目记录",
    items: [
      { label: "2026-10-08", title: "明确界面方向", detail: "保留原有星屿视觉。" },
      { label: "2026-10-09", title: "添加 AI 内容组件" },
    ],
  };
  assert.deepEqual(parseXingyuBlock(JSON.stringify(input)), input);
  assert.equal(parseXingyuBlock(JSON.stringify({
    ...input, items: [{ label: "明天", title: "新节点", script: "alert(1)" }],
  })), null);
  assert.equal(parseXingyuBlock(JSON.stringify({
    ...input, items: [{ label: "明天", title: "新节点", detail: "x".repeat(321) }],
  })), null);
  assert.equal(parseXingyuBlock(JSON.stringify({
    ...input, items: Array.from({ length: 31 }, () => ({ label: "日期", title: "节点" })),
  })), null);
});

test("status and timeline reuse scoped existing-theme styles and stay pure text", async () => {
  const [view, css] = await Promise.all([
    source("features/document-blocks/XingyuBlockView.tsx"),
    source("features/document-blocks/blocks.css"),
  ]);
  assert.match(view, /block\.type === "status_list"/);
  assert.match(view, /block\.type === "timeline"/);
  assert.match(view, /xy-status-pill-/);
  assert.match(view, /xy-timeline-items/);
  assert.doesNotMatch(view, /dangerouslySetInnerHTML|eval\(|new Function\(/);
  assert.match(css, /\.markdown-body \.xy-block ul\.xy-status-items/);
  assert.match(css, /\.markdown-body \.xy-block ol\.xy-timeline-items/);
  assert.match(css, /html\[data-theme="dark"\] \.markdown-body \.xy-status-pill-done/);
});


test("comparison block validates two-to-three column values and exact row widths", () => {
  const input = {
    version: 1, type: "comparison", title: "ArrayList vs LinkedList",
    columns: [{ name: "ArrayList" }, { name: "LinkedList", note: "双向链表" }],
    rows: [
      { label: "随机访问", values: ["通常较快", "通常较慢"] },
      { label: "中间删除", values: ["可能搬移元素", "已定位节点后修改链接"] },
    ],
    takeaway: "根据实际访问模式选择。",
  };
  assert.deepEqual(parseXingyuBlock(JSON.stringify(input)), input);
  assert.equal(parseXingyuBlock(JSON.stringify({
    ...input, rows: [{ label: "不匹配", values: ["仅一项"] }],
  })), null);
  assert.equal(parseXingyuBlock(JSON.stringify({
    ...input, columns: Array.from({ length: 4 }, (_, i) => ({ name: `选项 ${i}` })),
  })), null);
  assert.equal(parseXingyuBlock(JSON.stringify({
    ...input, rows: [{ label: "测试", values: ["安全", "<script>alert(1)</script>"], html: true }],
  })), null);
});

test("flashcards reject missing answers, unknown keys and excessive card counts", () => {
  const input = { version: 1, type: "flashcards", title: "Java 复习",
    items: [
      { question: "什么是类型擦除？", answer: "编译时替换大部分泛型类型参数。" },
      { question: "泛型何时检查？", answer: "主要在编译期。", hint: "关注编译器。" },
    ],
  };
  assert.deepEqual(parseXingyuBlock(JSON.stringify(input)), input);
  for (const invalid of [
    { ...input, items: [{ question: "问题", answer: "" }] },
    { ...input, items: [{ question: "问题", answer: "答案", script: "alert(1)" }] },
    { ...input, items: Array.from({ length: 31 }, () => input.items[0]) },
    { ...input, items: [{ question: "问题", answer: "A".repeat(751) }] },
  ]) assert.equal(parseXingyuBlock(JSON.stringify(invalid)), null);
});

test("chart only accepts finite, bounded and labeled non-negative source data", () => {
  const entries = [{ label: "周一", value: 1.5 }, { label: "周二", value: 2.5 }];
  for (const kind of ["bar", "line", "pie"]) {
    const input = { version: 1, type: "chart", kind, title: "学习趋势", unit: "小时", items: entries };
    assert.deepEqual(parseXingyuBlock(JSON.stringify(input)), input);
  }
  const base = { version: 1, type: "chart", kind: "bar", items: entries };
  for (const invalid of [
    { ...base, items: [{ label: "x", value: -1 }, entries[1]] },
    { ...base, items: [{ label: "x", value: 1_000_000_001 }, entries[1]] },
    { ...base, items: [{ label: "x", value: "3" }, entries[1]] },
    { ...base, items: [{ label: "重复", value: 2 }, { label: "重复", value: 3 }] },
    { ...base, kind: "donut" },
    { ...base, items: Array.from({ length: 13 }, (_, i) => ({ label: String(i), value: i })) },
    { ...base, items: [{ label: "x", value: NaN }, entries[1]] },
    { ...base, items: [{ label: "x", value: Infinity }, entries[1]] },
    { ...base, kind: "pie", items: [{ label: "A", value: 0 }, { label: "B", value: 0 }] },
    { ...base, kind: "pie", items: Array.from({ length: 9 }, (_, i) => ({ label: String(i), value: i + 1 })) },
  ]) assert.equal(parseXingyuBlock(JSON.stringify(invalid)), null);
});

test("steps preserve plain code as data without executable instructions", () => {
  const input = { version: 1, type: "steps", title: "操作指引", items: [
    { title: "准备环境", description: "先核实 Node 版本。", command: "node --version" },
    { title: "运行检查", description: "检查完成后再处理结果。" },
  ] };
  assert.deepEqual(parseXingyuBlock(JSON.stringify(input)), input);
  assert.equal(parseXingyuBlock(JSON.stringify({
    ...input, items: [{ title: "x", description: "", command: "npm ci" }],
  })), null);
  assert.equal(parseXingyuBlock(JSON.stringify({
    ...input, items: [{ title: "x", description: "说明", command: "x".repeat(601) }],
  })), null);
  assert.equal(parseXingyuBlock(JSON.stringify({
    ...input, items: [{ title: "x", description: "说明", onClick: "alert(1)" }],
  })), null);
});

test("sources are HTTPS-only with no user info or extra executable fields", () => {
  const input = { version: 1, type: "sources", title: "参考资料", items: [
    { label: "Java 文档", url: "https://docs.oracle.com/en/java/", note: "官方参考" },
  ] };
  assert.deepEqual(parseXingyuBlock(JSON.stringify(input)), input);
  for (const url of [
    "http://example.com", "javascript:alert(1)", "data:text/html,hi",
    "/api/attachments/att_0123", "https://user:pass@example.com/",
    "https://example.com/\nmore", "https://example.com/\\bad",
    "https://", "https://example.com/ trailing",
  ]) assert.equal(parseXingyuBlock(JSON.stringify({
    ...input, items: [{ label: "bad", url }],
  })), null, url);
  assert.equal(parseXingyuBlock(JSON.stringify({
    ...input, items: [{ label: "bad", url: "https://example.com", onclick: "alert(1)" }],
  })), null);
});

test("plus renderer remains XINGYU-scoped, interactive flashcards are isolated", async () => {
  const [view, cards, chart, css, renderer, guide] = await Promise.all([
    source("features/document-blocks/XingyuBlockView.tsx"),
    source("features/document-blocks/FlashcardsView.tsx"),
    source("features/document-blocks/MiniChartView.tsx"),
    source("features/document-blocks/blocks.css"),
    source("features/markdown/MarkdownRenderer.tsx"),
    source("../docs/guides/ai-document-blocks-plus.md"),
  ]);
  for (const t of ["comparison", "flashcards", "chart", "steps", "sources"])
    assert.match(view, new RegExp('block\\.type === "' + t + '"'));
  assert.match(cards, /^"use client";/);
  assert.match(cards, /aria-expanded=\{revealed\}/);
  assert.match(cards, /onClick=\{\(\) => navigate\(index \+ 1\)\}/);
  assert.match(chart, /role="img"/);
  assert.match(chart, /<details className="xy-chart-raw">/);
  assert.match(view, /rel="noopener noreferrer"/);
  assert.match(view, /referrerPolicy="no-referrer"/);
  assert.match(renderer, /rehypeSanitize/);
  assert.match(css, /\.markdown-body \.xy-flash-stage/);
  assert.match(css, /\.markdown-body \.xy-comparison-table/);
  assert.match(css, /\.markdown-body \.xy-chart-svg/);
  assert.doesNotMatch(css, /(?:^|\n)\s*(?::root|body|html|main)\s*\{/);
  for (const code of [view, cards, chart]) assert.doesNotMatch(code, /dangerouslySetInnerHTML|eval\(|new Function\(/);
  const examples = [...guide.matchAll(/```xingyu-block\s*\n([\s\S]*?)\n```/g)];
  assert.equal(examples.length, 5);
  for (const example of examples) {
    const data = JSON.parse(example[1]);
    assert.deepEqual(parseXingyuBlock(example[1]), data, "documented example must validate");
  }
});

test("typed capability catalog drives MCP discovery without business-code type lists", async () => {
  const types = XINGYU_DOCUMENT_BLOCK_CATALOG.map((entry) => entry.type);
  assert.deepEqual(types, [
    "quiz_result", "metric_grid", "status_list", "timeline",
    "comparison", "flashcards", "chart", "steps", "sources",
  ]);
  assert.equal(new Set(types).size, types.length);
  for (const type of types) {
    assert.match(xingyuBlockMcpInstructions(), new RegExp(type));
    assert.match(getXingyuBlockShortList(), new RegExp(type));
  }
  const [workerSource, toolSource] = await Promise.all([
    source("worker/blog-mcp.ts"), source("worker/mcp/draft-tools.ts"),
  ]);
  assert.match(workerSource, /xingyuBlockMcpInstructions\(\)/);
  assert.match(toolSource, /getXingyuBlockShortList\(\)/);
  assert.match(workerSource, /创建私有知识必须显式传入 space/);
});

test("every Markdown-writing MCP tool advertises both fence formats", async () => {
  const files = [
    "worker/mcp/draft-tools.ts",
    "worker/mcp/personal-knowledge-tools.ts",
    "worker/mcp/workspace-write-tools.ts",
    "worker/mcp/space-collaboration-tools.ts",
  ];
  const sources = await Promise.all(files.map((file) => source(file)));
  for (const [index, file] of files.entries()) {
    assert.match(sources[index], /getXingyuDocumentShortList/,
      file + " must advertise the merged xingyu-document components");
    assert.match(sources[index], /getXingyuBlockShortList/,
      file + " must keep advertising the legacy xingyu-block components");
  }
  // The 26 types and their labels are what agents actually see in tool lists.
  const shortList = getXingyuDocumentShortList();
  for (const { type, label } of XINGYU_DOCUMENT_COMPONENT_CATALOG) {
    assert.ok(shortList.includes(type) && shortList.includes(label), "short list missing " + type);
  }
  // The capability resource is registered once, on the shared server.
  const worker = await source("worker/blog-mcp.ts");
  assert.match(worker, /registerDocumentComponentManifest\(server\)/);
  assert.match(worker, /XINGYU_DOCUMENT_CAPABILITY_URI/);
  assert.match(worker, /mimeType: "application\/json"/);
  assert.match(worker, /xingyuDocumentCapabilityManifest\(\)/);
});

test("the capability resource is the library's own manifest, not a hand-written copy", async () => {
  const manifest = JSON.parse(xingyuDocumentCapabilityManifest());
  assert.equal(manifest.protocol, "xingyu-document");
  assert.equal(manifest.version, 1);
  assert.equal(manifest.contentModel, "render-only");
  assert.equal(manifest.constraints.maxBlocks, 128);
  assert.equal(manifest.constraints.maxDepth, 8);
  assert.equal(manifest.constraints.maxSourceCharacters, 120_000);
  assert.deepEqual(
    manifest.components.map((entry) => entry.type),
    XINGYU_DOCUMENT_COMPONENT_CATALOG.map((entry) => entry.type),
  );
  for (const component of manifest.components) {
    assert.equal(component.propsSchema.type, "object");
    assert.equal(component.propsSchema.additionalProperties, false);
    assert.ok(Array.isArray(component.propsSchema.required));
  }
  assert.match(XINGYU_DOCUMENT_CAPABILITY_URI, /^xingyu:\/\/document-components\/v\d+$/);
  assert.ok(xingyuDocumentMcpInstructions().includes(XINGYU_DOCUMENT_CAPABILITY_URI),
    "instructions must point agents at the resource");
});

test("merged component library exposes all 26 validated xingyu-document components", () => {
  const types = XINGYU_DOCUMENT_COMPONENT_CATALOG.map((entry) => entry.type);
  assert.equal(types.length, 26);
  assert.equal(new Set(types).size, 26);
  for (const expected of ["callout", "metric", "stack", "grid", "hero", "link_cards", "heatmap", "kanban_board", "tip", "metric_transition"]) {
    assert.ok(types.includes(expected), "missing merged component: " + expected);
  }
  // The legacy xingyu-block vocabulary and the library catalog stay separate.
  assert.deepEqual(XINGYU_DOCUMENT_BLOCK_CATALOG.map((entry) => entry.type), [
    "quiz_result", "metric_grid", "status_list", "timeline",
    "comparison", "flashcards", "chart", "steps", "sources",
  ]);
  for (const entry of XINGYU_DOCUMENT_COMPONENT_CATALOG) {
    assert.match(xingyuDocumentMcpInstructions(), new RegExp(entry.type));
    assert.match(getXingyuDocumentShortList(), new RegExp(entry.type));
    assert.match(entry.guide, /\*|:|\[/, "component guide must describe its props: " + entry.type);
  }
  const composable = XINGYU_DOCUMENT_COMPONENT_CATALOG.filter((entry) => entry.children === "required").map((entry) => entry.type);
  assert.deepEqual(composable.sort(), ["grid", "panel", "stack"]);
});

test("xingyu-document fences validate strictly and fall back to source on any failure", () => {
  const document = { version: 1, blocks: [
    { type: "hero", version: 1, props: { title: "概览", summary: "作者提供的说明。" } },
    { type: "grid", version: 1, props: { columns: 2 }, children: [
      { type: "metric", version: 1, props: { label: "示例", value: "42" } },
      { type: "callout", version: 1, props: { title: "说明", body: "只有来源数据。", tone: "info" } },
    ] },
  ] };
  assert.equal(parseXingyuDocument(JSON.stringify(document)).ok, true);
  // A single library block is accepted and wrapped as a one-block document.
  assert.equal(parseXingyuDocument(JSON.stringify({ type: "badge", version: 1, props: { label: "新", tone: "info" } })).ok, true);

  for (const invalid of [
    "",
    "not json",
    JSON.stringify({ version: 2, blocks: document.blocks }),
    JSON.stringify({ version: 1, blocks: [] }),
    JSON.stringify({ version: 1, blocks: [{ type: "unknown_component", version: 1, props: {} }] }),
    JSON.stringify({ version: 1, blocks: [{ type: "hero", version: 1, props: { title: "缺少 summary" } }] }),
    JSON.stringify({ version: 1, blocks: [{ type: "hero", version: 1, props: { title: "a", summary: "b", onClick: "alert(1)" } }] }),
    JSON.stringify({ version: 1, blocks: [{ type: "metric", version: 1, props: { label: "a", value: "1" }, children: [] }] }),
    JSON.stringify({ version: 1, blocks: [{ type: "stack", version: 1, props: {} }] }),
    JSON.stringify({ version: 1, blocks: [{ type: "link_cards", version: 1, props: { items: [{ label: "x", url: "http://example.com" }] } }] }),
    " ".repeat(130_000),
  ]) assert.equal(parseXingyuDocument(invalid).ok, false, String(invalid).slice(0, 90));
});

test("the merged library stays a separable, host-agnostic subproject", async () => {
  const [readme, pkg, adapter, styles] = await Promise.all([
    source("packages/xingyu-components/README.md"),
    source("packages/xingyu-components/package.json"),
    source("features/document-blocks/xingyu-document.ts"),
    source("features/document-blocks/XingyuDocumentStyles.tsx"),
  ]);
  const manifest = JSON.parse(pkg);
  assert.equal(manifest.name, "@xingyu/components");
  assert.equal(manifest.private, true);
  assert.deepEqual(Object.keys(manifest.exports), ["./core", "./react", "./styles.css"]);
  assert.match(readme, /XINGYU Components/);
  // The host adapter is the only coupling point and imports nothing from app code.
  assert.match(adapter, /packages\/xingyu-components\/src\/core\/index\.ts/);
  assert.doesNotMatch(adapter, /@\/|from "\.\.\/\.\.\/app|from "\.\.\/\.\.\/db/);
  assert.match(styles, /packages\/xingyu-components\/src\/styles\.css/);
  assert.match(styles, /^"use client";/);
});

test("the advertised MCP server version matches every doc that quotes it", async () => {
  const worker = await source("worker/blog-mcp.ts");
  const version = /version: "(\d+\.\d+\.\d+)"/.exec(worker)?.[1];
  assert.ok(version, "the MCP server must declare a semver version");
  const docs = await Promise.all([
    source("../docs/guides/ai-document-blocks-mcp.md"),
    source("../docs/TEAM_STATE.md"),
    source("AI_HANDOFF.md"),
  ]);
  assert.ok(docs[0].includes("v" + version), "the MCP guide must quote the current server version");
  assert.ok(docs[1].includes("v" + version), "TEAM_STATE must quote the current server version");
  assert.ok(docs[2].includes("v" + version), "AI_HANDOFF must quote the current server version");
  for (const doc of docs) assert.ok(!doc.includes("v2.0.0"), "stale v2.0.0 reference left behind");
});
