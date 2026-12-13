"use client";

import dynamic from "next/dynamic";
import { useRouter } from "next/navigation";
import { useState } from "react";
import Card from "@/features/ui/Card";
import ListRow from "@/features/ui/ListRow";
import { formatMonthDay, formatPublicationYear } from "../content-utils";
import ArchiveWriteButton from "./ArchiveWriteButton";

const UnifiedArticleStudioOverlay = dynamic(
  () => import("@/features/reader/UnifiedArticleStudioOverlay"),
  { ssr: false },
);

export type PersonalArchiveItem = {
  id: number;
  publicId: string;
  version: number;
  title: string;
  excerpt: string;
  categoryName: string;
  categoryColor: string | null;
  badge: string;
  date: string | null;
  canEdit: boolean;
};

export default function ArchivePersonalList({
  initialRows,
  scope,
  isAdmin,
}: {
  initialRows: PersonalArchiveItem[];
  scope: "drafts" | "mine";
  isAdmin: boolean;
}) {
  const router = useRouter();
  const [rows, setRows] = useState(initialRows);
  const [editing, setEditing] = useState<PersonalArchiveItem | null>(null);
  const [deletingId, setDeletingId] = useState<number | null>(null);
  const [error, setError] = useState("");

  async function handleDelete(item: PersonalArchiveItem) {
    if (!item.canEdit) {
      setError("你只能删除自己的文章。");
      return;
    }
    if (!window.confirm(`确定删除《${item.title}》吗？删除后无法恢复。`)) return;
    setDeletingId(item.id);
    setError("");
    try {
      const response = isAdmin
        ? await fetch(`/api/posts/${item.id}`, {
            method: "DELETE",
            credentials: "same-origin",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({ version: item.version }),
          })
        : await fetch(`/api/knowledge/posts/${encodeURIComponent(item.publicId)}`, {
            method: "DELETE",
            credentials: "same-origin",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({ expected_version: item.version }),
          });
      if (!response.ok) {
        const data = await response.json().catch(() => ({})) as { error?: string };
        setError(data.error ?? "删除失败，请刷新后重试");
        return;
      }
      setRows((prev) => prev.filter((row) => row.id !== item.id));
    } catch {
      setError("网络异常，请稍后重试");
    } finally {
      setDeletingId(null);
    }
  }

  if (!rows.length) {
    return (
      <Card className="empty-state">
        <b>{scope === "drafts" ? "目前没有草稿" : "还没有个人知识文章"}</b>
        <p>{scope === "drafts" ? "所有公开文章都已发布，或者直接开始写一篇新草稿。" : "你可以直接在这里新建一篇私有笔记，只对自己可见。"}</p>
        <ArchiveWriteButton
          isPersonalAccount={!isAdmin}
          label="+ 写一篇新文章"
          className="archive-write-cta archive-empty-cta"
        />
      </Card>
    );
  }

  const groups = groupByYear(rows);

  return (
    <>
      {error ? <p className="archive-inline-error" role="alert">{error}</p> : null}
      {groups.map(([year, posts]) => (
        <section className="archive-year" key={year}>
          <header><b>{year}</b><span>{posts.length} 篇</span></header>
          <div>
            {posts.map((post) => (
              <ListRow
                key={post.id}
                as="div"
                className="archive-row"
                wideTrailing
                leading={<time>{formatMonthDay(post.date)}</time>}
                trailing={
                  <span className="archive-row-actions">
                    <button
                      type="button"
                      className="archive-row-edit-pill"
                      onClick={() => setEditing(post)}
                    >
                      编辑
                    </button>
                    {post.canEdit ? (
                      <button
                        type="button"
                        className="archive-row-delete-pill"
                        disabled={deletingId === post.id}
                        onClick={() => void handleDelete(post)}
                      >
                        {deletingId === post.id ? "删除中…" : "删除"}
                      </button>
                    ) : null}
                  </span>
                }
              >
                <span style={{ color: post.categoryColor ?? undefined }}>
                  {post.categoryName}
                  <em className="archive-private-badge">{post.badge}</em>
                </span>
                <h2>
                  <button type="button" className="archive-row-title-link" onClick={() => setEditing(post)}>
                    {post.title}
                  </button>
                </h2>
                <p>{post.excerpt}</p>
              </ListRow>
            ))}
          </div>
        </section>
      ))}
      {editing ? (
        <UnifiedArticleStudioOverlay
          postId={editing.id}
          publicId={editing.publicId}
          isPersonalAccount={!isAdmin}
          onClose={() => setEditing(null)}
          onSaved={(patch) => {
            setRows((prev) => prev.map((row) => row.id === editing.id ? { ...row, title: patch.title, excerpt: patch.excerpt } : row));
            router.refresh();
          }}
        />
      ) : null}
    </>
  );
}

function groupByYear(rows: PersonalArchiveItem[]) {
  const groups = new Map<string, PersonalArchiveItem[]>();
  rows.forEach((post) => {
    const year = formatPublicationYear(post.date);
    groups.set(year, [...(groups.get(year) ?? []), post]);
  });
  return [...groups.entries()];
}
