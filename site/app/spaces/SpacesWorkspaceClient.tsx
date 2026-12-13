"use client";

import dynamic from "next/dynamic";
import { useCallback, useEffect, useRef, useState } from "react";
import { readApiJson } from "@/app/api-response";
import { formatMonthDay } from "../content-utils";

const UnifiedArticleStudioOverlay = dynamic(
  () => import("@/features/reader/UnifiedArticleStudioOverlay"),
  { ssr: false },
);
const AdminSpaceCollaborationDialog = dynamic(
  () => import("@/features/admin/AdminSpaceCollaborationDialog"),
  { ssr: false },
);
const AdminSpaceCoauthorDialog = dynamic(
  () => import("@/features/admin/AdminSpaceCoauthorDialog"),
  { ssr: false },
);
const AdminPreviewShareDialog = dynamic(
  () => import("@/features/admin/AdminPreviewShareDialog"),
  { ssr: false },
);

type PathNode = { id: number; parentId: number | null; name: string; slug: string };
type SpaceNode = {
  id: number;
  parentId: number | null;
  name: string;
  slug: string;
  sortOrder: number;
  childCount: number;
  articleCount: number;
  totalArticleCount?: number;
  updatedAt: string;
  path?: PathNode[];
  isInvited?: boolean;
  canRead?: boolean;
  canWrite?: boolean;
  canManage?: boolean;
};
type SpaceOverview = SpaceNode & {
  path: PathNode[];
  children: SpaceNode[];
  descendantCount: number;
};
type SpacePost = {
  id: number;
  publicId: string;
  version?: number;
  title: string;
  slug: string;
  excerpt: string;
  status: "draft" | "published";
  categoryName: string;
  updatedAt: string;
  spaceId: number | null;
  spacePath: string | null;
  canWrite?: boolean;
  canManage?: boolean;
};

export default function SpacesWorkspaceClient({
  initialSpaceId = null,
  isPersonalAccount,
  displayName,
  authorName,
  avatarUrl,
}: {
  initialSpaceId?: number | null;
  isPersonalAccount: boolean;
  displayName: string;
  authorName: string;
  avatarUrl: string;
}) {
  const [currentId, setCurrentId] = useState<number | null>(initialSpaceId);
  const [roots, setRoots] = useState<SpaceNode[]>([]);
  const [rootMeta, setRootMeta] = useState({ spaceCount: 0, articleCount: 0 });
  const [overview, setOverview] = useState<SpaceOverview | null>(null);
  const [posts, setPosts] = useState<SpacePost[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [treeOpen, setTreeOpen] = useState(false);
  const [allSpaces, setAllSpaces] = useState<SpaceNode[]>([]);
  const treeRef = useRef<HTMLDivElement>(null);

  const [createOpen, setCreateOpen] = useState(false);
  const [renameTarget, setRenameTarget] = useState<SpaceNode | null>(null);
  const [spaceNameInput, setSpaceNameInput] = useState("");
  const [submittingSpace, setSubmittingSpace] = useState(false);

  const [editorState, setEditorState] = useState<{
    postId: number | null;
    publicId?: string | null;
    spaceId: number | null;
    spacePath?: string;
  } | null>(null);

  const [collabTarget, setCollabTarget] = useState<SpaceNode | null>(null);
  const [coauthorTarget, setCoauthorTarget] = useState<{
    publicId?: string;
    spaceId: number;
    name: string;
    canWrite: boolean;
  } | null>(null);
  const [shareTarget, setShareTarget] = useState<{ id: number; publicId: string; title: string } | null>(null);

  const selectSpace = useCallback((nextId: number | null) => {
    setCurrentId(nextId);
    setTreeOpen(false);
    if (typeof window !== "undefined") {
      const url = new URL(window.location.href);
      if (nextId) url.searchParams.set("spaceId", String(nextId));
      else url.searchParams.delete("spaceId");
      window.history.replaceState(null, "", url.pathname + url.search);
    }
  }, []);

  const loadSpaceData = useCallback(async (spaceId: number | null) => {
    setLoading(true);
    setError("");
    try {
      const rootRes = await fetch("/api/spaces", { credentials: "same-origin" });
      const rootData = await readApiJson<{
        spaces?: SpaceNode[];
        roots?: SpaceNode[];
        meta?: { rootCount?: number; spaceCount?: number; articleCount?: number };
        spaceCount?: number;
        articleCount?: number;
        error?: string;
      }>(rootRes);
      if (!rootRes.ok) throw new Error(rootData.error ?? "无法读取知识空间");
      const loadedRoots = rootData.spaces ?? rootData.roots ?? [];
      setRoots(loadedRoots);
      setRootMeta({
        spaceCount: rootData.meta?.spaceCount ?? rootData.spaceCount ?? loadedRoots.length,
        articleCount: rootData.meta?.articleCount ?? rootData.articleCount
          ?? loadedRoots.reduce((sum, item) => sum + (item.totalArticleCount ?? item.articleCount ?? 0), 0),
      });

      if (spaceId) {
        const [ovRes, postRes] = await Promise.all([
          fetch(`/api/spaces/${spaceId}`, { credentials: "same-origin" }),
          fetch(`/api/spaces/${spaceId}/posts?scope=descendants`, { credentials: "same-origin" }),
        ]);
        const ovData = await readApiJson<{ space?: SpaceOverview; error?: string }>(ovRes);
        if (!ovRes.ok || !ovData.space) throw new Error(ovData.error ?? "无法进入该空间");
        setOverview(ovData.space);
        const postData = await readApiJson<{ posts?: SpacePost[]; rows?: SpacePost[] }>(postRes);
        setPosts(postData.posts ?? postData.rows ?? []);
      } else {
        setOverview(null);
        if (isPersonalAccount) {
          const mineRes = await fetch("/api/knowledge/posts?type=mine&limit=30", { credentials: "same-origin" });
          const mineData = await readApiJson<{ posts?: SpacePost[] }>(mineRes);
          setPosts(mineData.posts ?? []);
        } else if (loadedRoots.length > 0) {
          const allRes = await fetch(`/api/spaces/${loadedRoots[0].id}/posts?scope=all`, { credentials: "same-origin" });
          const allData = await readApiJson<{ posts?: SpacePost[]; rows?: SpacePost[] }>(allRes);
          setPosts(allData.posts ?? allData.rows ?? []);
        } else {
          setPosts([]);
        }
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : "加载知识空间失败");
    } finally {
      setLoading(false);
    }
  }, [isPersonalAccount]);

  useEffect(() => {
    const frame = window.requestAnimationFrame(() => {
      void loadSpaceData(currentId);
    });
    return () => window.cancelAnimationFrame(frame);
  }, [currentId, loadSpaceData]);

  useEffect(() => {
    const onJump = (event: Event) => {
      const detail = (event as CustomEvent<{ spaceId: number | null }>).detail;
      selectSpace(detail?.spaceId ?? null);
    };
    window.addEventListener("xingyu:spaces-select", onJump);
    return () => window.removeEventListener("xingyu:spaces-select", onJump);
  }, [selectSpace]);

  useEffect(() => {
    if (!treeOpen) return;
    void fetch("/api/spaces?q=", { credentials: "same-origin" })
      .then(async (res): Promise<{ spaces?: SpaceNode[]; roots?: SpaceNode[] }> => (res.ok ? res.json() : {}))
      .then((data) => {
        setAllSpaces(data.spaces ?? data.roots ?? roots);
      })
      .catch(() => setAllSpaces(roots));

    const onDown = (event: PointerEvent) => {
      if (!treeRef.current?.contains(event.target as Node)) setTreeOpen(false);
    };
    const onKey = (event: KeyboardEvent) => {
      if (event.key === "Escape") setTreeOpen(false);
    };
    document.addEventListener("pointerdown", onDown);
    document.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("pointerdown", onDown);
      document.removeEventListener("keydown", onKey);
    };
  }, [treeOpen, roots]);

  async function handleCreateSpace() {
    const trimmed = spaceNameInput.trim();
    if (!trimmed || submittingSpace) return;
    setSubmittingSpace(true);
    setError("");
    try {
      const res = await fetch("/api/spaces", {
        method: "POST",
        credentials: "same-origin",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ name: trimmed, parentId: currentId }),
      });
      const data = await readApiJson<{ space?: SpaceNode; error?: string }>(res);
      if (!res.ok) throw new Error(data.error ?? "创建空间失败");
      setCreateOpen(false);
      setSpaceNameInput("");
      await loadSpaceData(currentId);
    } catch (err) {
      setError(err instanceof Error ? err.message : "创建空间失败");
    } finally {
      setSubmittingSpace(false);
    }
  }

  async function handleRenameSpace() {
    if (!renameTarget) return;
    const trimmed = spaceNameInput.trim();
    if (!trimmed || submittingSpace) return;
    setSubmittingSpace(true);
    setError("");
    try {
      const res = await fetch(`/api/spaces/${renameTarget.id}`, {
        method: "PATCH",
        credentials: "same-origin",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ name: trimmed }),
      });
      const data = await readApiJson<{ error?: string }>(res);
      if (!res.ok) throw new Error(data.error ?? "重命名失败");
      setRenameTarget(null);
      setSpaceNameInput("");
      await loadSpaceData(currentId);
    } catch (err) {
      setError(err instanceof Error ? err.message : "重命名失败");
    } finally {
      setSubmittingSpace(false);
    }
  }

  async function handleDeleteSpace(node: SpaceNode) {
    if (!window.confirm(`确定删除空空间「${node.name}」吗？`)) return;
    setError("");
    try {
      const res = await fetch(`/api/spaces/${node.id}`, {
        method: "DELETE",
        credentials: "same-origin",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ mode: "empty" }),
      });
      const data = await readApiJson<{ error?: string }>(res);
      if (!res.ok) throw new Error(data.error ?? "删除失败（请先清空或移出子内容）");
      if (currentId === node.id) selectSpace(node.parentId);
      else await loadSpaceData(currentId);
    } catch (err) {
      setError(err instanceof Error ? err.message : "删除空间失败");
    }
  }

  async function handleDeletePost(post: SpacePost) {
    if (!window.confirm(`确定删除《${post.title}》吗？删除后无法恢复。`)) return;
    setError("");
    try {
      const res = isPersonalAccount
        ? await fetch(`/api/knowledge/posts/${encodeURIComponent(post.publicId)}`, {
            method: "DELETE",
            credentials: "same-origin",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({ expected_version: post.version ?? 1 }),
          })
        : await fetch(`/api/posts/${post.id}`, {
            method: "DELETE",
            credentials: "same-origin",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({ version: post.version ?? 1 }),
          });
      const data = await readApiJson<{ error?: string }>(res);
      if (!res.ok) throw new Error(data.error ?? "删除失败");
      setPosts((prev) => prev.filter((item) => item.id !== post.id));
    } catch (err) {
      setError(err instanceof Error ? err.message : "删除失败");
    }
  }

  const childSpaces = overview ? overview.children : roots;
  const currentPathLabel = overview
    ? overview.path.map((p) => p.name).join(" / ")
    : "随手记 · 私有根目录";
  const canWriteHere = overview ? overview.canWrite !== false : true;
  const canManageHere = overview ? overview.canManage !== false : true;
  const isInvitedSpace = Boolean(overview?.isInvited);

  return (
    <div className="xy-spaces-shell">
      {/* Airy Editorial Header — matching / and /archive, zero boxy toolbar */}
      <header className="xy-spaces-hero">
        {overview ? (
          <nav className="xy-spaces-crumb-inline" aria-label="空间路径">
            <button type="button" onClick={() => selectSpace(null)}>知识空间</button>
            {overview.path.map((node, index) => (
              <span key={node.id}>
                <i aria-hidden="true">/</i>
                <button
                  type="button"
                  className={index === overview.path.length - 1 ? "current" : ""}
                  onClick={() => selectSpace(node.id)}
                >
                  {node.name}
                </button>
              </span>
            ))}
          </nav>
        ) : (
          <p className="xy-spaces-eyebrow">
            {isInvitedSpace ? "SHARED SPACE · 受邀协作" : `PRIVATE SPACES · ${displayName}`}
          </p>
        )}

        <h1>{overview ? overview.name : "知识空间"}</h1>
        <p className="xy-spaces-sub">
          {isInvitedSpace
            ? "受邀协作空间 · 按成员角色授权访问，绝不进入公开博客。"
            : `${rootMeta.spaceCount} 个空间 · ${rootMeta.articleCount} 篇私有文档 · 仅授权可见，绝不进入公开博客。`}
        </p>

        {/* Centered Airy Pill Row — identical rhythm to /archive */}
        <div className="xy-spaces-pills" ref={treeRef}>
          <button
            type="button"
            className={`xy-spaces-pill${currentId === null ? " active" : ""}`}
            onClick={() => selectSpace(null)}
          >
            全部空间
          </button>

          <div className="xy-spaces-dropdown-wrap">
            <button
              type="button"
              className={`xy-spaces-pill${treeOpen ? " open" : ""}`}
              aria-expanded={treeOpen}
              onClick={() => setTreeOpen((prev) => !prev)}
            >
              <span>目录</span>
              <b>{rootMeta.spaceCount}</b>
              <i className="xy-spaces-chevron" aria-hidden="true">
                <svg viewBox="0 0 12 12" width="11" height="11" fill="none">
                  <path d="M4.25 2.5L7.75 6l-3.5 3.5" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round" />
                </svg>
              </i>
            </button>

            {treeOpen ? (
              <div className="xy-spaces-tree-popover" role="menu" aria-label="知识空间目录">
                <div className="xy-spaces-tree-head">
                  <span>切换空间</span>
                  <span>⌘K 瞬跳</span>
                </div>
                <button
                  type="button"
                  className={`xy-spaces-tree-item${currentId === null ? " active" : ""}`}
                  onClick={() => selectSpace(null)}
                >
                  <span>全部空间（根目录）</span>
                  <small>{rootMeta.articleCount}</small>
                </button>
                {allSpaces.map((item) => (
                  <button
                    key={item.id}
                    type="button"
                    className={`xy-spaces-tree-item${currentId === item.id ? " active" : ""}`}
                    onClick={() => selectSpace(item.id)}
                  >
                    <span>{item.path?.length ? item.path.map((p) => p.name).join(" / ") : item.name}</span>
                    <small>{item.totalArticleCount ?? item.articleCount ?? 0}</small>
                  </button>
                ))}
              </div>
            ) : null}
          </div>

          {overview && canManageHere ? (
            <button
              type="button"
              className="xy-spaces-pill"
              onClick={() => setCollabTarget(overview)}
            >
              协作与邀请
            </button>
          ) : null}

          {canManageHere ? (
            <button
              type="button"
              className="xy-spaces-pill"
              onClick={() => {
                setSpaceNameInput("");
                setCreateOpen(true);
              }}
            >
              + {overview ? "子空间" : "新建空间"}
            </button>
          ) : null}

          {canWriteHere ? (
            <button
              type="button"
              className="xy-spaces-pill-primary"
              onClick={() =>
                setEditorState({
                  postId: null,
                  spaceId: currentId,
                  spacePath: currentPathLabel,
                })
              }
            >
              + 写文档
            </button>
          ) : null}
        </div>
      </header>

      {error ? <p className="xy-spaces-error" role="alert">{error}</p> : null}

      {/* Sub-space Glass Cards */}
      {childSpaces.length > 0 ? (
        <section aria-label="知识空间列表">
          <div className="xy-spaces-section-head">
            <h2>{overview ? "子空间" : "空间"}</h2>
            <span>{childSpaces.length} 个</span>
          </div>
          <div className="xy-spaces-card-grid">
            {childSpaces.map((space) => (
              <article
                key={space.id}
                className="xy-space-card"
                tabIndex={0}
                onClick={() => selectSpace(space.id)}
                onKeyDown={(event) => {
                  if (event.target === event.currentTarget && (event.key === "Enter" || event.key === " ")) {
                    event.preventDefault();
                    selectSpace(space.id);
                  }
                }}
              >
                <div className="xy-space-card-head">
                  <h3>{space.name}</h3>
                  {space.isInvited ? <span className="xy-space-card-badge">协作中</span> : null}
                </div>
                <div className="xy-space-card-meta">
                  <span>
                    {space.totalArticleCount ?? space.articleCount} 篇文档
                    {space.childCount ? ` · ${space.childCount} 个子空间` : ""}
                  </span>
                  {space.canManage !== false ? (
                    <span className="xy-space-card-ops" onClick={(e) => e.stopPropagation()}>
                      <button type="button" onClick={() => setCollabTarget(space)}>邀请</button>
                      <button
                        type="button"
                        onClick={() => {
                          setRenameTarget(space);
                          setSpaceNameInput(space.name);
                        }}
                      >
                        改名
                      </button>
                      <button type="button" onClick={() => void handleDeleteSpace(space)}>删除</button>
                    </span>
                  ) : null}
                </div>
              </article>
            ))}
          </div>
        </section>
      ) : null}

      {/* Documents List */}
      <section aria-label="空间文档列表">
        <div className="xy-spaces-section-head">
          <h2>{overview ? `「${overview.name}」的文档` : "文档"}</h2>
          <span>{posts.length} 篇</span>
        </div>

        {loading ? (
          <div className="xy-spaces-empty">正在加载…</div>
        ) : posts.length ? (
          <div className="xy-space-docs">
            {posts.map((post) => {
              const canEditDoc = post.canWrite !== false && canWriteHere;
              return (
                <article key={post.id} className="xy-space-doc-row">
                  <time className="xy-space-doc-date">{formatMonthDay(post.updatedAt)}</time>
                  <div className="xy-space-doc-main">
                    <div className="xy-space-doc-meta">
                      <span>{post.spacePath || post.categoryName || "随手记"}</span>
                      <em className="xy-space-doc-lock">私有</em>
                    </div>
                    <button
                      type="button"
                      className="xy-space-doc-title"
                      onClick={() =>
                        setEditorState({
                          postId: post.id,
                          publicId: post.publicId,
                          spaceId: post.spaceId,
                          spacePath: post.spacePath ?? currentPathLabel,
                        })
                      }
                    >
                      {post.title || "未命名文档"}
                    </button>
                    {post.excerpt ? <p className="xy-space-doc-excerpt">{post.excerpt}</p> : null}
                  </div>
                  <div className="xy-space-doc-actions">
                    {canEditDoc ? (
                      <button
                        type="button"
                        onClick={() =>
                          setEditorState({
                            postId: post.id,
                            publicId: post.publicId,
                            spaceId: post.spaceId,
                            spacePath: post.spacePath ?? currentPathLabel,
                          })
                        }
                      >
                        编辑
                      </button>
                    ) : null}
                    {post.spaceId ? (
                      <button
                        type="button"
                        onClick={() =>
                          setCoauthorTarget({
                            publicId: post.publicId,
                            spaceId: post.spaceId!,
                            name: post.title,
                            canWrite: canEditDoc,
                          })
                        }
                      >
                        共创
                      </button>
                    ) : null}
                    <button
                      type="button"
                      onClick={() =>
                        setShareTarget({ id: post.id, publicId: post.publicId, title: post.title })
                      }
                    >
                      分享
                    </button>
                    {canEditDoc ? (
                      <button
                        type="button"
                        className="danger"
                        onClick={() => void handleDeletePost(post)}
                      >
                        删除
                      </button>
                    ) : null}
                  </div>
                </article>
              );
            })}
          </div>
        ) : (
          <div className="xy-spaces-empty">
            <b>{overview ? `「${overview.name}」还没有文档` : "这里还没有私有文档"}</b>
            <span>点「+ 写文档」直接落笔，仅自己可见，随时整理归类或邀请协作者。</span>
          </div>
        )}
      </section>

      {/* Create Space Modal */}
      {createOpen ? (
        <div
          className="xy-space-modal-backdrop"
          onMouseDown={(e) => {
            if (e.target === e.currentTarget) setCreateOpen(false);
          }}
        >
          <div className="xy-space-modal" role="dialog" aria-modal="true" aria-label="新建知识空间">
            <h3>{overview ? `在「${overview.name}」下新建子空间` : "新建知识空间"}</h3>
            <input
              type="text"
              autoFocus
              value={spaceNameInput}
              placeholder="例如：产品思考、研发手册、读书笔记"
              onChange={(e) => setSpaceNameInput(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === "Enter") void handleCreateSpace();
              }}
            />
            <div className="xy-space-modal-foot">
              <button type="button" className="xy-spaces-pill" onClick={() => setCreateOpen(false)}>
                取消
              </button>
              <button
                type="button"
                className="xy-spaces-pill-primary"
                disabled={!spaceNameInput.trim() || submittingSpace}
                onClick={() => void handleCreateSpace()}
              >
                {submittingSpace ? "创建中…" : "创建"}
              </button>
            </div>
          </div>
        </div>
      ) : null}

      {/* Rename Space Modal */}
      {renameTarget ? (
        <div
          className="xy-space-modal-backdrop"
          onMouseDown={(e) => {
            if (e.target === e.currentTarget) setRenameTarget(null);
          }}
        >
          <div className="xy-space-modal" role="dialog" aria-modal="true" aria-label="重命名空间">
            <h3>重命名「{renameTarget.name}」</h3>
            <input
              type="text"
              autoFocus
              value={spaceNameInput}
              onChange={(e) => setSpaceNameInput(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === "Enter") void handleRenameSpace();
              }}
            />
            <div className="xy-space-modal-foot">
              <button type="button" className="xy-spaces-pill" onClick={() => setRenameTarget(null)}>
                取消
              </button>
              <button
                type="button"
                className="xy-spaces-pill-primary"
                disabled={!spaceNameInput.trim() || submittingSpace}
                onClick={() => void handleRenameSpace()}
              >
                {submittingSpace ? "保存中…" : "保存"}
              </button>
            </div>
          </div>
        </div>
      ) : null}

      {/* Unified Single Article Editor */}
      {editorState ? (
        <UnifiedArticleStudioOverlay
          postId={editorState.postId}
          publicId={editorState.publicId}
          initialSpaceId={editorState.spaceId}
          initialSpacePath={editorState.spacePath}
          isPersonalAccount={isPersonalAccount}
          onClose={() => setEditorState(null)}
          onSaved={() => {
            void loadSpaceData(currentId);
          }}
        />
      ) : null}

      {/* Space Collaboration & Invitations Dialog */}
      {collabTarget ? (
        <AdminSpaceCollaborationDialog
          spaceId={collabTarget.id}
          spaceName={collabTarget.name}
          onClose={() => setCollabTarget(null)}
          onUpdated={() => void loadSpaceData(currentId)}
        />
      ) : null}

      {/* AI Co-authoring & Revisions Dialog */}
      {coauthorTarget ? (
        <AdminSpaceCoauthorDialog
          spaceId={coauthorTarget.spaceId}
          spaceName={coauthorTarget.name}
          publicId={coauthorTarget.publicId}
          canWrite={coauthorTarget.canWrite}
          authorName={authorName}
          avatarUrl={avatarUrl}
          onClose={() => setCoauthorTarget(null)}
          onUpdated={() => void loadSpaceData(currentId)}
        />
      ) : null}

      {/* Private Preview Share Link Dialog */}
      {shareTarget ? (
        <AdminPreviewShareDialog
          post={{ id: shareTarget.id, title: shareTarget.title }}
          onClose={() => setShareTarget(null)}
        />
      ) : null}
    </div>
  );
}
