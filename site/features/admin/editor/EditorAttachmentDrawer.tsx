"use client";

import { useRef, useState } from "react";
import { useModalFocus } from "../../ui/useModalFocus";

export type AttachmentItem = {
  id: string;
  name: string;
  contentType: string;
  size: number;
  createdAt: string;
  url: string;
  markdown: string;
};

export const ATTACHMENT_ACCEPT =
  "image/jpeg,image/png,image/webp,image/gif,image/avif,application/pdf,text/plain,text/markdown,text/csv,application/json,application/zip,.md,.markdown,.txt,.log,.csv,.json,.zip,.docx,.xlsx,.pptx";
export const MAX_ATTACHMENT_BYTES = 25 * 1024 * 1024;

export async function readAttachmentResponse(response: Response) {
  try {
    return (await response.json()) as {
      id?: string;
      markdown?: string;
      attachment?: AttachmentItem;
      attachments?: AttachmentItem[];
      error?: string;
      version?: number | null;
    };
  } catch {
    return {
      error: response.ok ? "服务器返回了无法识别的数据" : "服务器没有返回错误详情",
    };
  }
}

export function uploadErrorDetail(status: number, error?: string) {
  if (error) return error;
  if (status === 401) return "登录状态已失效，请刷新页面并重新登录";
  if (status === 413) return "文件超过 25 MB 限制";
  if (status === 415) return "文件格式不受支持";
  if (status >= 500) return "附件存储服务暂时不可用，请稍后重试";
  return `上传请求失败（HTTP ${status}）`;
}

export function friendlyClientError(error: unknown, fallback: string) {
  if (error instanceof TypeError) return "无法连接附件服务，请检查网络后重试";
  return error instanceof Error && error.message ? error.message : fallback;
}

export function mergeAttachments(first: AttachmentItem[], second: AttachmentItem[]) {
  const items = new Map(first.map((item) => [item.id, item]));
  for (const item of second) items.set(item.id, item);
  return [...items.values()].sort((left, right) => right.createdAt.localeCompare(left.createdAt));
}

function attachmentKind(name: string) {
  return name.split(".").pop()?.slice(0, 5).toUpperCase() || "FILE";
}

function formatClientBytes(size: number) {
  return size < 1024
    ? `${size} B`
    : size < 1024 * 1024
      ? `${Math.round(size / 1024)} KB`
      : `${(size / 1024 / 1024).toFixed(size < 10 * 1024 * 1024 ? 1 : 0)} MB`;
}

export default function EditorAttachmentDrawer({
  open,
  postId,
  uploadState,
  loading,
  message,
  items,
  onClose,
  onUploadFiles,
  onInsert,
  onCopyLink,
  onDelete,
}: {
  open: boolean;
  postId?: number;
  uploadState: "idle" | "uploading" | "done" | "error";
  loading: boolean;
  message: string;
  items: AttachmentItem[];
  onClose: () => void;
  onUploadFiles: (files: File[]) => Promise<string | null>;
  onInsert: (item: AttachmentItem) => void;
  onCopyLink: (item: AttachmentItem) => Promise<void>;
  onDelete: (item: AttachmentItem) => Promise<void>;
}) {
  const [deleteCandidate, setDeleteCandidate] = useState<string | null>(null);
  const managerRef = useRef<HTMLElement>(null);
  useModalFocus(managerRef, open, onClose);

  if (!open) return null;

  return (
    <div
      className="attachment-manager-backdrop"
      onMouseDown={(event) => event.target === event.currentTarget && onClose()}
    >
      <section
        ref={managerRef}
        className="attachment-manager"
        role="dialog"
        aria-modal="true"
        aria-labelledby="attachment-manager-title"
      >
        <header>
          <div>
            <small>ARTICLE ASSETS</small>
            <h3 id="attachment-manager-title">本文附件</h3>
            <p>{postId ? "管理这篇文章已经上传的文件。" : "新文章保存后，正文中的附件会自动归档到本文。"}</p>
          </div>
          <button type="button" onClick={onClose} aria-label="关闭附件管理">
            ×
          </button>
        </header>
        <label className={`attachment-manager-upload ${uploadState}`}>
          <input
            type="file"
            multiple
            accept={ATTACHMENT_ACCEPT}
            disabled={uploadState === "uploading"}
            onChange={(event) => {
              const files = Array.from(event.target.files ?? []);
              event.target.value = "";
              void onUploadFiles(files);
            }}
          />
          <i>＋</i>
          <span>
            <b>{uploadState === "uploading" ? "正在上传，请稍候…" : "上传并插入正文"}</b>
            <small>图片、PDF、Markdown、ZIP、Office 等 · 单个最大 25 MB</small>
          </span>
        </label>
        <div className="attachment-manager-list">
          {loading && <p className="attachment-manager-empty">正在读取附件…</p>}
          {!loading && !items.length && (
            <p className="attachment-manager-empty">还没有附件。上传后会自动插入到当前光标位置。</p>
          )}
          {items.map((item) => (
            <article key={item.id}>
              <i>{attachmentKind(item.name)}</i>
              <div>
                <b title={item.name}>{item.name}</b>
                <span>
                  {formatClientBytes(item.size)} · {item.contentType}
                </span>
              </div>
              <div className="attachment-manager-actions">
                <button type="button" onClick={() => onInsert(item)}>
                  插入
                </button>
                <button type="button" onClick={() => void onCopyLink(item)}>
                  复制
                </button>
                <a href={item.url} target="_blank" rel="noreferrer">
                  打开
                </a>
                {deleteCandidate === item.id ? (
                  <>
                    <button type="button" onClick={() => setDeleteCandidate(null)}>
                      取消
                    </button>
                    <button
                      type="button"
                      className="danger confirm"
                      onClick={() => {
                        setDeleteCandidate(null);
                        void onDelete(item);
                      }}
                    >
                      确认删除
                    </button>
                  </>
                ) : (
                  <button type="button" className="danger" onClick={() => setDeleteCandidate(item.id)}>
                    删除
                  </button>
                )}
              </div>
            </article>
          ))}
        </div>
        {message && (
          <p className="attachment-manager-message" role="alert">
            {message}
          </p>
        )}
        <footer>
          <span>{items.length} 个附件</span>
          <button type="button" onClick={onClose}>
            完成
          </button>
        </footer>
      </section>
    </div>
  );
}
