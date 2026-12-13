"use client";

import { useRouter } from "next/navigation";
import { useCallback, useEffect, useRef, useState } from "react";
import type { EditablePage } from "@/features/admin/AdminPageEditor";
import type { SiteSettingsForm } from "@/features/admin/AdminSettingsPanel";

type Props =
  | { kind: "home"; settings: SiteSettingsForm }
  | { kind: "about" | "connect"; page: EditablePage };

const HOME_FIELDS = [
  "tagline",
  "heroLead",
  "heroTail",
  "description",
  "homeSectionTitle",
  "homeAboutTitle",
  "homeAboutCopy",
] as const;

const PAGE_FIELDS = ["eyebrow", "titleLead", "titleTail", "excerpt"] as const;

export default function InlineSiteEditor(props: Props) {
  const router = useRouter();
  const [editing, setEditing] = useState(false);
  const [saving, setSaving] = useState(false);
  const [status, setStatus] = useState("");
  const originalsRef = useRef<Map<HTMLElement, string>>(new Map());

  const restoreDom = useCallback(() => {
    originalsRef.current.forEach((text, el) => {
      if (el.isConnected) {
        el.textContent = text;
        el.removeAttribute("contenteditable");
        el.classList.remove("xy-inline-editable");
      }
    });
    originalsRef.current.clear();
  }, []);

  const disableDomEdit = useCallback(() => {
    originalsRef.current.forEach((_, el) => {
      if (el.isConnected) {
        el.removeAttribute("contenteditable");
        el.classList.remove("xy-inline-editable");
      }
    });
    originalsRef.current.clear();
  }, []);

  useEffect(() => {
    const onToggle = () => setEditing((prev) => !prev);
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.altKey && (event.key === "e" || event.key === "E") && !event.ctrlKey && !event.metaKey) {
        event.preventDefault();
        setEditing((prev) => !prev);
      } else if (event.key === "Escape" && editing) {
        restoreDom();
        setEditing(false);
        setStatus("");
      }
    };
    window.addEventListener("xingyu:inline-edit-toggle", onToggle);
    window.addEventListener("keydown", onKeyDown);
    return () => {
      window.removeEventListener("xingyu:inline-edit-toggle", onToggle);
      window.removeEventListener("keydown", onKeyDown);
    };
  }, [editing, restoreDom]);

  useEffect(() => {
    if (!editing) return;
    const allowed = new Set<string>(props.kind === "home" ? HOME_FIELDS : PAGE_FIELDS);
    const nodes = Array.from(document.querySelectorAll<HTMLElement>("[data-preview-field]"));
    const map = new Map<HTMLElement, string>();
    for (const node of nodes) {
      const field = node.dataset.previewField;
      if (!field || !allowed.has(field)) continue;
      if (node.closest(".site-nav")) continue;
      map.set(node, node.textContent ?? "");
      node.setAttribute("contenteditable", "plaintext-only");
      node.classList.add("xy-inline-editable");
    }
    originalsRef.current = map;
    return () => {
      map.forEach((_, el) => {
        if (el.isConnected) {
          el.removeAttribute("contenteditable");
          el.classList.remove("xy-inline-editable");
        }
      });
    };
  }, [editing, props.kind]);

  async function handleSave() {
    if (saving) return;
    setSaving(true);
    setStatus("");
    try {
      const readField = (name: string, fallback: string) => {
        const el = Array.from(originalsRef.current.keys()).find((node) => node.dataset.previewField === name);
        return el ? (el.textContent ?? "").trim() : fallback;
      };

      if (props.kind === "home") {
        const payload: SiteSettingsForm = {
          ...props.settings,
          tagline: readField("tagline", props.settings.tagline),
          heroLead: readField("heroLead", props.settings.heroLead),
          heroTail: readField("heroTail", props.settings.heroTail),
          description: readField("description", props.settings.description),
          homeSectionTitle: readField("homeSectionTitle", props.settings.homeSectionTitle),
          homeAboutTitle: readField("homeAboutTitle", props.settings.homeAboutTitle),
          homeAboutCopy: readField("homeAboutCopy", props.settings.homeAboutCopy),
        };
        const response = await fetch("/api/settings", {
          method: "PATCH",
          credentials: "same-origin",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify(payload),
        });
        if (!response.ok) {
          const data = await response.json().catch(() => ({})) as { error?: string };
          throw new Error(data.error ?? "保存失败");
        }
      } else {
        const lead = readField("titleLead", "");
        const tail = readField("titleTail", "");
        const combinedTitle = (lead + tail).trim() || props.page.title;
        const payload: EditablePage = {
          ...props.page,
          eyebrow: readField("eyebrow", props.page.eyebrow),
          title: combinedTitle,
          excerpt: readField("excerpt", props.page.excerpt),
        };
        const response = await fetch(`/api/pages/${props.kind}`, {
          method: "PATCH",
          credentials: "same-origin",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify(payload),
        });
        if (!response.ok) {
          const data = await response.json().catch(() => ({})) as { error?: string };
          throw new Error(data.error ?? "保存失败");
        }
      }

      disableDomEdit();
      setEditing(false);
      router.refresh();
    } catch (error) {
      setStatus(error instanceof Error ? error.message : "保存失败，请重试");
    } finally {
      setSaving(false);
    }
  }

  if (!editing) return null;

  return (
    <div className="xy-inline-bar" role="region" aria-label="页面无缝编辑工具栏">
      <span className="xy-inline-bar-dot" aria-hidden="true" />
      <span className="xy-inline-bar-label">
        {status || "无缝编辑中 · 点击页面高亮文字直接修改"}
      </span>
      <button
        type="button"
        className="xy-inline-bar-cancel"
        disabled={saving}
        onClick={() => {
          restoreDom();
          setEditing(false);
          setStatus("");
        }}
      >
        取消
      </button>
      <button
        type="button"
        className="xy-inline-bar-save"
        disabled={saving}
        onClick={() => void handleSave()}
      >
        {saving ? "保存中…" : "保存修改"}
      </button>
    </div>
  );
}
