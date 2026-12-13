import { syntaxTree } from "@codemirror/language";
import { StateField, type EditorState, type Extension, type Range } from "@codemirror/state";
import {
  Decoration,
  type DecorationSet,
  EditorView,
  WidgetType,
} from "@codemirror/view";
import { RenderedBlockWidget } from "./RenderedBlockWidget";

class HorizontalRuleWidget extends WidgetType {
  toDOM() {
    const hr = document.createElement("hr");
    hr.className = "cm-xy-hr";
    return hr;
  }
}

class BulletWidget extends WidgetType {
  toDOM() {
    const span = document.createElement("span");
    span.className = "cm-xy-bullet";
    span.textContent = "•";
    span.setAttribute("aria-hidden", "true");
    return span;
  }
}

class CheckboxWidget extends WidgetType {
  constructor(
    readonly checked: boolean,
    readonly pos: number
  ) {
    super();
  }

  eq(other: CheckboxWidget) {
    return other.checked === this.checked && other.pos === this.pos;
  }

  toDOM(view: EditorView) {
    const input = document.createElement("input");
    input.type = "checkbox";
    input.checked = this.checked;
    input.className = "cm-xy-checkbox";
    input.setAttribute("aria-label", this.checked ? "已完成任务" : "未完成任务");
    input.addEventListener("mousedown", (event) => {
      event.preventDefault();
      const next = this.checked ? "[ ]" : "[x]";
      view.dispatch({
        changes: { from: this.pos, to: this.pos + 3, insert: next },
      });
    });
    return input;
  }

  ignoreEvent() {
    return true;
  }
}

class ImagePreviewWidget extends WidgetType {
  constructor(
    readonly url: string,
    readonly alt: string
  ) {
    super();
  }

  eq(other: ImagePreviewWidget) {
    return other.url === this.url && other.alt === this.alt;
  }

  toDOM() {
    const wrap = document.createElement("span");
    wrap.className = "cm-xy-image-widget";
    const img = document.createElement("img");
    img.src = this.url;
    img.alt = this.alt;
    img.loading = "lazy";
    img.decoding = "async";
    wrap.appendChild(img);
    if (this.alt) {
      const cap = document.createElement("span");
      cap.className = "cm-xy-image-caption";
      cap.textContent = this.alt;
      wrap.appendChild(cap);
    }
    return wrap;
  }

  ignoreEvent() {
    return false;
  }
}

class CodeFenceLabelWidget extends WidgetType {
  constructor(readonly label: string) {
    super();
  }

  eq(other: CodeFenceLabelWidget) {
    return other.label === this.label;
  }

  toDOM() {
    const badge = document.createElement("span");
    badge.className = "cm-xy-block-badge";
    badge.textContent = this.label;
    return badge;
  }
}

function getActiveLineNumbers(state: EditorState): Set<number> {
  const active = new Set<number>();
  for (const range of state.selection.ranges) {
    const startLine = state.doc.lineAt(range.from).number;
    const endLine = state.doc.lineAt(range.to).number;
    for (let line = startLine; line <= endLine; line += 1) {
      active.add(line);
    }
  }
  return active;
}

function rangeIntersectsActiveLine(
  state: EditorState,
  from: number,
  to: number,
  activeLines: Set<number>
): boolean {
  const startLine = state.doc.lineAt(from).number;
  const endLine = state.doc.lineAt(Math.max(from, to)).number;
  for (let line = startLine; line <= endLine; line += 1) {
    if (activeLines.has(line)) return true;
  }
  return false;
}

const hideMark = Decoration.replace({});
const dimMark = Decoration.mark({ class: "cm-xy-syntax-dim" });
const boldMark = Decoration.mark({ class: "cm-xy-strong" });
const italicMark = Decoration.mark({ class: "cm-xy-emphasis" });
const strikeMark = Decoration.mark({ class: "cm-xy-strike" });
const inlineCodeMark = Decoration.mark({ class: "cm-xy-inline-code" });
const linkMark = Decoration.mark({ class: "cm-xy-link" });
const quoteLine = Decoration.line({ class: "cm-xy-quote-line" });
const codeLineStart = Decoration.line({ class: "cm-xy-code-line cm-xy-code-start" });
const codeLineMid = Decoration.line({ class: "cm-xy-code-line" });
const codeLineEnd = Decoration.line({ class: "cm-xy-code-line cm-xy-code-end" });
const calloutLine = Decoration.line({ class: "cm-xy-callout-line" });
const calloutHeaderLine = Decoration.line({ class: "cm-xy-callout-line cm-xy-callout-header" });

function headingLineDecoration(level: number) {
  return Decoration.line({ class: `cm-xy-h cm-xy-h${Math.min(6, Math.max(1, level))}` });
}

function buildLivePreviewDecorations(state: EditorState): DecorationSet {
  const activeLines = getActiveLineNumbers(state);
  const decorations: Range<Decoration>[] = [];
  const decoratedHeadingLines = new Set<number>();

  const firstLine = 1;
  const lastLine = state.doc.lines;

  // Decorate display math ($$ ... $$), Xingyu :::tip/note/warning/quote/details blocks & task/bullet lists
  let directiveStartLine = -1;
  let directiveStartPos = -1;
  let directiveLabel = "提示框";
  let mathStartLine = -1;
  let mathStartPos = -1;
  for (let lineNo = firstLine; lineNo <= lastLine; lineNo += 1) {
    const line = state.doc.line(lineNo);
    const trimmed = line.text.trim();
    const isActiveLine = activeLines.has(lineNo);

    if (trimmed === "$$") {
      if (mathStartLine === -1) {
        mathStartLine = lineNo;
        mathStartPos = line.from;
      } else {
        const mathActive = rangeIntersectsActiveLine(state, mathStartPos, line.to, activeLines);
        if (!mathActive) {
          const rawMath = state.sliceDoc(mathStartPos, line.to);
          decorations.push(
            Decoration.replace({
              widget: new RenderedBlockWidget(rawMath, mathStartPos, "公式"),
              block: true,
            }).range(mathStartPos, line.to)
          );
        }
        mathStartLine = -1;
        mathStartPos = -1;
      }
      continue;
    }
    if (mathStartLine !== -1) continue;

    const directiveOpen = /^:::(tip|note|warning|quote|details)(?:(?:\[.*\])|[ \t]+.+)?\s*$/.exec(trimmed);
    if (directiveOpen && directiveStartLine === -1) {
      directiveStartLine = lineNo;
      directiveStartPos = line.from;
      directiveLabel = directiveOpen[1] === "details" ? "折叠块" : "提示框";
      continue;
    }
    if (directiveStartLine !== -1) {
      if (trimmed === ":::") {
        const dirActive = rangeIntersectsActiveLine(state, directiveStartPos, line.to, activeLines);
        if (!dirActive) {
          const rawDir = state.sliceDoc(directiveStartPos, line.to);
          decorations.push(
            Decoration.replace({
              widget: new RenderedBlockWidget(rawDir, directiveStartPos, directiveLabel),
              block: true,
            }).range(directiveStartPos, line.to)
          );
        } else {
          for (let dLine = directiveStartLine; dLine <= lineNo; dLine += 1) {
            const dl = state.doc.line(dLine);
            decorations.push((dLine === directiveStartLine ? calloutHeaderLine : calloutLine).range(dl.from));
          }
        }
        directiveStartLine = -1;
        directiveStartPos = -1;
      }
      continue;
    }

      // Interactive task list checkboxes: - [ ] or - [x]
      const taskMatch = /^(\s*[-*+]\s+)(\[[ xX]\])(\s+)/.exec(line.text);
      if (taskMatch) {
        const markerStart = line.from;
        const boxStart = line.from + taskMatch[1].length;
        const checked = taskMatch[2].toLowerCase() === "[x]";
        if (!isActiveLine) {
          decorations.push(hideMark.range(markerStart, boxStart));
        }
        decorations.push(
          Decoration.replace({
            widget: new CheckboxWidget(checked, boxStart),
          }).range(boxStart, boxStart + 3)
        );
        continue;
      }

      // Unordered list bullets: - item or * item
      const bulletMatch = /^(\s*)([-*+])(\s+)/.exec(line.text);
      if (bulletMatch && !isActiveLine) {
        const dashPos = line.from + bulletMatch[1].length;
        decorations.push(
          Decoration.replace({
            widget: new BulletWidget(),
          }).range(dashPos, dashPos + 1)
        );
      }
    }

    syntaxTree(state).iterate({
      enter(node) {
        const name = node.name;
        const isActive = rangeIntersectsActiveLine(state, node.from, node.to, activeLines);

        if (name.startsWith("ATXHeading")) {
          const level = Number(name.slice("ATXHeading".length)) || 1;
          const line = state.doc.lineAt(node.from);
          if (!decoratedHeadingLines.has(line.number)) {
            decoratedHeadingLines.add(line.number);
            decorations.push(headingLineDecoration(level).range(line.from));
          }
          const text = state.sliceDoc(node.from, node.to);
          const markerMatch = /^#{1,6}\s+/.exec(text);
          if (markerMatch) {
            decorations.push(
              (isActive ? dimMark : hideMark).range(node.from, node.from + markerMatch[0].length)
            );
          }
          return;
        }

        if (name === "Blockquote") {
          const startLine = state.doc.lineAt(node.from).number;
          const endLine = state.doc.lineAt(node.to).number;
          for (let lineNo = startLine; lineNo <= endLine; lineNo += 1) {
            const line = state.doc.line(lineNo);
            decorations.push(quoteLine.range(line.from));
            const quoteMatch = /^\s*>\s?/.exec(line.text);
            if (quoteMatch) {
              decorations.push(
                (activeLines.has(lineNo) ? dimMark : hideMark).range(
                  line.from,
                  line.from + quoteMatch[0].length
                )
              );
            }
          }
          return;
        }

        if (name === "Table" && !isActive) {
          const rawTable = state.sliceDoc(node.from, node.to);
          decorations.push(
            Decoration.replace({
              widget: new RenderedBlockWidget(rawTable, node.from, "表格"),
              block: true,
            }).range(node.from, node.to)
          );
          return;
        }

        if (name === "FencedCode") {
          const startLine = state.doc.lineAt(node.from).number;
          const endLine = state.doc.lineAt(node.to).number;
          const firstLineObj = state.doc.line(startLine);
          const lastLineObj = state.doc.line(endLine);
          const langMatch = /^```(\S*)/.exec(firstLineObj.text.trim());
          const lang = langMatch?.[1]?.toLowerCase() ?? "";

          if (!isActive && (lang === "mermaid" || lang === "xingyu-block" || lang === "xingyu-document")) {
            const rawBlock = state.sliceDoc(node.from, node.to);
            const label =
              lang === "mermaid"
                ? "Mermaid 图表"
                : lang === "xingyu-document"
                  ? "星屿交互文档"
                  : "星屿交互块";
            decorations.push(
              Decoration.replace({
                widget: new RenderedBlockWidget(rawBlock, node.from, label),
                block: true,
              }).range(node.from, node.to)
            );
            return;
          }

          for (let lineNo = startLine; lineNo <= endLine; lineNo += 1) {
            const line = state.doc.line(lineNo);
            if (lineNo === startLine) decorations.push(codeLineStart.range(line.from));
            else if (lineNo === endLine) decorations.push(codeLineEnd.range(line.from));
            else decorations.push(codeLineMid.range(line.from));
          }

          if (!activeLines.has(startLine)) {
            const label =
              lang === "mermaid"
                ? "Mermaid 图表"
                : lang === "xingyu-document"
                  ? "星屿交互文档"
                  : lang === "xingyu-block"
                    ? "星屿交互块"
                    : lang
                      ? lang.toUpperCase()
                      : "CODE";
            decorations.push(
              Decoration.replace({
                widget: new CodeFenceLabelWidget(label),
              }).range(firstLineObj.from, firstLineObj.to)
            );
          }
          if (endLine > startLine && !activeLines.has(endLine) && lastLineObj.text.trim() === "```") {
            decorations.push(dimMark.range(lastLineObj.from, lastLineObj.to));
          }
          return;
        }

        if (name === "HorizontalRule") {
          if (!isActive) {
            decorations.push(
              Decoration.replace({
                widget: new HorizontalRuleWidget(),
              }).range(node.from, node.to)
            );
          }
          return;
        }

        if (name === "StrongEmphasis") {
          decorations.push(boldMark.range(node.from, node.to));
          if (node.to - node.from > 4) {
            const mark = isActive ? dimMark : hideMark;
            decorations.push(mark.range(node.from, node.from + 2));
            decorations.push(mark.range(node.to - 2, node.to));
          }
          return;
        }

        if (name === "Emphasis") {
          decorations.push(italicMark.range(node.from, node.to));
          if (node.to - node.from > 2) {
            const mark = isActive ? dimMark : hideMark;
            decorations.push(mark.range(node.from, node.from + 1));
            decorations.push(mark.range(node.to - 1, node.to));
          }
          return;
        }

        if (name === "Strikethrough") {
          decorations.push(strikeMark.range(node.from, node.to));
          if (node.to - node.from > 4) {
            const mark = isActive ? dimMark : hideMark;
            decorations.push(mark.range(node.from, node.from + 2));
            decorations.push(mark.range(node.to - 2, node.to));
          }
          return;
        }

        if (name === "InlineCode") {
          decorations.push(inlineCodeMark.range(node.from, node.to));
          if (node.to - node.from > 2) {
            const mark = isActive ? dimMark : hideMark;
            decorations.push(mark.range(node.from, node.from + 1));
            decorations.push(mark.range(node.to - 1, node.to));
          }
          return;
        }

        if (name === "Link") {
          decorations.push(linkMark.range(node.from, node.to));
          if (!isActive) {
            const raw = state.sliceDoc(node.from, node.to);
            const match = /^\[([^\]]+)\]\(([^)]+)\)$/.exec(raw);
            if (match) {
              decorations.push(hideMark.range(node.from, node.from + 1));
              decorations.push(hideMark.range(node.from + 1 + match[1].length, node.to));
            }
          }
          return;
        }

        if (name === "Image" && !isActive) {
          const raw = state.sliceDoc(node.from, node.to);
          const match = /^!\[([^\]]*)\]\(([^)\s]+)(?:\s+"[^"]*")?\)$/.exec(raw);
          if (match) {
            const [, alt, url] = match;
            if (/^(?:https?:\/\/|\/)/i.test(url)) {
              decorations.push(
                Decoration.replace({
                  widget: new ImagePreviewWidget(url, alt),
                }).range(node.from, node.to)
              );
            }
          }
        }
      },
    });

  return Decoration.set(decorations, true);
}

const livePreviewField = StateField.define<DecorationSet>({
  create(state) {
    return buildLivePreviewDecorations(state);
  },
  update(decorations, tr) {
    if (tr.docChanged || tr.selection) {
      return buildLivePreviewDecorations(tr.state);
    }
    return decorations;
  },
  provide: (field) => EditorView.decorations.from(field),
});

export function livePreviewExtension(): Extension {
  return livePreviewField;
}
