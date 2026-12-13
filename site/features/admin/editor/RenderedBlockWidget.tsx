import { WidgetType, type EditorView } from "@codemirror/view";
import { createRoot, type Root } from "react-dom/client";
import MarkdownRenderer from "../../markdown/MarkdownRenderer";

/**
 * Renders a complex Markdown block (Mermaid, KaTeX display math, Markdown table,
 * xingyu-block, xingyu-document) using the exact public MarkdownRenderer inside
 * CodeMirror Live Preview. Clicking the rendered block places the cursor on its
 * first line so the author can immediately edit the raw source in place (Typora-style).
 */
export class RenderedBlockWidget extends WidgetType {
  private root: Root | null = null;

  constructor(
    readonly markdown: string,
    readonly blockFrom: number,
    readonly kindLabel: string
  ) {
    super();
  }

  eq(other: RenderedBlockWidget) {
    return other.markdown === this.markdown && other.kindLabel === this.kindLabel;
  }

  toDOM(view: EditorView) {
    const container = document.createElement("div");
    container.className = "cm-xy-rendered-block markdown-body";
    container.title = `点击编辑${this.kindLabel}源码`;

    const badge = document.createElement("span");
    badge.className = "cm-xy-rendered-block-hint";
    badge.textContent = `点击编辑 ${this.kindLabel}`;
    container.appendChild(badge);

    const mount = document.createElement("div");
    container.appendChild(mount);

    container.addEventListener("mousedown", (event) => {
      event.preventDefault();
      view.dispatch({
        selection: { anchor: this.blockFrom },
        scrollIntoView: true,
      });
      view.focus();
    });

    this.root = createRoot(mount);
    this.root.render(<MarkdownRenderer>{this.markdown}</MarkdownRenderer>);
    return container;
  }

  destroy() {
    const root = this.root;
    this.root = null;
    if (root) {
      // Unmount asynchronously to avoid React 19 sync-unmount-during-render warning
      queueMicrotask(() => root.unmount());
    }
  }

  ignoreEvent() {
    return true;
  }
}
