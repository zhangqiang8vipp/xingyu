"use client";

import { useMemo, type RefObject } from "react";
import { formatLongDate } from "@/app/content-utils";
import FrontstagePreviewPane, { type FrontstagePreviewHandle } from "./FrontstagePreviewPane";

export type ArticleDraft = {
  id?: number;
  publicId?: string;
  version?: number;
  title: string;
  slug?: string;
  excerpt: string;
  content: string;
  publishedAt?: string | null;
  status?: "draft" | "published";
  spaceId?: number | null;
  spacePath?: string;
};

/** Shared by the unified writing studio and knowledge-space preview dialog: never fork public preview markup. */
export function ArticleFrontstage({
  draft,
  categoryName,
  categoryColor,
  authorName,
  avatarUrl,
  inspectable = false,
  showSyncScrollToggle = false,
  syncScroll = true,
  onSyncScrollChange,
  onFocusField,
  onFocusSourceLine,
  onPreviewScrollLine,
  previewRef,
}: {
  draft: ArticleDraft;
  categoryName: string;
  categoryColor: string;
  authorName: string;
  avatarUrl: string;
  inspectable?: boolean;
  showSyncScrollToggle?: boolean;
  syncScroll?: boolean;
  onSyncScrollChange?: (next: boolean) => void;
  onFocusField?: (field: string) => void;
  onFocusSourceLine?: (line: number) => void;
  onPreviewScrollLine?: (line: number) => void;
  previewRef?: RefObject<FrontstagePreviewHandle | null>;
}) {
  const payload = useMemo(
    () => ({
      ...draft,
      title: draft.title || "未命名文章",
      excerpt: draft.excerpt || "文章摘要会显示在这里。",
      content: draft.content || "从左侧开始写作，正文会在这里实时呈现。",
      categoryName,
      categoryColor,
      authorName,
      avatarUrl,
      publishedLabel: formatLongDate(draft.publishedAt, "预览日期"),
    }),
    [draft, categoryName, categoryColor, authorName, avatarUrl]
  );

  // A separate URL per draft prevents the browser from preserving a previous
  // iframe document when an editor switches directly from one article to another.
  const identity = draft.publicId ?? draft.id ?? "new-draft";
  const source = `/admin/article-preview?draft=${encodeURIComponent(String(identity))}`;

  return (
    <FrontstagePreviewPane
      key={String(identity)}
      kind="article"
      src={source}
      title="真实文章前台预览"
      label="真实前台预览"
      payload={payload}
      inspectable={inspectable}
      showSyncScrollToggle={showSyncScrollToggle}
      syncScroll={syncScroll}
      onSyncScrollChange={onSyncScrollChange}
      onFocusField={onFocusField}
      onFocusSourceLine={onFocusSourceLine}
      onPreviewScrollLine={onPreviewScrollLine}
      previewRef={previewRef}
    />
  );
}
