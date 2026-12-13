import type { Completion, CompletionContext, CompletionResult } from "@codemirror/autocomplete";
import type { EditorView } from "@codemirror/view";

type SlashCommand = {
  label: string;
  detail: string;
  keywords: string;
  snippet: string;
  cursorOffset?: number;
  block?: boolean;
};

const SLASH_COMMANDS: SlashCommand[] = [
  { label: "/h1", detail: "一级标题", keywords: "h1 title heading 标题 一级", snippet: "# " },
  { label: "/h2", detail: "二级标题", keywords: "h2 heading 标题 二级", snippet: "## " },
  { label: "/h3", detail: "三级标题", keywords: "h3 heading 标题 三级", snippet: "### " },
  { label: "/quote", detail: "引用块", keywords: "quote blockquote 引用", snippet: "> " },
  { label: "/list", detail: "无序列表", keywords: "list ul bullet 列表 无序", snippet: "- " },
  { label: "/ol", detail: "有序列表", keywords: "ol ordered number 有序 列表", snippet: "1. " },
  { label: "/todo", detail: "任务列表", keywords: "todo task check 待办 任务", snippet: "- [ ] " },
  {
    label: "/table",
    detail: "Markdown 表格",
    keywords: "table grid 表格",
    snippet: "| 项目 | 说明 |\n| --- | --- |\n| 示例 | 内容 |\n",
  },
  {
    label: "/code",
    detail: "代码块",
    keywords: "code fence 代码",
    snippet: "```ts\n\n```",
    cursorOffset: 6,
  },
  {
    label: "/tip",
    detail: "星屿提示框 (:::tip)",
    keywords: "tip callout note 提示 标注",
    snippet: ":::tip\n在这里写重点说明。\n:::\n",
    cursorOffset: 7,
    block: true,
  },
  {
    label: "/warning",
    detail: "星屿注意框 (:::warning)",
    keywords: "warning alert 注意 警告",
    snippet: ":::warning\n在这里写风险或注意事项。\n:::\n",
    cursorOffset: 11,
    block: true,
  },
  {
    label: "/details",
    detail: "星屿折叠块 (:::details)",
    keywords: "details collapse 折叠 展开",
    snippet: ":::details[展开补充]\n在这里写折叠内容。\n:::\n",
    cursorOffset: 21,
    block: true,
  },
  {
    label: "/mermaid",
    detail: "Mermaid 图表",
    keywords: "mermaid diagram chart 流程图 图表",
    snippet: "```mermaid\nflowchart LR\n  A[开始] --> B[完成]\n```\n",
    block: true,
  },
  {
    label: "/block",
    detail: "星屿交互块 (xingyu-block)",
    keywords: "block xingyu card 交互块 卡片",
    snippet:
      '```xingyu-block\n{\n  "version": 1,\n  "type": "callout",\n  "tone": "info",\n  "title": "要点总结",\n  "body": "在这里填写结构化说明。"\n}\n```\n',
    block: true,
  },
  {
    label: "/link",
    detail: "超链接",
    keywords: "link url 链接",
    snippet: "[链接文字](https://)",
    cursorOffset: 1,
  },
  {
    label: "/image",
    detail: "图片",
    keywords: "image img photo 图片",
    snippet: "![图片说明](图片地址)",
    cursorOffset: 2,
  },
  { label: "/hr", detail: "分割线", keywords: "hr divider line 分割线", snippet: "\n---\n" },
];

function applySlashCommand(command: SlashCommand) {
  return (view: EditorView, _completion: Completion, from: number, to: number) => {
    let replaceFrom = from;
    let insert = command.snippet;
    let offset = command.cursorOffset ?? insert.length;
    if (command.block) {
      const line = view.state.doc.lineAt(from);
      const beforeSlash = view.state.sliceDoc(line.from, from);
      // Strip accidental empty list marker (e.g. "3. /tip" or "- /tip") so block syntax stays valid
      if (/^\s*(?:[-*+]|\d+\.|>)\s+$/.test(beforeSlash)) {
        replaceFrom = line.from;
        if (line.number > 1) {
          insert = `\n${insert}`;
          offset += 1;
        }
      }
    }
    const anchor = replaceFrom + offset;
    view.dispatch({
      changes: { from: replaceFrom, to, insert },
      selection: { anchor },
    });
  };
}

export function markdownSlashCompletions(context: CompletionContext): CompletionResult | null {
  const match = context.matchBefore(/(?:^|\s)\/[a-zA-Z0-9\u4e00-\u9fa5_-]*$/);
  if (!match) return null;
  const slashIndex = match.text.lastIndexOf("/");
  const from = match.from + slashIndex;
  const query = match.text.slice(slashIndex + 1).trim().toLowerCase();

  const options: Completion[] = SLASH_COMMANDS.filter(
    (item) =>
      !query ||
      item.label.toLowerCase().includes(query) ||
      item.detail.toLowerCase().includes(query) ||
      item.keywords.toLowerCase().includes(query)
  ).map((item) => ({
    label: item.label,
    detail: item.detail,
    type: "keyword",
    apply: applySlashCommand(item),
  }));

  if (!options.length) return null;
  return {
    from,
    options,
    filter: false,
  };
}
