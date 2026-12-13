export type PreviewKind = "home" | "about" | "connect" | "article";
export type PreviewTheme = "inherit" | "light" | "dark";
export type PreviewViewport = "desktop" | "mobile";
export type PreviewPayload = Record<string, string | number | boolean | null | undefined>;

export type AdminToPreviewMessage =
  | {
      type: "xingyu:admin-preview";
      kind: PreviewKind;
      payload: PreviewPayload;
      theme?: PreviewTheme;
      inspectable?: boolean;
    }
  | {
      type: "xingyu:admin-preview-scroll";
      kind: PreviewKind;
      sourceLine: number;
    };

export type PreviewToAdminMessage =
  | {
      type: "xingyu:admin-preview-ready";
      kind: PreviewKind;
    }
  | {
      type: "xingyu:admin-preview-focus";
      kind: PreviewKind;
      field?: string;
      sourceLine?: number;
    }
  | {
      type: "xingyu:admin-preview-scroll-report";
      kind: PreviewKind;
      sourceLine: number;
    };

export function isAdminToPreviewMessage(data: unknown): data is AdminToPreviewMessage {
  if (!data || typeof data !== "object") return false;
  const record = data as Record<string, unknown>;
  return (
    (record.type === "xingyu:admin-preview" || record.type === "xingyu:admin-preview-scroll") &&
    typeof record.kind === "string"
  );
}

export function isPreviewToAdminMessage(data: unknown): data is PreviewToAdminMessage {
  if (!data || typeof data !== "object") return false;
  const record = data as Record<string, unknown>;
  return (
    (record.type === "xingyu:admin-preview-ready" ||
      record.type === "xingyu:admin-preview-focus" ||
      record.type === "xingyu:admin-preview-scroll-report") &&
    typeof record.kind === "string"
  );
}
