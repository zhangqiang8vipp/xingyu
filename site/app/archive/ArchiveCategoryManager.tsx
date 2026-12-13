"use client";

import { useState } from "react";
import { createPortal } from "react-dom";
import { useRouter } from "next/navigation";

type CategoryItem = {
  id: number;
  name: string;
  slug: string;
  color: string;
};

const PRESET_COLORS = ["#0071e3", "#34c759", "#ff9500", "#af52de", "#ff3b30", "#5856d6", "#14b8a6", "#64748b"];

export default function ArchiveCategoryManager({
  initialCategories,
}: {
  initialCategories: CategoryItem[];
}) {
  const router = useRouter();
  const [open, setOpen] = useState(false);
  const [items, setItems] = useState<CategoryItem[]>(initialCategories);
  const [editingId, setEditingId] = useState<number | null>(null);
  const [name, setName] = useState("");
  const [slug, setSlug] = useState("");
  const [color, setColor] = useState(PRESET_COLORS[0]);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  function startCreate() {
    setEditingId(null);
    setName("");
    setSlug("");
    setColor(PRESET_COLORS[items.length % PRESET_COLORS.length]);
    setError("");
  }

  function startEdit(item: CategoryItem) {
    setEditingId(item.id);
    setName(item.name);
    setSlug(item.slug);
    setColor(item.color || PRESET_COLORS[0]);
    setError("");
  }

  async function handleSubmit() {
    const trimmed = name.trim();
    if (!trimmed || busy) return;
    setBusy(true);
    setError("");
    try {
      const payload = { name: trimmed, slug: slug.trim() || undefined, color };
      const res = editingId
        ? await fetch(`/api/categories/${editingId}`, {
            method: "PATCH",
            credentials: "same-origin",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify(payload),
          })
        : await fetch("/api/categories", {
            method: "POST",
            credentials: "same-origin",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify(payload),
          });
      const data = await res.json().catch(() => ({})) as { category?: CategoryItem; error?: string };
      if (!res.ok || !data.category) throw new Error(data.error ?? "保存分类失败");
      if (editingId) {
        setItems((prev) => prev.map((c) => (c.id === editingId ? data.category! : c)));
      } else {
        setItems((prev) => [...prev, data.category!]);
      }
      startCreate();
      router.refresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : "保存分类失败");
    } finally {
      setBusy(false);
    }
  }

  async function handleDelete(item: CategoryItem) {
    if (!window.confirm(`确定删除分类「${item.name}」吗？`)) return;
    setBusy(true);
    setError("");
    try {
      const res = await fetch(`/api/categories/${item.id}`, {
        method: "DELETE",
        credentials: "same-origin",
      });
      const data = await res.json().catch(() => ({})) as { error?: string };
      if (!res.ok) throw new Error(data.error ?? "删除分类失败（可能仍有关联文章）");
      setItems((prev) => prev.filter((c) => c.id !== item.id));
      if (editingId === item.id) startCreate();
      router.refresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : "删除分类失败");
    } finally {
      setBusy(false);
    }
  }

  return (
    <>
      <footer
        style={{
          marginTop: 6,
          paddingTop: 6,
          borderTop: "1px solid var(--line)",
        }}
      >
        <button
          type="button"
          onClick={(event) => {
            event.preventDefault();
            const details = event.currentTarget.closest("details");
            if (details) details.removeAttribute("open");
            startCreate();
            setOpen(true);
          }}
          style={{
            width: "100%",
            height: 32,
            padding: "0 9px",
            display: "flex",
            alignItems: "center",
            justifyContent: "space-between",
            border: 0,
            borderRadius: 9,
            background: "transparent",
            color: "var(--blue)",
            font: "500 12px/1 var(--font-sans)",
            cursor: "pointer",
          }}
        >
          <span>管理分类</span>
          <span aria-hidden="true">✎</span>
        </button>
      </footer>

      {open && typeof document !== "undefined"
        ? createPortal(
            <div
              onMouseDown={(e) => {
                if (e.target === e.currentTarget) setOpen(false);
              }}
              style={{
                position: "fixed",
                inset: 0,
                zIndex: 250,
                display: "grid",
                placeItems: "center",
                padding: 20,
                background: "rgba(0, 0, 0, 0.36)",
                backdropFilter: "blur(8px)",
              }}
            >
              <div
                role="dialog"
                aria-modal="true"
                aria-label="管理文章分类"
                style={{
                  width: "min(460px, 100%)",
                  padding: 22,
                  borderRadius: 20,
                  border: "1px solid var(--line-strong)",
                  background: "var(--surface)",
                  color: "var(--ink)",
                  boxShadow: "0 24px 64px rgba(0, 0, 0, 0.28)",
                  display: "grid",
                  gap: 16,
                }}
              >
                <div style={{ display: "flex", alignItems: "center", justifyContent: "space-between" }}>
                  <h3 style={{ margin: 0, font: "600 16.5px/1.3 var(--font-sans)" }}>管理文章分类</h3>
                  <button
                    type="button"
                    aria-label="关闭"
                    onClick={() => setOpen(false)}
                    style={{
                      width: 28,
                      height: 28,
                      borderRadius: 999,
                      border: "1px solid var(--line-strong)",
                      background: "var(--control)",
                      color: "var(--ink)",
                      cursor: "pointer",
                    }}
                  >
                    ×
                  </button>
                </div>

                {error ? (
                  <p role="alert" style={{ margin: 0, padding: "8px 12px", borderRadius: 10, background: "rgba(229,72,77,.1)", color: "#e5484d", fontSize: 12.5 }}>
                    {error}
                  </p>
                ) : null}

                <div style={{ display: "grid", gap: 6, maxHeight: 220, overflow: "auto" }}>
                  {items.map((item) => (
                    <div
                      key={item.id}
                      style={{
                        display: "flex",
                        alignItems: "center",
                        justifyContent: "space-between",
                        gap: 10,
                        padding: "8px 10px",
                        borderRadius: 11,
                        border: "1px solid var(--line)",
                        background: editingId === item.id ? "color-mix(in srgb, var(--blue) 9%, var(--control))" : "var(--canvas)",
                      }}
                    >
                      <span style={{ display: "inline-flex", alignItems: "center", gap: 8, minWidth: 0 }}>
                        <i style={{ width: 8, height: 8, borderRadius: "50%", background: item.color, flex: "none" }} />
                        <b style={{ fontSize: 13.5, fontWeight: 500 }}>{item.name}</b>
                        <small style={{ color: "var(--muted)", fontSize: 11.5 }}>{item.slug}</small>
                      </span>
                      <span style={{ display: "inline-flex", gap: 6, flex: "none" }}>
                        <button
                          type="button"
                          onClick={() => startEdit(item)}
                          style={{
                            height: 24,
                            padding: "0 9px",
                            borderRadius: 999,
                            border: "1px solid var(--line-strong)",
                            background: "var(--control)",
                            color: "var(--ink)",
                            fontSize: 11.5,
                            cursor: "pointer",
                          }}
                        >
                          编辑
                        </button>
                        <button
                          type="button"
                          disabled={busy}
                          onClick={() => void handleDelete(item)}
                          style={{
                            height: 24,
                            padding: "0 9px",
                            borderRadius: 999,
                            border: "1px solid var(--line-strong)",
                            background: "var(--control)",
                            color: "#e5484d",
                            fontSize: 11.5,
                            cursor: "pointer",
                          }}
                        >
                          删除
                        </button>
                      </span>
                    </div>
                  ))}
                </div>

                <div style={{ display: "grid", gap: 10, paddingTop: 10, borderTop: "1px solid var(--line)" }}>
                  <div style={{ display: "grid", gridTemplateColumns: "1fr 1fr", gap: 8 }}>
                    <input
                      type="text"
                      value={name}
                      placeholder="分类名称（如：设计思考）"
                      aria-label="分类名称"
                      onChange={(e) => setName(e.target.value)}
                      style={{
                        height: 38,
                        padding: "0 12px",
                        borderRadius: 10,
                        border: "1px solid var(--line-strong)",
                        background: "var(--canvas)",
                        color: "var(--ink)",
                        fontSize: 13,
                      }}
                    />
                    <input
                      type="text"
                      value={slug}
                      placeholder="别名 slug（可选）"
                      aria-label="分类别名"
                      onChange={(e) => setSlug(e.target.value)}
                      style={{
                        height: 38,
                        padding: "0 12px",
                        borderRadius: 10,
                        border: "1px solid var(--line-strong)",
                        background: "var(--canvas)",
                        color: "var(--ink)",
                        fontSize: 13,
                      }}
                    />
                  </div>
                  <div style={{ display: "flex", alignItems: "center", justifyContent: "space-between", gap: 8 }}>
                    <div style={{ display: "inline-flex", gap: 6 }}>
                      {PRESET_COLORS.map((swatch) => (
                        <button
                          key={swatch}
                          type="button"
                          aria-label={`选择颜色 ${swatch}`}
                          onClick={() => setColor(swatch)}
                          style={{
                            width: 20,
                            height: 20,
                            borderRadius: "50%",
                            border: color === swatch ? "2px solid var(--ink)" : "1px solid transparent",
                            background: swatch,
                            cursor: "pointer",
                          }}
                        />
                      ))}
                    </div>
                    <div style={{ display: "inline-flex", gap: 6 }}>
                      {editingId ? (
                        <button
                          type="button"
                          onClick={startCreate}
                          style={{
                            height: 32,
                            padding: "0 12px",
                            borderRadius: 999,
                            border: "1px solid var(--line-strong)",
                            background: "var(--control)",
                            color: "var(--ink)",
                            fontSize: 12.5,
                            cursor: "pointer",
                          }}
                        >
                          取消编辑
                        </button>
                      ) : null}
                      <button
                        type="button"
                        disabled={!name.trim() || busy}
                        onClick={() => void handleSubmit()}
                        style={{
                          height: 32,
                          padding: "0 14px",
                          borderRadius: 999,
                          border: 0,
                          background: "var(--blue)",
                          color: "#fff",
                          fontSize: 12.5,
                          fontWeight: 500,
                          cursor: "pointer",
                        }}
                      >
                        {busy ? "保存中…" : editingId ? "保存修改" : "+ 新增分类"}
                      </button>
                    </div>
                  </div>
                </div>
              </div>
            </div>,
            document.body,
          )
        : null}
    </>
  );
}
