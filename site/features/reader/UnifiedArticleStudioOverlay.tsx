"use client";

import { useEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import "@/app/admin/admin-studio.css";
import AdminArticleEditor from "@/features/admin/AdminArticleEditor";
import type { AdminCategory, ArticleForm } from "@/features/admin/admin-types";
import type { SiteSettingsForm } from "@/features/admin/AdminSettingsPanel";

function createEmptyForm(categoryId = 1, spaceId: number | null = null, spacePath?: string): ArticleForm {
  return {
    title: "",
    slug: "",
    excerpt: "",
    content: "",
    categoryId,
    spaceId,
    spacePath,
    status: "draft",
    featured: false,
    publishedAt: null,
  };
}

export type SavedArticlePatch = {
  id: number;
  publicId: string;
  title: string;
  excerpt: string;
  content: string;
};

type Props = {
  postId?: number | null;
  publicId?: string | null;
  initialSpaceId?: number | null;
  initialSpacePath?: string;
  isPersonalAccount?: boolean;
  onSaved?: (patch: SavedArticlePatch) => void;
  onClose: () => void;
};

function snapshot(article: ArticleForm | null) {
  if (!article) return "";
  return JSON.stringify([
    article.id ?? null,
    article.title,
    article.slug,
    article.excerpt,
    article.content,
    article.categoryId,
    article.spaceId ?? null,
    article.status,
    Boolean(article.featured),
    article.publishedAt ?? null,
  ]);
}

export default function UnifiedArticleStudioOverlay({
  postId = null,
  publicId = null,
  initialSpaceId = null,
  initialSpacePath,
  isPersonalAccount = false,
  onSaved,
  onClose,
}: Props) {
  const [form, setForm] = useState<ArticleForm | null>(null);
  const [baseline, setBaseline] = useState("");
  const [categories, setCategories] = useState<AdminCategory[]>([]);
  const [settings, setSettings] = useState<SiteSettingsForm | null>(null);
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [message, setMessage] = useState("");
  const savingRef = useRef(false);

  useEffect(() => {
    let active = true;
    const controller = new AbortController();

    async function bootstrap() {
      try {
        const requests: Promise<Response>[] = [
          fetch("/api/categories", { credentials: "same-origin", signal: controller.signal }),
          fetch("/api/settings", { credentials: "same-origin", signal: controller.signal }),
        ];
        if (postId && !isPersonalAccount) {
          requests.push(fetch(`/api/posts/${postId}`, { credentials: "same-origin", signal: controller.signal }));
        } else if (publicId && isPersonalAccount) {
          requests.push(
            fetch(`/api/knowledge/posts/${encodeURIComponent(publicId)}`, {
              credentials: "same-origin",
              signal: controller.signal,
            }),
          );
        }

        const responses = await Promise.all(requests);
        const [catRes, setRes, postRes] = responses;
        if (!catRes.ok || !setRes.ok) throw new Error("请先登录后再进行编辑");

        const catData = await catRes.json() as { categories?: AdminCategory[] };
        const setData = await setRes.json() as { settings?: SiteSettingsForm };
        const loadedCats = catData.categories ?? [];
        const loadedSettings = setData.settings ?? null;

        let initial: ArticleForm;
        if (postRes) {
          if (!postRes.ok) throw new Error("无法加载这篇文章，请确认你有编辑权限");
          const postData = await postRes.json() as { post?: ArticleForm };
          if (!postData.post) throw new Error("未找到对应文章");
          initial = isPersonalAccount
            ? {
                ...postData.post,
                status: "draft",
                featured: false,
                spaceId: postData.post.spaceId ?? 0,
                spacePath: postData.post.spacePath || "个人知识空间",
                visibility: "personal",
              }
            : postData.post;
        } else {
          const defaultCat = isPersonalAccount
            ? loadedCats.find((c) => c.slug.startsWith("user-"))?.id ?? loadedCats[0]?.id
            : loadedCats[0]?.id;
          initial = isPersonalAccount
            ? createEmptyForm(defaultCat, initialSpaceId ?? 0, initialSpacePath || "个人知识空间")
            : createEmptyForm(defaultCat, initialSpaceId, initialSpacePath);
        }

        if (!active) return;
        setCategories(loadedCats);
        setSettings(loadedSettings);
        setForm(initial);
        setBaseline(snapshot(initial));
        setLoading(false);
      } catch (err) {
        if (active && !(err instanceof DOMException && err.name === "AbortError")) {
          setMessage(err instanceof Error ? err.message : "加载编辑器失败");
          setLoading(false);
        }
      }
    }

    void bootstrap();
    return () => {
      active = false;
      controller.abort();
    };
  }, [postId, publicId, initialSpaceId, initialSpacePath, isPersonalAccount]);

  const dirty = Boolean(form && snapshot(form) !== baseline);

  function handleClose() {
    if (dirty && !window.confirm("这篇内容还有未保存的更改，确定放弃并退出吗？")) return;
    onClose();
  }

  async function handleSave() {
    if (!form || savingRef.current) return;
    savingRef.current = true;
    setSaving(true);
    setMessage("");

    try {
      let response: Response;
      if (isPersonalAccount) {
        const chosenCategory = categories.find((c) => c.id === form.categoryId);
        if (form.publicId) {
          response = await fetch(`/api/knowledge/posts/${encodeURIComponent(form.publicId)}`, {
            method: "PATCH",
            credentials: "same-origin",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({
              title: form.title,
              excerpt: form.excerpt,
              content_markdown: form.content,
              category: chosenCategory?.slug,
              slug: form.slug || undefined,
              expected_version: form.version ?? 1,
            }),
          });
        } else {
          response = await fetch("/api/knowledge/posts", {
            method: "POST",
            credentials: "same-origin",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({
              title: form.title,
              excerpt: form.excerpt,
              content_markdown: form.content,
              category: chosenCategory?.slug,
              slug: form.slug || undefined,
            }),
          });
        }
      } else if (form.id) {
        response = await fetch(`/api/posts/${form.id}`, {
          method: "PATCH",
          credentials: "same-origin",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify(form),
        });
      } else {
        response = await fetch("/api/posts", {
          method: "POST",
          credentials: "same-origin",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify(form),
        });
      }

      const data = await response.json().catch(() => ({})) as { post?: ArticleForm; error?: string };
      if (!response.ok || !data.post) {
        throw new Error(data.error ?? "保存失败，请重试");
      }

      const saved = { ...form, ...data.post };
      setForm(saved);
      setBaseline(snapshot(saved));
      onSaved?.({
        id: saved.id ?? 0,
        publicId: saved.publicId ?? "",
        title: saved.title,
        excerpt: saved.excerpt,
        content: saved.content,
      });
    } catch (err) {
      setMessage(err instanceof Error ? err.message : "保存失败，请重试");
    } finally {
      savingRef.current = false;
      setSaving(false);
    }
  }

  if (typeof document === "undefined") return null;

  if (loading || !form || !settings) {
    return createPortal(
      <div className="xy-writing-studio" role="dialog" aria-modal="true" aria-label="正在打开写作画布">
        <header className="xy-studio-topbar">
          <div className="xy-studio-topbar-left">
            <button type="button" className="xy-studio-back" onClick={onClose}>← 返回</button>
          </div>
          <div />
          <div />
        </header>
        <div style={{ margin: "auto", textAlign: "center", color: "var(--muted)", fontSize: 14, padding: 32 }}>
          {message ? <p role="alert" style={{ color: "#e5484d" }}>{message}</p> : "正在唤醒实时写作画布…"}
        </div>
      </div>,
      document.body,
    );
  }

  const editableCategories = isPersonalAccount
    ? categories.filter((c) => c.slug.startsWith("user-"))
    : categories;
  const selectedCategory = editableCategories.find((c) => c.id === form.categoryId)
    ?? categories.find((c) => c.id === form.categoryId);

  return createPortal(
    <AdminArticleEditor
      form={form}
      category={selectedCategory}
      categories={editableCategories.length ? editableCategories : categories}
      settings={settings}
      message={message}
      saving={saving}
      dirty={dirty}
      onChange={setForm}
      onChangeSpace={(choice) => {
        const spaceId = choice?.id ?? null;
        setForm((prev) => prev ? {
          ...prev,
          spaceId,
          spacePath: choice?.path?.map((p) => p.name).join(" / ") ?? choice?.name ?? "",
          featured: spaceId === null ? prev.featured : false,
        } : prev);
      }}
      onClose={handleClose}
      onSave={handleSave}
      onRetry={handleSave}
      isPersonalAccount={isPersonalAccount}
    />,
    document.body,
  );
}
