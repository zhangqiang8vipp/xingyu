import type { Root } from "mdast";
import { isValidElement, memo, type ReactNode } from "react";
import ReactMarkdown from "react-markdown";
import rehypeKatex from "rehype-katex";
import rehypeHighlight from "rehype-highlight";
import rehypeRaw from "rehype-raw";
import rehypeSanitize, { defaultSchema } from "rehype-sanitize";
import remarkDirective from "remark-directive";
import remarkGfm from "remark-gfm";
import remarkMath from "remark-math";
import { visit } from "unist-util-visit";
import MarkdownMermaid from "./MarkdownMermaid";
import MarkdownCodeCopyButton from "./MarkdownCodeCopyButton";
import MarkdownKatexStyles from "./MarkdownKatexStyles";
import XingyuBlockView from "../document-blocks/XingyuBlockView";
import { parseXingyuBlock } from "../document-blocks/schema";
import XingyuDocumentView from "../document-blocks/XingyuDocumentView";
import XingyuDocumentStyles from "../document-blocks/XingyuDocumentStyles";
import { parseXingyuDocument } from "../document-blocks/xingyu-document";

const calloutNames = new Set(["tip", "note", "warning", "quote"]);
const calloutLabels: Record<string, string> = { tip: "提示", note: "笔记", warning: "注意", quote: "摘录" };

function readNodeText(node: ReactNode): string {
  if (typeof node === "string" || typeof node === "number") return String(node);
  if (Array.isArray(node)) return node.map(readNodeText).join("");
  if (isValidElement<{ children?: ReactNode }>(node)) return readNodeText(node.props.children);
  return "";
}

function codeLanguage(node: ReactNode): string {
  const first = Array.isArray(node) ? node.find(isValidElement) : node;
  if (!isValidElement<{ className?: string }>(first)) return "text";
  return /language-([\w+-]+)/.exec(first.props.className || "")?.[1]?.toLowerCase() || "text";
}

function languageFromPreNode(node: unknown): string {
  const child = (node as { children?: Array<{ properties?: { className?: string | string[] } }> })?.children?.[0];
  const classes = child?.properties?.className;
  const value = Array.isArray(classes) ? classes.join(" ") : classes || "";
  return /language-([\w+-]+)/.exec(value)?.[1]?.toLowerCase() || "";
}

function languageLabel(language: string): string {
  const names: Record<string, string> = {
    ts: "TypeScript", tsx: "TSX", js: "JavaScript", jsx: "JSX", json: "JSON",
    sh: "Shell", shell: "Shell", bash: "Bash", zsh: "Zsh", ps1: "PowerShell", powershell: "PowerShell",
    py: "Python", python: "Python", html: "HTML", xml: "XML", css: "CSS", scss: "SCSS",
    sql: "SQL", yaml: "YAML", yml: "YAML", md: "Markdown", markdown: "Markdown",
    java: "Java", go: "Go", rust: "Rust", rs: "Rust", c: "C", cpp: "C++", csharp: "C#", cs: "C#",
    diff: "Diff", dockerfile: "Dockerfile", text: "Plain text",
  };
  return names[language] || language.toUpperCase();
}

function attachmentDetails(href: string | undefined, title: string | undefined, children: ReactNode) {
  if (!href || !/^\/api\/attachments\/att_[a-f0-9]{32}\//i.test(href)) return null;
  const name = readNodeText(children) || decodeURIComponent(href.split("/").pop() || "附件");
  const extension = name.includes(".") ? name.split(".").pop()!.toUpperCase() : "FILE";
  return { name, extension, metadata: title || "博客附件" };
}

function previewAuthorizedUrl(url: string | undefined, previewToken?: string) {
  if (!url || !previewToken || !/^\/api\/attachments\/att_[a-f0-9]{32}\//i.test(url)) return url;
  const separator = url.includes("?") ? "&" : "?";
  return `${url}${separator}preview=${encodeURIComponent(previewToken)}`;
}

const responsiveImageWidths = [480, 768, 1200, 1600] as const;

function responsiveImageUrl(url: string, width: number) {
  const separator = url.includes("?") ? "&" : "?";
  return `${url}${separator}width=${width}`;
}

function isResizableLocalImage(url: string) {
  return /^\/api\/(?:attachments\/att_[a-f0-9]{32}\/|media\/)/i.test(url)
    && !/\.gif(?:\?|$)/i.test(url);
}

function remarkSourceLineAnchors() {
  return (tree: Root) => {
    for (const child of tree.children) {
      const line = child.position?.start?.line;
      if (!line) continue;
      const data = (child.data ??= {}) as { hProperties?: Record<string, unknown> };
      data.hProperties = { ...(data.hProperties ?? {}), "data-source-line": String(line) };
    }
  };
}

function extractDirectiveLabel(node: { children?: Array<{ data?: { directiveLabel?: boolean }; children?: Array<{ value?: string }> }> }): string | undefined {
  const first = node.children?.[0];
  if (!first?.data?.directiveLabel) return undefined;
  const text = (first.children ?? []).map((child) => child.value ?? "").join("").trim();
  node.children?.shift();
  return text || undefined;
}

function remarkXingyuDirectives() {
  return (tree: Root) => {
    visit(tree, "containerDirective", (node) => {
      const label = extractDirectiveLabel(node as Parameters<typeof extractDirectiveLabel>[0]) || (node as { label?: string }).label;
      if (node.name === "details") {
        node.data = { hName: "details", hProperties: { className: ["md-details"], dataSummary: label || "展开补充" } };
      } else if (calloutNames.has(node.name)) {
        node.data = {
          hName: "aside",
          hProperties: { className: ["md-callout", `md-callout-${node.name}`], dataTitle: label || calloutLabels[node.name] },
        };
      }
    });
  };
}

const markdownSchema = {
  ...defaultSchema,
  tagNames: [...(defaultSchema.tagNames || []), "aside", "details", "summary", "figure", "figcaption", "mark", "kbd", "sub", "sup", "video", "audio", "source"],
  attributes: {
    ...defaultSchema.attributes,
    "*": [...(defaultSchema.attributes?.["*"] || []), "className", "dataTitle", "dataSummary", "dataSourceLine"],
    a: [...(defaultSchema.attributes?.a || []), "target", "rel"],
    img: [...(defaultSchema.attributes?.img || []), "width", "height", "loading"],
    video: ["src", "controls", "preload", "poster", "width", "height"],
    audio: ["src", "controls", "preload"],
    source: ["src", "type"],
  },
};

const MarkdownRenderer = memo(function MarkdownRenderer({ children, previewToken, sourceLineAnchors = false }: { children: string; previewToken?: string; sourceLineAnchors?: boolean }) {
  const hasMath = /(^|[^\\])\$\$[\s\S]+?\$\$|(^|[^\\])\$(?!\s)(?:\\.|[^$\n])+\$/m.test(children);
  const hasDocument = /^```xingyu-document\s*$/m.test(children);
  const remarkPlugins = sourceLineAnchors
    ? [remarkGfm, remarkMath, remarkDirective, remarkXingyuDirectives, remarkSourceLineAnchors]
    : [remarkGfm, remarkMath, remarkDirective, remarkXingyuDirectives];
  return <>
    {hasMath && <MarkdownKatexStyles />}
    {hasDocument && <XingyuDocumentStyles />}
    <ReactMarkdown
      remarkPlugins={remarkPlugins}
      rehypePlugins={[
        rehypeRaw,
        [rehypeSanitize, markdownSchema],
        [rehypeHighlight, { detect: true, plainText: ["mermaid", "xingyu-block", "xingyu-document", "plaintext", "text", "txt"] }],
        rehypeKatex,
      ]}
      components={{
      a({ href, title, children: linkChildren, ...props }) {
        const attachment = attachmentDetails(href, title, linkChildren);
        if (!attachment) return <a href={href} title={title} {...props}>{linkChildren}</a>;
        return <a className="md-attachment-card" href={previewAuthorizedUrl(href, previewToken)} title={`打开 ${attachment.name}`} target="_blank" rel="noreferrer" {...props}>
          <span className="md-attachment-kind" aria-hidden="true">{attachment.extension.slice(0, 5)}</span>
          <span className="md-attachment-copy"><strong>{attachment.name}</strong><small>{attachment.metadata}</small></span>
          <span className="md-attachment-action">{attachment.extension === "PDF" ? "预览" : "下载"} <i>↗</i></span>
        </a>;
      },
      img({ src, alt, ...props }) {
        const resolvedSrc = previewAuthorizedUrl(typeof src === "string" ? src : undefined, previewToken);
        const responsive = resolvedSrc && isResizableLocalImage(resolvedSrc) ? {
          src: responsiveImageUrl(resolvedSrc, 1200),
          srcSet: responsiveImageWidths.map((width) => `${responsiveImageUrl(resolvedSrc, width)} ${width}w`).join(", "),
          sizes: "(max-width: 760px) calc(100vw - 40px), 720px",
        } : { src: resolvedSrc };
        return <img {...props} {...responsive} loading={props.loading ?? "lazy"} decoding={props.decoding ?? "async"} alt={alt ?? ""} />;
      },
      pre({ children: preChildren, node, ...props }) {
        const source = readNodeText(preChildren).replace(/\n$/, "");
        const language = languageFromPreNode(node) || codeLanguage(preChildren);
        const sourceLine = sourceLineAnchors ? (node as { position?: { start?: { line?: number } } })?.position?.start?.line : undefined;
        const lineAttr = sourceLine ? { "data-source-line": String(sourceLine) } : {};
        if (language === "mermaid") return sourceLine ? <div {...lineAttr}>{preChildren}</div> : <>{preChildren}</>;
        if (language === "xingyu-block") {
          const block = parseXingyuBlock(source);
          if (block) return sourceLine ? <div {...lineAttr}><XingyuBlockView block={block} /></div> : <XingyuBlockView block={block} />;
          // Malformed/unknown blocks remain visible as ordinary fenced code.
        }
        if (language === "xingyu-document") {
          const document = parseXingyuDocument(source);
          if (document.ok) return sourceLine ? <div {...lineAttr}><XingyuDocumentView source={source} /></div> : <XingyuDocumentView source={source} />;
          // Malformed/unknown documents remain visible as ordinary fenced code.
        }
        return <div className="md-code-block" {...lineAttr}><span className="md-code-language">{languageLabel(language)}</span><pre {...props}>{preChildren}</pre><MarkdownCodeCopyButton value={source} /></div>;
      },
      code({ className, children: codeChildren, ...props }) {
        const language = /language-(\S+)/.exec(className || "")?.[1];
        if (language === "mermaid") return <MarkdownMermaid chart={String(codeChildren).replace(/\n$/, "")} />;
        return <code className={className} {...props}>{codeChildren}</code>;
      },
      details({ children: detailChildren, ...props }) {
        const summary = String((props as Record<string, unknown>)["data-summary"] || (props as Record<string, unknown>).dataSummary || "展开补充");
        return <details {...props}><summary>{summary}</summary>{detailChildren}</details>;
      },
      aside({ children: asideChildren, ...props }) {
        const title = String((props as Record<string, unknown>)["data-title"] || (props as Record<string, unknown>).dataTitle || "说明");
        return <aside {...props}><strong>{title}</strong>{asideChildren}</aside>;
      },
      }}
    >{children.replace(/^(:{3,})(tip|note|warning|quote|details)[ \t]+([^[\r\n][^\r\n]*)$/gm, "$1$2[$3]")}</ReactMarkdown>
  </>;
});

export default MarkdownRenderer;
